package workouts

import (
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"uuid"

	"app/models"
)

// Personal-record metrics reported by Summary. The first three are
// the metric values in openapi.yaml's PersonalRecord enum; the last
// is the reps-at-a-weight record from the issue #32 brief, carried
// with its weight in PR.WeightKg.
const (
	PRMaxWeight       = "max_weight_kg"
	PREstimatedOneRM  = "estimated_one_rm_kg"
	PRTotalVolume     = "total_volume_kg"
	PRMaxRepsAtWeight = "max_reps_at_weight"
)

// PR is one personal record set by the summarized workout: a metric
// whose value for an exercise beat every prior workout's value.
// WeightKg is set only for PRMaxRepsAtWeight, naming the weight the
// record repetitions were performed at.
type PR struct {
	ExerciseID   uuid.UUID
	ExerciseName string
	Metric       string
	Value        float64
	WeightKg     *float64
}

// MuscleGroupVolume is one primary muscle's working-set volume in
// the summarized workout (openapi.yaml MuscleGroupVolume).
type MuscleGroupVolume struct {
	PrimaryMuscle string
	VolumeKg      float64
	Sets          int64
}

// EstimatedOneRM is one exercise's best Epley estimate in the
// summarized workout (openapi.yaml EstimatedOneRM).
type EstimatedOneRM struct {
	ExerciseID     uuid.UUID
	ExerciseName   string
	Estimated1RMKg float64
}

// Summary is the derived post-workout summary (#32): weighted muscle
// sets (primary 1.0, secondary 0.5 per countable set), records
// versus all prior history, per-exercise Epley estimates, and
// weighted sets across the workout's ISO week. Warm-up and
// unperformed sets never count. Nothing is stored; every call
// recomputes from live rows.
type Summary struct {
	WorkoutID     uuid.UUID
	Discipline    string
	Title         string
	StartedAt     *time.Time
	EndedAt       *time.Time
	DurationSec   *int64
	TotalVolumeKg *float64

	MuscleSets        map[string]float64
	MuscleGroupVolume []MuscleGroupVolume
	PRs               []PR
	E1RM              map[uuid.UUID]float64
	EstimatedOneRM    []EstimatedOneRM
	WeekMuscleSets    map[string]float64

	TotalDistanceM *float64
	AvgPaceSecKm   *float64
}

// estimatedOneRM applies the Epley formula, weight × (1 + reps/30).
// It reports false for bodyweight or degenerate sets (no weight, or
// zero reps), which have no estimate.
func estimatedOneRM(weightKg float64, reps int64) (float64, bool) {
	if weightKg <= 0 || reps <= 0 {
		return 0, false
	}

	return weightKg * (1 + float64(reps)/30), true
}

// countableSet reports whether a set counts toward volume, muscle
// sets, estimates, and records: a performed set (completed_at set)
// of any type except warm-up. Planned-but-unperformed sets never
// count, however heavy their prescribed load.
func countableSet(set models.WorkoutSet) bool {
	return set.SetType != models.SetTypeWarmup && set.CompletedAt != nil
}

// setVolumeKg is a set's weight × reps, with missing weight or reps
// contributing zero (a bodyweight set still counts as a set, it
// just moves no load).
func setVolumeKg(set models.WorkoutSet) float64 {
	if set.WeightKg == nil || set.Reps == nil {
		return 0
	}

	return *set.WeightKg * float64(*set.Reps)
}

