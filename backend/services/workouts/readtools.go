package workouts

import (
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"uuid"

	"app/models"
)

// This file holds the read aggregations the MCP read tools
// (issue #48) report: a trailing-window training summary, one
// exercise's full performed history with its all-time records and
// estimated-1RM trend, and the endurance telemetry lookup for
// workout detail. The REST API and the MCP tools share this
// service, so the aggregates fold countable sets (performed,
// non-warm-up) through the same helpers Summary uses instead of
// re-deriving the rules per surface.

// WeeklyKm is one ISO week's completed run distance. WeekStart
// is the Monday of the week; Km is metres converted to
// kilometres.
type WeeklyKm struct {
	WeekStart date.Date
	Km        float64
}

// TrainingSummary aggregates completed workouts over the
// trailing days-day window ending today (inclusive): lift
// sessions and weighted sets per muscle (primary 1.0, secondary
// 0.5 per countable set, exactly as Summary credits them), plus
// completed run count, total run kilometres, and the per-ISO-week
// kilometre trend over every week the window touches (zero for
// weeks with no completed run). A workout belongs to the window
// by its anchor date (scheduled, else started, ended, created),
// the same placement Summary uses for ISO weeks.
type TrainingSummary struct {
	Days          int64
	From          date.Date
	To            date.Date
	LiftSessions  int64
	SetsPerMuscle map[string]float64
	RunCount      int64
	RunKm         float64
	WeeklyKmTrend []WeeklyKm

	// ATL, CTL, and TSB at To, folded from the earliest
	// completed history (not just the window), and the daily
	// load series trimmed to [From, To] (#62).
	ATL       float64
	CTL       float64
	TSB       float64
	DailyLoad []DailyLoad
}

// mondayOf returns the Monday of d's ISO week.
func mondayOf(d date.Date) date.Date {
	return d.AddDays(-((int(d.Weekday()) + 6) % 7))
}

// TrainingSummary computes the trailing-window summary. Callers
// validate days before calling; a non-positive days yields an
// empty window anchored at today rather than an error, so the
// service stays total.
func (s *Service) TrainingSummary(ctx context.Context, days int64) (TrainingSummary, error) {
	to := date.Today(ctx)
	from := to
	if days > 1 {
		from = to.AddDays(-int(days - 1))
	}

	summary := TrainingSummary{
		Days:          days,
		From:          from,
		To:            to,
		SetsPerMuscle: map[string]float64{},
		WeeklyKmTrend: []WeeklyKm{},
		DailyLoad:     []DailyLoad{},
	}

	rows, err := models.Query[models.Workout]().
		With("workout_exercises.workout_sets").
		Get(ctx)
	if err != nil {
		return TrainingSummary{}, err
	}

	var runIDs []uuid.UUID
	kmByWeek := map[date.Date]float64{}
	liftExerciseIDs := []uuid.UUID{}
	seenLiftExercise := map[uuid.UUID]bool{}
	type slotCredit struct {
		slot      models.WorkoutExercise
		countable int
	}
	var credits []slotCredit

	for _, row := range rows {
		anchor := workoutAnchorDate(row)
		if anchor.Before(from) || anchor.After(to) {
			continue
		}
		if row.Status != models.WorkoutStatusCompleted {
			continue
		}
		switch row.Discipline {
		case models.DisciplineLift:
			summary.LiftSessions++
			for _, slot := range row.WorkoutExercises {
				countable := 0
				for _, set := range slot.WorkoutSets {
					if countableSet(set) {
						countable++
					}
				}
				if countable == 0 {
					continue
				}
				credits = append(credits, slotCredit{slot: slot, countable: countable})
				if !seenLiftExercise[slot.ExerciseID] {
					seenLiftExercise[slot.ExerciseID] = true
					liftExerciseIDs = append(liftExerciseIDs, slot.ExerciseID)
				}
			}
		case models.DisciplineRun:
			summary.RunCount++
			runIDs = append(runIDs, row.ID)
		}
	}

	if len(credits) > 0 {
		exercisesByID, err := loadExercises(ctx, liftExerciseIDs)
		if err != nil {
			return TrainingSummary{}, err
		}
		for _, credit := range credits {
			exercise, ok := exercisesByID[credit.slot.ExerciseID]
			if !ok {
				continue
			}
			addWeightedSets(summary.SetsPerMuscle, exercise.PrimaryMuscle, secondaryMuscles(exercise), credit.countable)
		}
	}

	if len(runIDs) > 0 {
		telemetry, err := models.Query[models.EnduranceTelemetry]().
			WhereIn("workout_id", runIDs).
			Get(ctx)
		if err != nil {
			return TrainingSummary{}, err
		}
		anchorByRun := map[uuid.UUID]date.Date{}
		for _, row := range rows {
			anchorByRun[row.ID] = workoutAnchorDate(row)
		}
		for _, record := range telemetry {
			if record.DistanceM == nil {
				continue
			}
			km := *record.DistanceM / 1000
			summary.RunKm += km
			if anchor, ok := anchorByRun[record.WorkoutID]; ok {
				kmByWeek[mondayOf(anchor)] += km
			}
		}
	}

	for week := mondayOf(from); !week.After(to); week = week.AddDays(7) {
		summary.WeeklyKmTrend = append(summary.WeeklyKmTrend, WeeklyKm{
			WeekStart: week,
			Km:        kmByWeek[week],
		})
	}

	load, err := s.trainingLoad(ctx, rows, from, to)
	if err != nil {
		return TrainingSummary{}, err
	}
	summary.ATL = load.ATL
	summary.CTL = load.CTL
	summary.TSB = load.TSB
	summary.DailyLoad = load.Daily

	return summary, nil
}

