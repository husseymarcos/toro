package workouts

import (
	"context"

	"go.laravel.com/date"
	"uuid"

	"app/models"
	"app/services/guardrails"
)

// Multi-sport training load (issue #62): one fitness/fatigue
// model over every discipline. Each completed workout contributes
// a training stress on the TSS scale (100 = one hour at threshold
// effort), summed per anchor day. ATL is the 7-day exponentially
// weighted moving average of daily stress (fatigue), CTL the
// 42-day EWMA (fitness), and TSB = CTL - ATL (form). The EWMAs
// seed at zero before the first day of history and step once per
// calendar day, rest days included: ATL += (stress - ATL)/7 and
// CTL += (stress - CTL)/42. Nothing is stored; every read folds
// live, completed workouts from their earliest anchor, so a day's
// ATL/CTL/TSB never depends on the requested window's start.
// Completed padel matches (issue #79) fold into the same series:
// their session-RPE load (minutes x RPE, normalized by
// srpeStressDivisor) lands on the played date, so a hard match
// shows up before the next session.
const (
	atlTauDays = 7
	ctlTauDays = 42

	// srpeStressDivisor normalizes session-RPE load (minutes x
	// RPE, at most 600 per hour) onto the TSS scale: one hour at
	// RPE 10 counts as 100, matching one threshold hour.
	srpeStressDivisor = 6
)

// DailyLoad is one calendar day of the load series: the summed
// training stress of the day's completed workouts and the
// ATL/CTL/TSB values after folding that day in.
type DailyLoad struct {
	Date   date.Date
	Stress float64
	ATL    float64
	CTL    float64
	TSB    float64
}

// TrainingLoad is the load series trimmed to a requested range
// plus the ATL/CTL/TSB values at the range end (the last daily
// point). The EWMA warm-up runs from the earliest completed
// workout before the range, so the scalars match the full-history
// values at that date.
type TrainingLoad struct {
	Daily []DailyLoad
	ATL   float64
	CTL   float64
	TSB   float64
}

// workoutDurationSec resolves a workout's duration in seconds:
// the stored duration_sec when positive, else ended_at minus
// started_at. It reports false when neither yields a positive
// duration, the same rule session-RPE load uses.
func workoutDurationSec(workout models.Workout) (float64, bool) {
	switch {
	case workout.DurationSec != nil && *workout.DurationSec > 0:
		return float64(*workout.DurationSec), true
	case workout.StartedAt != nil && workout.EndedAt != nil:
		if seconds := workout.EndedAt.Sub(*workout.StartedAt).Seconds(); seconds > 0 {
			return seconds, true
		}
	}

	return 0, false
}

// workoutStress is one workout's training stress on the TSS
// scale, by the first source the workout carries:
//
//  1. Recorded TSS: bike_tss on a bike or brick workout (power
//     data exists and the recorder already scored the effort).
//  2. Pace TSS: recorded telemetry average pace against the
//     configured threshold pace, 100 x hours x (threshold/pace)^2,
//     the pace analogue of power TSS (intensity factor squared
//     times duration). Needs a resolvable duration too.
//  3. Normalized session RPE: minutes x RPE / 6 (see
//     srpeStressDivisor), with duration from duration_sec or the
//     start/end timestamps.
//
// Normalized power alone never scopes stress: without a recorded
// TSS or threshold power there is no intensity factor to square.
// A workout with none of the above contributes no stress.
func workoutStress(workout models.Workout, telemetry *models.EnduranceTelemetry, thresholdPaceSecKm int64) (float64, bool) {
	if workout.BikeTSS != nil && *workout.BikeTSS >= 0 &&
		(workout.Discipline == models.DisciplineBike || workout.Discipline == models.DisciplineBrick) {
		return *workout.BikeTSS, true
	}
	if seconds, ok := workoutDurationSec(workout); ok &&
		telemetry != nil && telemetry.AvgPaceSecKm != nil && *telemetry.AvgPaceSecKm > 0 {
		if thresholdPaceSecKm <= 0 {
			thresholdPaceSecKm = guardrails.DefaultThresholdPaceSecKm
		}
		ratio := float64(thresholdPaceSecKm) / *telemetry.AvgPaceSecKm

		return ratio * ratio * (seconds / 3600) * 100, true
	}
	if load, ok := sessionRPELoad(workout); ok {
		return load / srpeStressDivisor, true
	}

	return 0, false
}

// padelSessionLoad is one padel match's session-RPE load:
// duration in minutes times RPE. It reports false when either
// input is missing or non-positive, the same rule workouts use.
func padelSessionLoad(match models.PadelMatch) (float64, bool) {
	if match.RPE == nil || match.DurationSec == nil || *match.DurationSec <= 0 {
		return 0, false
	}

	return float64(*match.DurationSec) / 60 * *match.RPE, true
}

