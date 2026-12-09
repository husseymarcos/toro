package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// workout_exercises: one exercise slot inside a lift workout, with
// planned targets (rep range, target RIR, rest). UUID primary key,
// client_updated_at, and soft deletes per ADR-0001; updated_at is
// indexed as the delta-pull cursor. A workout_exercise is owned by
// its workout, so removing the workout removes the slot; removing a
// library exercise that performed sets restores nothing and would
// erase history, so that reference restricts instead of cascading.
func createWorkoutExercisesTable(ctx context.Context) error {
	return schema.Create(ctx, "workout_exercises", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.UUID("workout_id").References("workouts").CascadeOnDelete()
		table.UUID("exercise_id").References("exercises").RestrictOnDelete()
		table.Integer("order_index")
		table.Text("superset_group").Nullable()
		table.Integer("target_sets").Nullable()
		table.Integer("target_rep_min").Nullable()
		table.Integer("target_rep_max").Nullable()
		table.Float("target_rir").Nullable()
		table.Integer("rest_sec").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("workout_id")
		table.Index("exercise_id")
		table.Index("updated_at")
		table.Check("workout_exercises_order_index_check", "order_index >= 0")
		table.Check("workout_exercises_target_sets_check", "target_sets is null or target_sets >= 0")
		table.Check("workout_exercises_target_rep_min_check", "target_rep_min is null or target_rep_min >= 0")
		table.Check("workout_exercises_target_rep_max_check", "target_rep_max is null or target_rep_max >= 0")
		table.Check("workout_exercises_target_rir_check", "target_rir is null or target_rir >= 0")
		table.Check("workout_exercises_rest_sec_check", "rest_sec is null or rest_sec >= 0")
		table.Check("workout_exercises_rep_range_check", "target_rep_min is null or target_rep_max is null or target_rep_max >= target_rep_min")
	})
}
