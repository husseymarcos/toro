package workouts

import (
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"uuid"

	"app/models"
	"app/services/guardrails"
)

// Analytics range defaults and bounds. A range with neither bound
// covers the twelve ISO weeks ending on the current week; the
// widest accepted range is two years.
const (
	defaultAnalyticsWeeks = 12
	maxAnalyticsDays      = 732
)

// MuscleSetsWeek is one muscle group's weighted sets aligned to
// the snapshot's Weeks: primary muscle 1.0 and each secondary
// 0.5 per countable set, exactly as Summary credits them.
type MuscleSetsWeek struct {
	Muscle string
	Sets   []float64
}

// WeeklyLoad is one ISO week's combined session-RPE load:
// duration in minutes multiplied by RPE, summed over completed
// workouts of every discipline plus completed padel matches
// (issue #79). ByDiscipline carries all five disciplines and the
// padel activity (zero when a week has none).
type WeeklyLoad struct {
	Week         date.Date
	Total        float64
	ByDiscipline map[string]float64
}

// E1RMTrendPoint is one workout's best Epley estimate for the
// chosen exercise.
type E1RMTrendPoint struct {
	Date           date.Date
	WorkoutID      uuid.UUID
	Estimated1RMKg float64
}

// EasyPacePoint is one easy run's recorded average pace. A run
// is easy when it is not hard under the guardrails rules (no
// interval step and no steady target faster than the threshold
// pace); runs with no steps at all are easy by that definition.
type EasyPacePoint struct {
	Date         date.Date
	WorkoutID    uuid.UUID
	AvgPaceSecKm float64
	DistanceM    *float64
}

// ExerciseOption is one exercise with at least one estimated-1RM
// point in range: the web picker's choices.
type ExerciseOption struct {
	ID   uuid.UUID
	Name string
}

// Analytics is the derived trend snapshot behind GET
// /api/analytics and the web Analytics page (issue #59). Every
// series folds live, completed workouts whose anchor date
// (scheduled, else started, ended, created) falls inside
// [From, To]; planned and skipped sessions, soft-deleted rows,
// warm-up and unperformed sets never count. Weeks lists every
// ISO-week Monday the range touches, and the per-week arrays
// align to it, zero-filled where nothing was logged.
type Analytics struct {
	From               date.Date
	To                 date.Date
	Weeks              []date.Date
	WeeklySetsByMuscle []MuscleSetsWeek
	WeeklyRunningKm    []float64
	WeeklyLoad         []WeeklyLoad
	E1RMExerciseID     *uuid.UUID
	E1RMExerciseName   *string
	E1RMTrend          []E1RMTrendPoint
	Exercises          []ExerciseOption
	EasyRunPaceTrend   []EasyPacePoint
	// DailyTrainingLoad is one point per calendar day in
	// [From, To]: summed training stress (recorded TSS, else
	// pace TSS, else normalized session RPE) with ATL/CTL/TSB
	// folded from the earliest completed history, so values at
	// a date do not depend on the queried range start (#62).
	DailyTrainingLoad []DailyLoad
}

// ResolveAnalyticsRange fills omitted bounds with the default
// twelve-week window ending today (the application clock's
// today) and validates the result: from must not be after to,
// and the span must not exceed two years. Violations are
// ValidationErrors the handlers render as 400s.
func (s *Service) ResolveAnalyticsRange(ctx context.Context, from, to *date.Date) (date.Date, date.Date, error) {
	resolvedTo := date.Today(ctx)
	if to != nil {
		resolvedTo = *to
	}
	resolvedFrom := mondayOf(resolvedTo).AddDays(-7 * (defaultAnalyticsWeeks - 1))
	if from != nil {
		resolvedFrom = *from
	}
	if resolvedFrom.After(resolvedTo) {
		return date.Date{}, date.Date{}, &ValidationError{Fields: map[string][]string{
			"from": {"The from field must be on or before the to field."},
		}}
	}
	if resolvedFrom.DaysUntil(resolvedTo) > maxAnalyticsDays {
		return date.Date{}, date.Date{}, &ValidationError{Fields: map[string][]string{
			"from": {"The date range must not exceed 2 years."},
		}}
	}

	return resolvedFrom, resolvedTo, nil
}

