package progression

import (
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"uuid"

	"app/models"
)

// Service loads progression inputs from stored workouts and
// delegates the decision to SuggestProgression. It is read-only:
// nothing is ever written, so the endpoint and the future MCP
// tool compute on read exactly like the OpenAPI contract says.
type Service struct {
	// Increments optionally overrides the default per-equipment
	// load steps (kg). Nil means the defaults.
	Increments map[string]float64
}

// New builds the progression service.
func New(increments map[string]float64) *Service {
	return &Service{Increments: increments}
}

// Result is one exercise's computed suggestion with the
// identity the endpoint reports.
type Result struct {
	ExerciseID   uuid.UUID
	ExerciseName string
	Suggestion   Suggestion
}

// ForExercise computes the next-session targets for one
// exercise from its most recent performed session. ErrNotFound
// means no live exercise row exists with the id.
//
// History combines every slot for the exercise inside that
// session, and the prescription comes from those slots (first
// logged value per target, in slot order) with the library
// equipment; when no session was ever performed, the newest
// session overall still supplies the prescription, and with
// no slots at all the pure defaults apply. Sessions are
// ordered newest first
// by actual performance time (start, else end), then scheduled
// date, then server update time; a missing key sorts after any
// present one at the same level.
func (s *Service) ForExercise(ctx context.Context, exerciseID uuid.UUID) (Result, error) {
	exercise, err := models.Find[models.Exercise](ctx, exerciseID)
	if err != nil {
		if db.IsNotFound(err) {
			return Result{}, ErrNotFound
		}

		return Result{}, err
	}

	slots, err := models.Query[models.WorkoutExercise]().
		WhereEq("exercise_id", exerciseID).
		OrderBy("updated_at").
		With("workout", "workout_sets").
		Get(ctx)
	if err != nil {
		return Result{}, err
	}

	equipment := ""
	if exercise.Equipment != nil {
		equipment = *exercise.Equipment
	}

	prescription := Prescription{Equipment: equipment}
	history := []HistorySet(nil)
	groups := workoutGroups(slots)
	if group, sets, found := latestPerformedGroup(groups); found {
		history = sets
		prescription = groupPrescription(group, equipment)
	} else if len(groups) > 0 {
		prescription = groupPrescription(groups[0], equipment)
	}

	return Result{
		ExerciseID:   exercise.ID,
		ExerciseName: exercise.Name,
		Suggestion:   suggest(history, prescription, s.Increments),
	}, nil
}

// groupPrescription maps one workout group's slot targets
// onto the pure prescription input. Slots are considered in
// order; the first logged value wins per field, and nil
// targets stay unset so the pure defaults fill them.
func groupPrescription(group workoutGroup, equipment string) Prescription {
	prescription := Prescription{Equipment: equipment}
	for _, slot := range group.slots {
		if prescription.RepMin == 0 && slot.TargetRepMin != nil {
			prescription.RepMin = *slot.TargetRepMin
		}
		if prescription.RepMax == 0 && slot.TargetRepMax != nil {
			prescription.RepMax = *slot.TargetRepMax
		}
		if !prescription.HasTargetRIR && slot.TargetRIR != nil {
			prescription.TargetRIR = *slot.TargetRIR
			prescription.HasTargetRIR = true
		}
	}

	return prescription
}

// workoutGroup is every slot for this exercise inside one
// workout, in slot order. A workout can hold the same exercise
// in several slots (for example a top set slot and a back-off
// slot); progression history is the whole session, so slots
// are never judged one at a time.
type workoutGroup struct {
	workout *models.Workout
	slots   []models.WorkoutExercise
}

// workoutGroups groups slots by workout, newest workout first:
// actual performance time, then scheduled date, then the
// workout's server update time, with the workout id as the
// final tiebreak. Slots inside a group are ordered by
// order_index, then id. Slots whose workout is missing or
// soft-deleted are dropped: their sets are not trustworthy
// history.
func workoutGroups(slots []models.WorkoutExercise) []workoutGroup {
	byID := map[uuid.UUID]*workoutGroup{}
	for _, slot := range slots {
		if slot.Workout == nil {
			continue
		}
		group, ok := byID[slot.Workout.ID]
		if !ok {
			group = &workoutGroup{workout: slot.Workout}
			byID[slot.Workout.ID] = group
		}
		group.slots = append(group.slots, slot)
	}

	groups := make([]workoutGroup, 0, len(byID))
	for _, group := range byID {
		slices.SortFunc(group.slots, func(a, b models.WorkoutExercise) int {
			if a.OrderIndex != b.OrderIndex {
				if a.OrderIndex < b.OrderIndex {
					return -1
				}

				return 1
			}

			return strings.Compare(a.ID.String(), b.ID.String())
		})
		groups = append(groups, *group)
	}
	slices.SortFunc(groups, func(a, b workoutGroup) int {
		if result := compareWorkouts(a.workout, b.workout); result != 0 {
			return result
		}

		return strings.Compare(a.workout.ID.String(), b.workout.ID.String())
	})

	return groups
}

func compareWorkouts(a, b *models.Workout) int {
	if result := compareTimesDesc(sessionInstant(a), sessionInstant(b)); result != 0 {
		return result
	}
	if result := compareScheduled(a, b); result != 0 {
		return result
	}

	return compareTimesDesc(ptrTime(a.UpdatedAt), ptrTime(b.UpdatedAt))
}

// latestPerformedGroup returns the newest workout group with
// at least one usable working set, plus every slot's sets in
// slot order (each slot's sets are already in set_index order).
func latestPerformedGroup(groups []workoutGroup) (workoutGroup, []HistorySet, bool) {
	for _, group := range groups {
		var sets []HistorySet
		usable := false
		for _, slot := range group.slots {
			slotSets := performedSets(slot)
			if len(usableSets(slotSets)) > 0 {
				usable = true
			}
			sets = append(sets, slotSets...)
		}
		if usable {
			return group, sets, true
		}
	}

	return workoutGroup{}, nil, false
}

// sessionInstant is when the session was actually performed:
// its start time, else its end time, else nil.
func sessionInstant(workout *models.Workout) *time.Time {
	if workout.StartedAt != nil {
		return workout.StartedAt
	}

	return workout.EndedAt
}

func compareScheduled(a, b *models.Workout) int {
	if a.ScheduledDate == nil && b.ScheduledDate == nil {
		return 0
	}
	if a.ScheduledDate == nil {
		return 1
	}
	if b.ScheduledDate == nil {
		return -1
	}
	if a.ScheduledDate.After(*b.ScheduledDate) {
		return -1
	}
	if b.ScheduledDate.After(*a.ScheduledDate) {
		return 1
	}

	return 0
}

// compareTimesDesc orders newest first; a missing time sorts
// after any present time.
func compareTimesDesc(a, b *time.Time) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return 1
	}
	if b == nil {
		return -1
	}
	if a.After(*b) {
		return -1
	}
	if b.After(*a) {
		return 1
	}

	return 0
}

func ptrTime(t time.Time) *time.Time {
	return &t
}

// performedSets converts one slot's live sets (already loaded
// in set_index order) to history rows. The pure layer filters
// to working sets with reps.
func performedSets(slot models.WorkoutExercise) []HistorySet {
	sets := make([]HistorySet, 0, len(slot.WorkoutSets))
	for _, set := range slot.WorkoutSets {
		sets = append(sets, HistorySet{
			SetType:  set.SetType,
			WeightKg: set.WeightKg,
			Reps:     set.Reps,
			RIR:      set.RIR,
		})
	}

	return sets
}
