package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// workout_sets: a single logged set inside a workout exercise.
// UUID primary key, client_updated_at, and soft deletes per
// ADR-0001; updated_at is indexed as the delta-pull cursor. A set
// is owned by its workout exercise, so removing the exercise
// removes its sets.
func createWorkoutSetsTable(ctx context.Context) error {
	return schema.Create(ctx, "workout_sets", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.UUID("workout_exercise_id").References("workout_exercises").CascadeOnDelete()
		table.Integer("set_index")
		table.Enum("set_type", "warmup", "working", "drop", "partial")
		table.Float("weight_kg").Nullable()
		table.Integer("reps").Nullable()
		table.Float("rir").Nullable()
		table.Timestamp("completed_at").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("workout_exercise_id")
		table.Index("updated_at")
		table.Check("workout_sets_set_index_check", "set_index >= 0")
		table.Check("workout_sets_weight_kg_check", "weight_kg is null or weight_kg >= 0")
		table.Check("workout_sets_reps_check", "reps is null or reps >= 0")
		table.Check("workout_sets_rir_check", "rir is null or rir >= 0")
	})
}