// weekMondays lists the Monday of every ISO week from's week
// through to's week, inclusive.
func weekMondays(from, to date.Date) []date.Date {
	weeks := []date.Date{}
	for week := mondayOf(from); !week.After(to); week = week.AddDays(7) {
		weeks = append(weeks, week)
	}

	return weeks
}

// sessionRPELoad is one workout's session-RPE load: duration in
// minutes times RPE. Duration comes from duration_sec when set,
// else from ended_at minus started_at. It reports false when
// either input is missing or non-positive, so such workouts
// contribute no load.
func sessionRPELoad(workout models.Workout) (float64, bool) {
	if workout.RPE == nil {
		return 0, false
	}
	var seconds float64
	switch {
	case workout.DurationSec != nil && *workout.DurationSec > 0:
		seconds = float64(*workout.DurationSec)
	case workout.StartedAt != nil && workout.EndedAt != nil:
		seconds = workout.EndedAt.Sub(*workout.StartedAt).Seconds()
	}
	if seconds <= 0 {
		return 0, false
	}

	return seconds / 60 * *workout.RPE, true
}

// e1rmCandidate is one exercise's trend standing when the
// default exercise is picked: most trend points in range wins,
// then name, then id, so the choice is deterministic.
type e1rmCandidate struct {
	id     uuid.UUID
	name   string
	points int
}

func chooseDefaultExercise(candidates []e1rmCandidate) *e1rmCandidate {
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		switch {
		case candidate.points > best.points:
			best = candidate
		case candidate.points == best.points && candidate.name < best.name:
			best = candidate
		case candidate.points == best.points && candidate.name == best.name &&
			strings.Compare(candidate.id.String(), best.id.String()) < 0:
			best = candidate
		}
	}

	return &best
}