// secondaryMuscles lists an exercise's distinct secondary muscles,
// excluding blanks and the primary muscle itself.
func secondaryMuscles(exercise models.Exercise) []string {
	if exercise.SecondaryMuscles == nil {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, muscle := range exercise.SecondaryMuscles.V {
		muscle = strings.TrimSpace(muscle)
		if muscle == "" || muscle == exercise.PrimaryMuscle || seen[muscle] {
			continue
		}
		seen[muscle] = true
		out = append(out, muscle)
	}

	return out
}

// addWeightedSets credits countableSets performed sets to acc: the
// primary muscle at 1.0 per set, each secondary muscle at 0.5.
func addWeightedSets(acc map[string]float64, primary string, secondaries []string, countableSets int) {
	if countableSets <= 0 || primary == "" {
		return
	}
	acc[primary] += float64(countableSets)
	for _, muscle := range secondaries {
		acc[muscle] += 0.5 * float64(countableSets)
	}
}

// workoutAnchorDate is the calendar day that places a workout in
// its ISO week: the scheduled date when planned, otherwise the day
// it started, ended, or was created, in that order.
func workoutAnchorDate(workout models.Workout) date.Date {
	if workout.ScheduledDate != nil {
		return *workout.ScheduledDate
	}
	if workout.StartedAt != nil {
		return date.Of(*workout.StartedAt)
	}
	if workout.EndedAt != nil {
		return date.Of(*workout.EndedAt)
	}

	return date.Of(workout.CreatedAt)
}

// isoWeekKey is a date's ISO 8601 week as (ISO year, week number).
func isoWeekKey(d date.Date) (int, int) {
	return d.In(time.UTC).ISOWeek()
}

// sameISOWeek reports whether two anchor days share an ISO week.
func sameISOWeek(a, b date.Date) bool {
	ay, aw := isoWeekKey(a)
	by, bw := isoWeekKey(b)

	return ay == by && aw == bw
}

// workoutInstant is when a workout was performed, for ordering
// history: its start when it has one, otherwise its end, then
// its scheduled date at midnight UTC, then its creation time.
// The end outranks the scheduled date so two lifts on the same
// scheduled day still order correctly when only their end times
// differ. A later lift never belongs to an earlier workout's
// history.
func workoutInstant(workout models.Workout) time.Time {
	if workout.StartedAt != nil {
		return *workout.StartedAt
	}
	if workout.EndedAt != nil {
		return *workout.EndedAt
	}
	if workout.ScheduledDate != nil {
		return workout.ScheduledDate.In(time.UTC)
	}

	return workout.CreatedAt
}

// exerciseStats accumulates one exercise's countable work: volume,
// best weight, best estimate, and the most reps performed at each
// weight. For prior history it also carries the best
// single-workout volume, which volumeKg alone (an all-history
// total) cannot express.
type exerciseStats struct {
	countableSets           int
	volumeKg                float64
	bestWeight              *float64
	bestE1RM                *float64
	repsAtWeight            map[float64]int64
	bestSingleWorkoutVolume *float64
}

func newExerciseStats() *exerciseStats {
	return &exerciseStats{repsAtWeight: map[float64]int64{}}
}

// add folds one countable set into the stats.
func (st *exerciseStats) add(set models.WorkoutSet) {
	st.countableSets++
	st.volumeKg += setVolumeKg(set)
	if set.WeightKg != nil {
		weight := *set.WeightKg
		if st.bestWeight == nil || weight > *st.bestWeight {
			st.bestWeight = &weight
		}
		if set.Reps != nil && *set.Reps > st.repsAtWeight[weight] {
			st.repsAtWeight[weight] = *set.Reps
		}
		if estimate, ok := estimatedOneRM(weight, derefInt64(set.Reps)); ok {
			if st.bestE1RM == nil || estimate > *st.bestE1RM {
				st.bestE1RM = &estimate
			}
		}
	}
}

func derefInt64(v *int64) int64 {
	if v == nil {
		return 0
	}

	return *v
}

func maxFloatPtr(a, b *float64) *float64 {
	if a == nil {
		return b
	}
	if b == nil || *a >= *b {
		return a
	}

	return b
}

// loadExercises fetches the live exercise-library rows for ids. A
// soft-deleted or missing exercise is simply absent from the map,
// and slots naming it contribute no muscles or statistics.
func loadExercises(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]models.Exercise, error) {
	out := map[uuid.UUID]models.Exercise{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := models.Query[models.Exercise]().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}

	return out, nil
}

// Detail is one workout loaded once with everything read
// surfaces report about it: the workout row with its children,
// its endurance telemetry when one was recorded (endurance
// disciplines only), and its derived Summary. Detail computes
// the summary from the already-loaded row and telemetry instead
// of loading the workout (and telemetry) a second time.
type Detail struct {
	Workout   models.Workout
	Telemetry *models.EnduranceTelemetry
	Summary   Summary
}

// Summary computes the derived summary for one workout from live
// rows only. Lift workouts get volume, weighted muscle sets,
// estimates, records versus prior history, and
// ISO-week muscle sets. Other disciplines carry no strength data;
// their distance and pace pass through from telemetry when present.
func (s *Service) Summary(ctx context.Context, workoutID uuid.UUID) (Summary, error) {
	detail, err := s.Detail(ctx, workoutID)
	if err != nil {
		return Summary{}, err
	}

	return detail.Summary, nil
}

// Detail loads a workout once and computes its summary from
// that loaded row (and telemetry, loaded once for endurance
// disciplines), so callers such as MCP workout detail never
// pay for a second Get through Summary.
func (s *Service) Detail(ctx context.Context, workoutID uuid.UUID) (Detail, error) {
	row, err := s.Get(ctx, workoutID)
	if err != nil {
		return Detail{}, err
	}

	return s.detailFor(ctx, row)
}