// HistorySetView is one logged set inside an exercise-history
// session, in the shape MCP detail surfaces report. Warm-up and
// unperformed sets are included as logged; counting rules live
// in the session aggregates, not here.
type HistorySetView struct {
	ID                uuid.UUID
	WorkoutExerciseID uuid.UUID
	SetIndex          int64
	SetType           string
	WeightKg          *float64
	Reps              *int64
	RIR               *float64
	CompletedAt       *time.Time
}

// HistorySession is one performed workout session for an
// exercise: every slot for the exercise inside that workout,
// with aggregates folded over its countable (performed,
// non-warm-up) sets only.
type HistorySession struct {
	WorkoutID          uuid.UUID
	Title              string
	ScheduledDate      *date.Date
	StartedAt          *time.Time
	EndedAt            *time.Time
	PerformedAt        time.Time
	Sets               []HistorySetView
	VolumeKg           float64
	BestWeightKg       *float64
	BestEstimated1RMKg *float64
}

// TrendPoint is one session's best estimated 1RM, in
// chronological order, for the progression trend.
type TrendPoint struct {
	WorkoutID      uuid.UUID
	PerformedAt    time.Time
	Estimated1RMKg float64
}

// ExerciseHistory is one exercise's performed history: sessions
// oldest first, all-time personal records (best weight, best
// estimated 1RM, best single-session volume, most reps at each
// weight), and the estimated-1RM trend. A session enters
// history when any set in it was performed (completed_at set,
// warm-up included) and lists every logged set; planned-only
// sessions are omitted, and slots under a soft-deleted workout
// never count, matching the prior-history rules in Summary.
// Volume, records, and trend fold countable sets only.
type ExerciseHistory struct {
	ExerciseID      uuid.UUID
	Sessions        []HistorySession
	PersonalRecords []PR
	Trend           []TrendPoint
}