// Analytics computes the trend snapshot for an inclusive anchor
// range. exerciseID picks the estimated-1RM trend's exercise;
// nil picks the exercise with the most trend points in range
// (see chooseDefaultExercise). A non-nil id naming no live
// exercise is a ValidationError; a live exercise with no
// countable sets in range yields an empty trend.
func (s *Service) Analytics(ctx context.Context, from, to date.Date, exerciseID *uuid.UUID) (Analytics, error) {
	weeks := weekMondays(from, to)
	weekIndex := map[date.Date]int{}
	for i, week := range weeks {
		weekIndex[week] = i
	}

	snapshot := Analytics{
		From:               from,
		To:                 to,
		Weeks:              weeks,
		WeeklySetsByMuscle: []MuscleSetsWeek{},
		WeeklyRunningKm:    make([]float64, len(weeks)),
		WeeklyLoad:         make([]WeeklyLoad, len(weeks)),
		E1RMTrend:          []E1RMTrendPoint{},
		Exercises:          []ExerciseOption{},
		EasyRunPaceTrend:   []EasyPacePoint{},
		DailyTrainingLoad:  []DailyLoad{},
	}
	for i, week := range weeks {
		snapshot.WeeklyLoad[i] = WeeklyLoad{
			Week: week,
			ByDiscipline: map[string]float64{
				models.DisciplineLift:   0,
				models.DisciplineRun:    0,
				models.DisciplineBike:   0,
				models.DisciplineSwim:   0,
				models.DisciplineBrick:  0,
				models.PadelActivityKey: 0,
			},
		}
	}

	rows, err := models.Query[models.Workout]().
		With("workout_exercises.workout_sets", "steps").
		Get(ctx)
	if err != nil {
		return Analytics{}, err
	}

	type slotCredit struct {
		slot      models.WorkoutExercise
		weekIdx   int
		countable int
	}
	var credits []slotCredit
	liftExerciseIDs := []uuid.UUID{}
	seenLiftExercise := map[uuid.UUID]bool{}
	// Best estimate per exercise per workout, plus each
	// workout's anchor and instant for ordering trend points.
	bestByExercise := map[uuid.UUID]map[uuid.UUID]float64{}
	anchorByWorkout := map[uuid.UUID]date.Date{}
	instantByWorkout := map[uuid.UUID]time.Time{}
	var runRows []models.Workout

	for _, row := range rows {
		anchor := workoutAnchorDate(row)
		if anchor.Before(from) || anchor.After(to) {
			continue
		}
		if row.Status != models.WorkoutStatusCompleted {
			continue
		}
		weekIdx := weekIndex[mondayOf(anchor)]
		anchorByWorkout[row.ID] = anchor
		instantByWorkout[row.ID] = workoutInstant(row)

		if load, ok := sessionRPELoad(row); ok {
			week := &snapshot.WeeklyLoad[weekIdx]
			week.Total += load
			week.ByDiscipline[row.Discipline] += load
		}

		switch row.Discipline {
		case models.DisciplineLift:
			for _, slot := range row.WorkoutExercises {
				countable := 0
				var best *float64
				for _, set := range slot.WorkoutSets {
					if !countableSet(set) {
						continue
					}
					countable++
					if estimate, ok := estimatedOneRM(derefFloat(set.WeightKg), derefInt64(set.Reps)); ok {
						best = maxFloatPtr(best, &estimate)
					}
				}
				if countable > 0 {
					credits = append(credits, slotCredit{slot: slot, weekIdx: weekIdx, countable: countable})
					if !seenLiftExercise[slot.ExerciseID] {
						seenLiftExercise[slot.ExerciseID] = true
						liftExerciseIDs = append(liftExerciseIDs, slot.ExerciseID)
					}
				}
				if best != nil {
					perWorkout := bestByExercise[slot.ExerciseID]
					if perWorkout == nil {
						perWorkout = map[uuid.UUID]float64{}
						bestByExercise[slot.ExerciseID] = perWorkout
					}
					if current, seen := perWorkout[row.ID]; !seen || *best > current {
						perWorkout[row.ID] = *best
					}
				}
			}
		case models.DisciplineRun:
			runRows = append(runRows, row)
		}
	}

	exercisesByID, err := loadExercises(ctx, liftExerciseIDs)
	if err != nil {
		return Analytics{}, err
	}

	// Weighted weekly sets per muscle. Slots whose exercise
	// row is gone contribute nothing, as in every other fold.
	setsByMuscle := map[string][]float64{}
	for _, credit := range credits {
		exercise, ok := exercisesByID[credit.slot.ExerciseID]
		if !ok {
			continue
		}
		for muscle, weighted := range weightedSetsByMuscle(exercise, credit.countable) {
			series := setsByMuscle[muscle]
			if series == nil {
				series = make([]float64, len(weeks))
				setsByMuscle[muscle] = series
			}
			series[credit.weekIdx] += weighted
		}
	}
	muscles := make([]string, 0, len(setsByMuscle))
	for muscle := range setsByMuscle {
		muscles = append(muscles, muscle)
	}
	slices.Sort(muscles)
	for _, muscle := range muscles {
		snapshot.WeeklySetsByMuscle = append(snapshot.WeeklySetsByMuscle, MuscleSetsWeek{
			Muscle: muscle,
			Sets:   setsByMuscle[muscle],
		})
	}

	if err := s.fillRunSeries(ctx, &snapshot, runRows, anchorByWorkout, instantByWorkout); err != nil {
		return Analytics{}, err
	}

	if err := snapshot.fillE1RMTrend(ctx, exercisesByID, bestByExercise, anchorByWorkout, instantByWorkout, exerciseID); err != nil {
		return Analytics{}, err
	}

	load, err := s.trainingLoad(ctx, rows, from, to)
	if err != nil {
		return Analytics{}, err
	}
	snapshot.DailyTrainingLoad = load.Daily

	// Completed padel matches add their session-RPE load to the
	// weekly totals under the padel activity key, anchored on
	// the played date inside [from, to] like every other load.
	matches, err := models.Query[models.PadelMatch]().Get(ctx)
	if err != nil {
		return Analytics{}, err
	}
	for _, match := range matches {
		if match.Status != models.PadelMatchStatusCompleted {
			continue
		}
		if match.PlayedDate.Before(from) || match.PlayedDate.After(to) {
			continue
		}
		if matchLoad, ok := padelSessionLoad(match); ok {
			week := &snapshot.WeeklyLoad[weekIndex[mondayOf(match.PlayedDate)]]
			week.Total += matchLoad
			week.ByDiscipline[models.PadelActivityKey] += matchLoad
		}
	}

	return snapshot, nil
}