// detailFor computes the summary for an already-loaded workout.
// Endurance telemetry loads here exactly once and is returned
// alongside the summary, so distance and pace are never read
// twice.
func (s *Service) detailFor(ctx context.Context, row models.Workout) (Detail, error) {
	summary := Summary{
		WorkoutID:         row.ID,
		Discipline:        row.Discipline,
		Title:             row.Title,
		StartedAt:         row.StartedAt,
		EndedAt:           row.EndedAt,
		DurationSec:       row.DurationSec,
		MuscleSets:        map[string]float64{},
		MuscleGroupVolume: []MuscleGroupVolume{},
		PRs:               []PR{},
		E1RM:              map[uuid.UUID]float64{},
		EstimatedOneRM:    []EstimatedOneRM{},
		WeekMuscleSets:    map[string]float64{},
	}
	if row.Discipline != models.DisciplineLift {
		record, err := s.Telemetry(ctx, row.ID)
		if err != nil {
			return Detail{}, err
		}
		if record != nil {
			summary.TotalDistanceM = record.DistanceM
			summary.AvgPaceSecKm = record.AvgPaceSecKm
		}

		return Detail{Workout: row, Telemetry: record, Summary: summary}, nil
	}

	volume := 0.0
	statsByExercise := map[uuid.UUID]*exerciseStats{}
	exercisesByID, err := loadExercises(ctx, distinctSlotExercises(row.WorkoutExercises))
	if err != nil {
		return Detail{}, err
	}
	primaryVolume := map[string]*MuscleGroupVolume{}
	for _, slot := range row.WorkoutExercises {
		exercise, ok := exercisesByID[slot.ExerciseID]
		if !ok {
			continue
		}
		stats, seen := statsByExercise[slot.ExerciseID]
		if !seen {
			stats = newExerciseStats()
			statsByExercise[slot.ExerciseID] = stats
		}
		before := stats.countableSets
		beforeVolume := stats.volumeKg
		for _, set := range slot.WorkoutSets {
			if !countableSet(set) {
				continue
			}
			stats.add(set)
			volume += setVolumeKg(set)
		}
		counted := stats.countableSets - before
		if counted == 0 {
			continue
		}
		addWeightedSets(summary.MuscleSets, exercise.PrimaryMuscle, secondaryMuscles(exercise), counted)
		group := primaryVolume[exercise.PrimaryMuscle]
		if group == nil {
			group = &MuscleGroupVolume{PrimaryMuscle: exercise.PrimaryMuscle}
			primaryVolume[exercise.PrimaryMuscle] = group
		}
		group.Sets += int64(counted)
		group.VolumeKg += stats.volumeKg - beforeVolume
	}
	total := volume
	summary.TotalVolumeKg = &total
	for _, group := range primaryVolume {
		summary.MuscleGroupVolume = append(summary.MuscleGroupVolume, *group)
	}
	slices.SortFunc(summary.MuscleGroupVolume, func(a, b MuscleGroupVolume) int {
		return strings.Compare(a.PrimaryMuscle, b.PrimaryMuscle)
	})

	for exerciseID, stats := range statsByExercise {
		if stats.bestE1RM != nil {
			summary.E1RM[exerciseID] = *stats.bestE1RM
			summary.EstimatedOneRM = append(summary.EstimatedOneRM, EstimatedOneRM{
				ExerciseID:     exerciseID,
				ExerciseName:   exercisesByID[exerciseID].Name,
				Estimated1RMKg: *stats.bestE1RM,
			})
		}
	}
	slices.SortFunc(summary.EstimatedOneRM, func(a, b EstimatedOneRM) int {
		if c := strings.Compare(a.ExerciseName, b.ExerciseName); c != 0 {
			return c
		}

		return strings.Compare(a.ExerciseID.String(), b.ExerciseID.String())
	})

	prior, err := priorStats(ctx, row, exerciseIDsOf(statsByExercise))
	if err != nil {
		return Detail{}, err
	}
	summary.PRs = recordsBeaten(statsByExercise, exercisesByID, prior)

	weekSets, err := weekMuscleSets(ctx, row, exercisesByID)
	if err != nil {
		return Detail{}, err
	}
	summary.WeekMuscleSets = weekSets

	return Detail{Workout: row, Summary: summary}, nil
}

