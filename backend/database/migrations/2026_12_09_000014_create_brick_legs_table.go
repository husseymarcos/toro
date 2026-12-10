package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createBrickLegsTable: ordered legs of a brick workout (bike, then
// run), each with the transition time into it. UUID primary key,
// client_updated_at, and soft deletes per ADR-0001; updated_at is
// indexed as the delta-pull cursor. Legs belong to a workout, so
// they are removed with it.
func createBrickLegsTable(ctx context.Context) error {
	return schema.Create(ctx, "brick_legs", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.UUID("workout_id").References("workouts").CascadeOnDelete()
		table.Integer("leg_index")
		table.Enum("discipline", "bike", "run")
		table.Integer("transition_time_sec").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("workout_id", "leg_index")
		table.Index("updated_at")
		table.Check("brick_legs_leg_index_check", "leg_index >= 0")
		table.Check("brick_legs_transition_time_sec_check", "transition_time_sec is null or transition_time_sec >= 0")
	})
}