// weightedSetsByMuscle credits one slot's countable sets to its
// muscles: primary 1.0 per set, each secondary 0.5.
func weightedSetsByMuscle(exercise models.Exercise, countable int) map[string]float64 {
	acc := map[string]float64{}
	addWeightedSets(acc, exercise.PrimaryMuscle, secondaryMuscles(exercise), countable)

	return acc
}

// fillE1RMTrend resolves the chosen exercise (validating an
// explicit id), builds its per-workout trend points in
// chronological order, and lists every exercise that has points
// in range as picker options.
func (a *Analytics) fillE1RMTrend(
	ctx context.Context,
	exercisesByID map[uuid.UUID]models.Exercise,
	bestByExercise map[uuid.UUID]map[uuid.UUID]float64,
	anchorByWorkout map[uuid.UUID]date.Date,
	instantByWorkout map[uuid.UUID]time.Time,
	exerciseID *uuid.UUID,
) error {
	trendByExercise := map[uuid.UUID][]E1RMTrendPoint{}
	candidates := []e1rmCandidate{}
	for id, perWorkout := range bestByExercise {
		exercise, ok := exercisesByID[id]
		if !ok || len(perWorkout) == 0 {
			continue
		}
		points := make([]E1RMTrendPoint, 0, len(perWorkout))
		for workoutID, estimate := range perWorkout {
			points = append(points, E1RMTrendPoint{
				Date:           anchorByWorkout[workoutID],
				WorkoutID:      workoutID,
				Estimated1RMKg: estimate,
			})
		}
		sortTrendPoints(points, instantByWorkout)
		trendByExercise[id] = points
		candidates = append(candidates, e1rmCandidate{id: id, name: exercise.Name, points: len(points)})
		a.Exercises = append(a.Exercises, ExerciseOption{ID: id, Name: exercise.Name})
	}
	slices.SortFunc(a.Exercises, func(x, y ExerciseOption) int {
		if c := strings.Compare(x.Name, y.Name); c != 0 {
			return c
		}

		return strings.Compare(x.ID.String(), y.ID.String())
	})

	var chosenID *uuid.UUID
	if exerciseID != nil {
		exercise, ok := exercisesByID[*exerciseID]
		if !ok {
			// The exercise may exist but hold no countable
			// sets in range, so it never entered the lift
			// fold. A dedicated lookup tells a live
			// exercise apart from an unknown id.
			live, err := loadExercises(ctx, []uuid.UUID{*exerciseID})
			if err != nil {
				return err
			}
			if _, liveOK := live[*exerciseID]; !liveOK {
				return &ValidationError{Fields: map[string][]string{
					"exercise_id": {"The selected exercise is invalid."},
				}}
			}
			exercise = live[*exerciseID]
		}
		a.E1RMExerciseName = &exercise.Name
		chosenID = exerciseID
	} else if best := chooseDefaultExercise(candidates); best != nil {
		id := best.id
		name := best.name
		a.E1RMExerciseName = &name
		chosenID = &id
	}

	if chosenID != nil {
		a.E1RMExerciseID = chosenID
		if points := trendByExercise[*chosenID]; points != nil {
			a.E1RMTrend = points
		}
	}

	return nil
}