func distinctSlotExercises(slots []models.WorkoutExercise) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := []uuid.UUID{}
	for _, slot := range slots {
		if !seen[slot.ExerciseID] {
			seen[slot.ExerciseID] = true
			out = append(out, slot.ExerciseID)
		}
	}

	return out
}

func exerciseIDsOf(stats map[uuid.UUID]*exerciseStats) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(stats))
	for id := range stats {
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})

	return out
}

// priorStats folds the countable sets of every live workout
// performed before self for the given exercises into per-exercise
// history: best weight, best estimate, most reps at each weight,
// and best single-workout volume. Warm-up and unperformed sets
// are excluded, as in the current workout. Later workouts never
// enter an earlier workout's history, and a soft-deleted parent
// workout contributes nothing (its children may still be live).
func priorStats(ctx context.Context, self models.Workout, exerciseIDs []uuid.UUID) (map[uuid.UUID]*exerciseStats, error) {
	volumeByWorkoutExercise := map[[2]uuid.UUID]float64{}
	out := map[uuid.UUID]*exerciseStats{}
	if len(exerciseIDs) == 0 {
		return out, nil
	}

	slots, err := models.Query[models.WorkoutExercise]().
		WhereIn("exercise_id", exerciseIDs).
		WhereNe("workout_id", self.ID).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(slots) == 0 {
		return out, nil
	}

	parents, err := liveParentInstants(ctx, slots)
	if err != nil {
		return nil, err
	}
	selfInstant := workoutInstant(self)
	slotByID := map[uuid.UUID]models.WorkoutExercise{}
	slotIDs := []uuid.UUID{}
	for _, slot := range slots {
		instant, live := parents[slot.WorkoutID]
		if !live || !instant.Before(selfInstant) {
			continue
		}
		slotByID[slot.ID] = slot
		slotIDs = append(slotIDs, slot.ID)
	}
	if len(slotIDs) == 0 {
		return out, nil
	}

	sets, err := models.Query[models.WorkoutSet]().
		WhereIn("workout_exercise_id", slotIDs).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, set := range sets {
		if !countableSet(set) {
			continue
		}
		slot := slotByID[set.WorkoutExerciseID]
		stats, seen := out[slot.ExerciseID]
		if !seen {
			stats = newExerciseStats()
			out[slot.ExerciseID] = stats
		}
		stats.add(set)
		key := [2]uuid.UUID{slot.WorkoutID, slot.ExerciseID}
		volumeByWorkoutExercise[key] += setVolumeKg(set)
	}
	for key, volume := range volumeByWorkoutExercise {
		exerciseID := key[1]
		stats, seen := out[exerciseID]
		if !seen {
			continue
		}
		v := volume
		stats.bestSingleWorkoutVolume = maxFloatPtr(stats.bestSingleWorkoutVolume, &v)
	}

	return out, nil
}

// liveParentInstants maps each slot's parent workout id to its
// performed instant, considering live (not soft-deleted) parents
// only. Slots whose parent is deleted or missing are absent.
func liveParentInstants(ctx context.Context, slots []models.WorkoutExercise) (map[uuid.UUID]time.Time, error) {
	seen := map[uuid.UUID]bool{}
	ids := []uuid.UUID{}
	for _, slot := range slots {
		if !seen[slot.WorkoutID] {
			seen[slot.WorkoutID] = true
			ids = append(ids, slot.WorkoutID)
		}
	}
	out := map[uuid.UUID]time.Time{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := models.Query[models.Workout]().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = workoutInstant(row)
	}

	return out, nil
}

