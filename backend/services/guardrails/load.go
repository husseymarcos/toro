// Database-facing helpers that turn stored rows into guardrail
// DTOs. Check itself stays pure; services call these to load the
// history and block a proposed write is checked against.
package guardrails

import (
	"context"

	"go.laravel.com/db"
	"uuid"

	"app/models"
)

// LoadWorkouts returns every live (not soft-deleted) workout as a
// guardrail DTO, each with its live exercise slots, their library
// muscle tags, and its live endurance steps resolved. The workout
// with excludeID is omitted (the candidate being written, whose
// plan-side DTO replaces it); the zero UUID excludes nothing.
func LoadWorkouts(ctx context.Context, excludeID uuid.UUID) ([]Workout, error) {
	rows, err := models.Query[models.Workout]().
		With("workout_exercises.workout_sets", "steps").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	ids := make([]uuid.UUID, 0)
	for _, row := range rows {
		for _, slot := range row.WorkoutExercises {
			ids = append(ids, slot.ExerciseID)
		}
	}
	muscles, err := ExerciseMuscles(ctx, ids)
	if err != nil {
		return nil, err
	}

	out := make([]Workout, 0, len(rows))
	for _, row := range rows {
		if excludeID != (uuid.UUID{}) && row.ID == excludeID {
			continue
		}
		out = append(out, FromModelWorkout(row, muscles))
	}

	return out, nil
}

// ExerciseMuscles loads library exercises by ID (tombstones
// included, so a slot pointing at a deleted library row still
// resolves its muscle tags) keyed by ID.
func ExerciseMuscles(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]models.Exercise, error) {
	byID := map[uuid.UUID]models.Exercise{}
	if len(ids) == 0 {
		return byID, nil
	}

	rows, err := models.QueryWithTrashed[models.Exercise]().
		WhereIn("id", ids).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		byID[row.ID] = row
	}

	return byID, nil
}

// FromModelWorkout converts a stored workout (with children loaded)
// to its guardrail DTO. Slots whose library exercise is missing
// from muscles keep an empty primary muscle and never classify as
// lower-body work.
func FromModelWorkout(row models.Workout, muscles map[uuid.UUID]models.Exercise) Workout {
	steps := make([]Step, 0, len(row.Steps))
	for _, step := range row.Steps {
		steps = append(steps, Step{
			ID:           step.ID,
			StepType:     step.StepType,
			TargetType:   step.TargetType,
			TargetValue:  step.TargetValue,
			PaceMinSecKm: step.PaceMinSecKm,
			PaceMaxSecKm: step.PaceMaxSecKm,
		})
	}

	exercises := make([]Exercise, 0, len(row.WorkoutExercises))
	for _, slot := range row.WorkoutExercises {
		exercise := Exercise{
			SlotID:     slot.ID,
			TargetSets: slot.TargetSets,
			SetCount:   len(slot.WorkoutSets),
		}
		if library, ok := muscles[slot.ExerciseID]; ok {
			exercise.PrimaryMuscle = library.PrimaryMuscle
			if library.SecondaryMuscles != nil {
				exercise.SecondaryMuscles = library.SecondaryMuscles.V
			}
		}
		exercises = append(exercises, exercise)
	}

	return Workout{
		ID:            row.ID,
		BlockID:       row.BlockID,
		Discipline:    row.Discipline,
		ScheduledDate: row.ScheduledDate,
		Steps:         steps,
		Exercises:     exercises,
	}
}

// planLockKey serializes plan writes across processes on
// PostgreSQL ("guard" in ASCII, distinct from the migration lock).
const planLockKey = 0x6775617264

// AcquirePlanLock takes the shared plan-write lock for the caller's
// transaction. On PostgreSQL this is a transaction-scoped advisory
// lock: it exists even when no workout rows do, so concurrent
// first-writes serialize instead of racing past each other's
// guardrail checks (the empty-database phantom). SQLite has no
// advisory locks; its single-writer transaction locking serializes
// writers instead, so this is a no-op there. Row locks taken by
// callers remain in force on both drivers.
func AcquirePlanLock(ctx context.Context) error {
	d := db.From(ctx)
	if d.Dialect() != db.Postgres {
		return nil
	}
	_, err := d.Exec(ctx, "select pg_advisory_xact_lock(?)", planLockKey)

	return err
}

// LoadBlock returns the guardrail Block for a live training block.
// A missing or soft-deleted block returns (nil, nil) so callers
// simply skip the deload rule.
func LoadBlock(ctx context.Context, id uuid.UUID) (*Block, error) {
	row, err := models.FindWithTrashed[models.TrainingBlock](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}

		return nil, err
	}
	if row.DeletedAt != nil {
		return nil, nil
	}

	return &Block{ID: row.ID, StartDate: row.StartDate, EndDate: row.EndDate}, nil
}