// sortTrendPoints orders points by anchor date, then performed
// instant, then workout id, so same-day sessions keep a stable
// order.
func sortTrendPoints(points []E1RMTrendPoint, instantByWorkout map[uuid.UUID]time.Time) {
	slices.SortFunc(points, func(x, y E1RMTrendPoint) int {
		if x.Date != y.Date {
			if x.Date.Before(y.Date) {
				return -1
			}

			return 1
		}
		if xi, yi := instantByWorkout[x.WorkoutID], instantByWorkout[y.WorkoutID]; !xi.Equal(yi) {
			if xi.Before(yi) {
				return -1
			}

			return 1
		}

		return strings.Compare(x.WorkoutID.String(), y.WorkoutID.String())
	})
}

// fillRunSeries folds completed runs' telemetry into weekly
// kilometres and the easy-run pace trend. Telemetry loads once
// for the in-range runs; a run contributes pace only through
// its own live telemetry record.
func (s *Service) fillRunSeries(
	ctx context.Context,
	snapshot *Analytics,
	runRows []models.Workout,
	anchorByWorkout map[uuid.UUID]date.Date,
	instantByWorkout map[uuid.UUID]time.Time,
) error {
	if len(runRows) == 0 {
		return nil
	}
	runIDs := make([]uuid.UUID, 0, len(runRows))
	runByID := map[uuid.UUID]models.Workout{}
	for _, row := range runRows {
		runIDs = append(runIDs, row.ID)
		runByID[row.ID] = row
	}

	telemetry, err := models.Query[models.EnduranceTelemetry]().WhereIn("workout_id", runIDs).Get(ctx)
	if err != nil {
		return err
	}

	weekIndex := map[date.Date]int{}
	for i, week := range snapshot.Weeks {
		weekIndex[week] = i
	}
	for _, record := range telemetry {
		if record.DistanceM == nil {
			continue
		}
		anchor := anchorByWorkout[record.WorkoutID]
		snapshot.WeeklyRunningKm[weekIndex[mondayOf(anchor)]] += *record.DistanceM / 1000
	}

	for _, record := range telemetry {
		if record.AvgPaceSecKm == nil {
			continue
		}
		row := runByID[record.WorkoutID]
		steps := make([]guardrails.Step, 0, len(row.Steps))
		for _, step := range row.Steps {
			steps = append(steps, guardrails.Step{
				StepType:     step.StepType,
				PaceMinSecKm: step.PaceMinSecKm,
				PaceMaxSecKm: step.PaceMaxSecKm,
			})
		}
		hard := guardrails.IsHardRun(guardrails.Workout{
			Discipline: row.Discipline,
			Steps:      steps,
		}, s.guardrails.ThresholdPaceSecKm)
		if hard {
			continue
		}
		snapshot.EasyRunPaceTrend = append(snapshot.EasyRunPaceTrend, EasyPacePoint{
			Date:         anchorByWorkout[record.WorkoutID],
			WorkoutID:    record.WorkoutID,
			AvgPaceSecKm: *record.AvgPaceSecKm,
			DistanceM:    record.DistanceM,
		})
	}
	slices.SortFunc(snapshot.EasyRunPaceTrend, func(x, y EasyPacePoint) int {
		if x.Date != y.Date {
			if x.Date.Before(y.Date) {
				return -1
			}

			return 1
		}
		if xi, yi := instantByWorkout[x.WorkoutID], instantByWorkout[y.WorkoutID]; !xi.Equal(yi) {
			if xi.Before(yi) {
				return -1
			}

			return 1
		}

		return strings.Compare(x.WorkoutID.String(), y.WorkoutID.String())
	})

	return nil
}