// recordsBeaten lists the records this workout set: one entry per
// metric whose current value strictly beats prior history (any
// first effort counts, with no history to beat). Ordered by
// exercise name, metric, then weight for a stable response.
func recordsBeaten(current map[uuid.UUID]*exerciseStats, exercises map[uuid.UUID]models.Exercise, prior map[uuid.UUID]*exerciseStats) []PR {
	prs := []PR{}
	for exerciseID, stats := range current {
		name := exercises[exerciseID].Name
		history := prior[exerciseID]
		var priorWeight, priorE1RM *float64
		var priorReps map[float64]int64
		if history != nil {
			priorWeight = history.bestWeight
			priorE1RM = history.bestE1RM
			priorReps = history.repsAtWeight
		}
		if stats.bestWeight != nil && (priorWeight == nil || *stats.bestWeight > *priorWeight) {
			prs = append(prs, PR{ExerciseID: exerciseID, ExerciseName: name, Metric: PRMaxWeight, Value: *stats.bestWeight})
		}
		if stats.bestE1RM != nil && (priorE1RM == nil || *stats.bestE1RM > *priorE1RM) {
			prs = append(prs, PR{ExerciseID: exerciseID, ExerciseName: name, Metric: PREstimatedOneRM, Value: *stats.bestE1RM})
		}
		var priorVolume *float64
		if history != nil {
			priorVolume = history.bestSingleWorkoutVolume
		}
		if stats.volumeKg > 0 && (priorVolume == nil || stats.volumeKg > *priorVolume) {
			prs = append(prs, PR{ExerciseID: exerciseID, ExerciseName: name, Metric: PRTotalVolume, Value: stats.volumeKg})
		}
		weights := make([]float64, 0, len(stats.repsAtWeight))
		for weight := range stats.repsAtWeight {
			weights = append(weights, weight)
		}
		slices.Sort(weights)
		for _, weight := range weights {
			if stats.repsAtWeight[weight] > priorReps[weight] {
				w := weight
				prs = append(prs, PR{
					ExerciseID:   exerciseID,
					ExerciseName: name,
					Metric:       PRMaxRepsAtWeight,
					Value:        float64(stats.repsAtWeight[weight]),
					WeightKg:     &w,
				})
			}
		}
	}
	slices.SortFunc(prs, func(a, b PR) int {
		if c := strings.Compare(a.ExerciseName, b.ExerciseName); c != 0 {
			return c
		}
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

	return prs
}

func derefFloat(v *float64) float64 {
	if v == nil {
		return 0
	}

	return *v
}

// weekMuscleSets sums weighted muscle sets over every live lift
// workout in the summarized workout's ISO week, itself included.
// alreadyLoaded supplies the summarized workout's exercises when
// its own rows need no refetch; other weeks' exercises load here.
// A soft-deleted summarized workout is absent from the live query,
// so its loaded slots are credited explicitly.
func weekMuscleSets(ctx context.Context, self models.Workout, alreadyLoaded map[uuid.UUID]models.Exercise) (map[string]float64, error) {
	acc := map[string]float64{}
	anchor := workoutAnchorDate(self)

	workouts, err := models.Query[models.Workout]().
		WhereEq("discipline", models.DisciplineLift).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	weekIDs := []uuid.UUID{}
	inWeek := map[uuid.UUID]bool{}
	for _, workout := range workouts {
		if sameISOWeek(workoutAnchorDate(workout), anchor) {
			weekIDs = append(weekIDs, workout.ID)
			inWeek[workout.ID] = true
		}
	}
	if len(weekIDs) > 0 {
		slots, err := models.Query[models.WorkoutExercise]().
			WhereIn("workout_id", weekIDs).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		if len(slots) > 0 {
			slotIDs := make([]uuid.UUID, 0, len(slots))
			exerciseIDs := []uuid.UUID{}
			seenExercise := map[uuid.UUID]bool{}
			for _, slot := range slots {
				slotIDs = append(slotIDs, slot.ID)
				if !seenExercise[slot.ExerciseID] {
					seenExercise[slot.ExerciseID] = true
					exerciseIDs = append(exerciseIDs, slot.ExerciseID)
				}
			}
			sets, err := models.Query[models.WorkoutSet]().
				WhereIn("workout_exercise_id", slotIDs).
				Get(ctx)
			if err != nil {
				return nil, err
			}
			counts := countableSetsBySlot(sets)
			exercises, err := loadExercises(ctx, exerciseIDs)
			if err != nil {
				return nil, err
			}
			for id, exercise := range alreadyLoaded {
				if _, seen := exercises[id]; !seen {
					exercises[id] = exercise
				}
			}
			for _, slot := range slots {
				exercise, ok := exercises[slot.ExerciseID]
				if !ok {
					continue
				}
				addWeightedSets(acc, exercise.PrimaryMuscle, secondaryMuscles(exercise), counts[slot.ID])
			}
		}
	}

	if !inWeek[self.ID] {
		for _, slot := range self.WorkoutExercises {
			exercise, ok := alreadyLoaded[slot.ExerciseID]
			if !ok {
				continue
			}
			counted := 0
			for _, set := range slot.WorkoutSets {
				if countableSet(set) {
					counted++
				}
			}
			addWeightedSets(acc, exercise.PrimaryMuscle, secondaryMuscles(exercise), counted)
		}
	}

	return acc, nil
}

// countableSetsBySlot counts countable sets per workout exercise.
func countableSetsBySlot(sets []models.WorkoutSet) map[uuid.UUID]int {
	counts := map[uuid.UUID]int{}
	for _, set := range sets {
		if countableSet(set) {
			counts[set.WorkoutExerciseID]++
		}
	}

	return counts
}