// ExerciseHistory loads the performed history for one exercise.
// ErrNotFound means no live exercise row exists with the id.
func (s *Service) ExerciseHistory(ctx context.Context, exerciseID uuid.UUID) (ExerciseHistory, error) {
	exercisesByID, err := loadExercises(ctx, []uuid.UUID{exerciseID})
	if err != nil {
		return ExerciseHistory{}, err
	}
	exercise, ok := exercisesByID[exerciseID]
	if !ok {
		return ExerciseHistory{}, ErrNotFound
	}

	slots, err := models.Query[models.WorkoutExercise]().
		WhereEq("exercise_id", exerciseID).
		With("workout_sets").
		Get(ctx)
	if err != nil {
		return ExerciseHistory{}, err
	}

	history := ExerciseHistory{
		ExerciseID:      exerciseID,
		Sessions:        []HistorySession{},
		PersonalRecords: []PR{},
		Trend:           []TrendPoint{},
	}
	if len(slots) == 0 {
		return history, nil
	}

	parents, err := liveParents(ctx, slots)
	if err != nil {
		return ExerciseHistory{}, err
	}

	slotsByWorkout := map[uuid.UUID][]models.WorkoutExercise{}
	for _, slot := range slots {
		if _, live := parents[slot.WorkoutID]; !live {
			continue
		}
		slotsByWorkout[slot.WorkoutID] = append(slotsByWorkout[slot.WorkoutID], slot)
	}

	allTime := newExerciseStats()
	for workoutID, group := range slotsByWorkout {
		slices.SortFunc(group, func(a, b models.WorkoutExercise) int {
			if a.OrderIndex != b.OrderIndex {
				if a.OrderIndex < b.OrderIndex {
					return -1
				}

				return 1
			}

			return strings.Compare(a.ID.String(), b.ID.String())
		})
		parent := parents[workoutID]
		session := HistorySession{
			WorkoutID:     workoutID,
			Title:         parent.Title,
			ScheduledDate: parent.ScheduledDate,
			StartedAt:     parent.StartedAt,
			EndedAt:       parent.EndedAt,
			PerformedAt:   workoutInstant(parent),
			Sets:          []HistorySetView{},
		}
		stats := newExerciseStats()
		anyCompleted := false
		for _, slot := range group {
			sets := slices.Clone(slot.WorkoutSets)
			slices.SortFunc(sets, func(a, b models.WorkoutSet) int {
				if a.SetIndex != b.SetIndex {
					if a.SetIndex < b.SetIndex {
						return -1
					}

					return 1
				}

				return strings.Compare(a.ID.String(), b.ID.String())
			})
			for _, set := range sets {
				session.Sets = append(session.Sets, HistorySetView{
					ID:                set.ID,
					WorkoutExerciseID: set.WorkoutExerciseID,
					SetIndex:          set.SetIndex,
					SetType:           set.SetType,
					WeightKg:          set.WeightKg,
					Reps:              set.Reps,
					RIR:               set.RIR,
					CompletedAt:       set.CompletedAt,
				})
				if set.CompletedAt != nil {
					anyCompleted = true
				}
				if countableSet(set) {
					stats.add(set)
				}
			}
		}
		// A session enters history when anything was actually
		// performed in it (a completed set of any type, warm-up
		// included); volume, records, and trend below still fold
		// countable (non-warm-up) sets only.
		if !anyCompleted {
			continue
		}
		session.VolumeKg = stats.volumeKg
		session.BestWeightKg = stats.bestWeight
		session.BestEstimated1RMKg = stats.bestE1RM
		history.Sessions = append(history.Sessions, session)

		// Fold the session into the all-time records. Volume is
		// a per-session record, so track the best single
		// session separately from the all-history fold.
		for weight, reps := range stats.repsAtWeight {
			if reps > allTime.repsAtWeight[weight] {
				allTime.repsAtWeight[weight] = reps
			}
		}
		allTime.bestWeight = maxFloatPtr(allTime.bestWeight, stats.bestWeight)
		allTime.bestE1RM = maxFloatPtr(allTime.bestE1RM, stats.bestE1RM)
		volume := stats.volumeKg
		allTime.bestSingleWorkoutVolume = maxFloatPtr(allTime.bestSingleWorkoutVolume, &volume)
		if stats.bestE1RM != nil {
			history.Trend = append(history.Trend, TrendPoint{
				WorkoutID:      workoutID,
				PerformedAt:    session.PerformedAt,
				Estimated1RMKg: *stats.bestE1RM,
			})
		}
	}

	slices.SortFunc(history.Sessions, func(a, b HistorySession) int {
		if !a.PerformedAt.Equal(b.PerformedAt) {
			if a.PerformedAt.Before(b.PerformedAt) {
				return -1
			}

			return 1
		}

		return strings.Compare(a.WorkoutID.String(), b.WorkoutID.String())
	})
	slices.SortFunc(history.Trend, func(a, b TrendPoint) int {
		if !a.PerformedAt.Equal(b.PerformedAt) {
			if a.PerformedAt.Before(b.PerformedAt) {
				return -1
			}

			return 1
		}

		return strings.Compare(a.WorkoutID.String(), b.WorkoutID.String())
	})

	// All-time records: the same metrics Summary reports per
	// workout, here over the exercise's whole history. The fold
	// above already holds the bests; volume is the best single
	// session, carried in bestSingleWorkoutVolume.
	records := []PR{}
	if allTime.bestWeight != nil {
		records = append(records, PR{ExerciseID: exerciseID, ExerciseName: exercise.Name, Metric: PRMaxWeight, Value: *allTime.bestWeight})
	}
	if allTime.bestE1RM != nil {
		records = append(records, PR{ExerciseID: exerciseID, ExerciseName: exercise.Name, Metric: PREstimatedOneRM, Value: *allTime.bestE1RM})
	}
	if allTime.bestSingleWorkoutVolume != nil && *allTime.bestSingleWorkoutVolume > 0 {
		records = append(records, PR{ExerciseID: exerciseID, ExerciseName: exercise.Name, Metric: PRTotalVolume, Value: *allTime.bestSingleWorkoutVolume})
	}
	weights := make([]float64, 0, len(allTime.repsAtWeight))
	for weight := range allTime.repsAtWeight {
		weights = append(weights, weight)
	}
	slices.Sort(weights)
	for _, weight := range weights {
		w := weight
		records = append(records, PR{
			ExerciseID:   exerciseID,
			ExerciseName: exercise.Name,
			Metric:       PRMaxRepsAtWeight,
			Value:        float64(allTime.repsAtWeight[weight]),
			WeightKg:     &w,
		})
	}
	slices.SortFunc(records, func(a, b PR) int {
		if c := strings.Compare(a.Metric, b.Metric); c != 0 {
			return c
		}
		aw, bw := derefFloat(a.WeightKg), derefFloat(b.WeightKg)
		if aw != bw {
			if aw < bw {
				return -1
			}

			return 1
		}

		return strings.Compare(a.ExerciseID.String(), b.ExerciseID.String())
	})
	history.PersonalRecords = records

	return history, nil
}

// liveParents maps each slot's parent workout id to its live
// workout row. Slots under a soft-deleted or missing workout
// are absent, so their sets never enter history.
func liveParents(ctx context.Context, slots []models.WorkoutExercise) (map[uuid.UUID]models.Workout, error) {
	seen := map[uuid.UUID]bool{}
	ids := []uuid.UUID{}
	for _, slot := range slots {
		if !seen[slot.WorkoutID] {
			seen[slot.WorkoutID] = true
			ids = append(ids, slot.WorkoutID)
		}
	}
	out := map[uuid.UUID]models.Workout{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := models.Query[models.Workout]().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}

	return out, nil
}

// Telemetry returns the live endurance telemetry record for a
// workout, or nil when none was recorded. It is the exported
// form of the lookup Summary uses for non-lift workouts, so
// workout detail reports the same distance and pace.
func (s *Service) Telemetry(ctx context.Context, workoutID uuid.UUID) (*models.EnduranceTelemetry, error) {
	row, err := models.Query[models.EnduranceTelemetry]().WhereEq("workout_id", workoutID).First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}

		return nil, err
	}

	return &row, nil
}