// padelStress is one padel match's training stress on the TSS
// scale: its session-RPE load normalized by srpeStressDivisor,
// exactly like a workout scored by session RPE alone.
func padelStress(match models.PadelMatch) (float64, bool) {
	load, ok := padelSessionLoad(match)
	if !ok {
		return 0, false
	}

	return load / srpeStressDivisor, true
}

// dailyLoadSeries folds per-day stress into the ATL/CTL/TSB
// series from start through to inclusive. Days absent from
// stressByDay are rest days with zero stress. Both EWMAs start
// at zero on the day before start.
func dailyLoadSeries(stressByDay map[date.Date]float64, start, to date.Date) []DailyLoad {
	daily := []DailyLoad{}
	var atl, ctl float64
	for day := start; !day.After(to); day = day.AddDays(1) {
		stress := stressByDay[day]
		atl += (stress - atl) / atlTauDays
		ctl += (stress - ctl) / ctlTauDays
		daily = append(daily, DailyLoad{
			Date:   day,
			Stress: stress,
			ATL:    atl,
			CTL:    ctl,
			TSB:    ctl - atl,
		})
	}

	return daily
}

// trainingLoad computes the load series over [from, to] from the
// given workout rows (the full live set, as Analytics and
// TrainingSummary already load). Only live, completed workouts
// anchored on or before to count; planned and skipped sessions
// and soft-deleted rows never contribute stress. The EWMA folds
// from the earliest counted workout's anchor (or from when none
// precedes it), then trims to [from, to], so values at a date are
// identical whatever window the caller asked for. Telemetry loads
// once for the counted workouts to price pace stress, and live
// padel matches fold in by the same rules (see file header).
func (s *Service) trainingLoad(ctx context.Context, rows []models.Workout, from, to date.Date) (TrainingLoad, error) {
	load := TrainingLoad{Daily: []DailyLoad{}}
	if from.After(to) {
		return load, nil
	}

	var counted []models.Workout
	stressByDay := map[date.Date]float64{}
	earliest := to
	seenAnchor := false
	for _, row := range rows {
		if row.DeletedAt != nil || row.Status != models.WorkoutStatusCompleted {
			continue
		}
		anchor := workoutAnchorDate(row)
		if anchor.After(to) {
			continue
		}
		counted = append(counted, row)
		if !seenAnchor || anchor.Before(earliest) {
			earliest = anchor
			seenAnchor = true
		}
	}

	telemetryByWorkout, err := loadTelemetryByWorkout(ctx, counted)
	if err != nil {
		return TrainingLoad{}, err
	}
	for _, row := range counted {
		if stress, ok := workoutStress(row, telemetryByWorkout[row.ID], s.guardrails.ThresholdPaceSecKm); ok {
			stressByDay[workoutAnchorDate(row)] += stress
		}
	}

	// Completed padel matches contribute their normalized
	// session-RPE stress on the played date, under the same
	// live/completed/anchored-on-or-before rules as workouts.
	matches, err := models.Query[models.PadelMatch]().Get(ctx)
	if err != nil {
		return TrainingLoad{}, err
	}
	for _, match := range matches {
		if match.Status != models.PadelMatchStatusCompleted {
			continue
		}
		if match.PlayedDate.After(to) {
			continue
		}
		if !seenAnchor || match.PlayedDate.Before(earliest) {
			earliest = match.PlayedDate
			seenAnchor = true
		}
		if stress, ok := padelStress(match); ok {
			stressByDay[match.PlayedDate] += stress
		}
	}

	start := from
	if seenAnchor && earliest.Before(start) {
		start = earliest
	}
	for _, day := range dailyLoadSeries(stressByDay, start, to) {
		if day.Date.Before(from) {
			continue
		}
		load.Daily = append(load.Daily, day)
		load.ATL = day.ATL
		load.CTL = day.CTL
		load.TSB = day.TSB
	}

	return load, nil
}

// loadTelemetryByWorkout loads the live telemetry records for the
// given workouts in one query, keyed by workout id.
func loadTelemetryByWorkout(ctx context.Context, rows []models.Workout) (map[uuid.UUID]*models.EnduranceTelemetry, error) {
	out := map[uuid.UUID]*models.EnduranceTelemetry{}
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}

	records, err := models.Query[models.EnduranceTelemetry]().WhereIn("workout_id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range records {
		out[records[i].WorkoutID] = &records[i]
	}

	return out, nil
}
