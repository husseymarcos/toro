package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// endurance_steps: ordered structured steps of an endurance workout
// (warmup, intervals, recoveries, steady, cooldown). UUID primary key,
// client_updated_at, and soft deletes per ADR-0001; updated_at is
// indexed as the delta-pull cursor. Steps belong to a workout, so they
// are removed with it.
func createEnduranceStepsTable(ctx context.Context) error {
	return schema.Create(ctx, "endurance_steps", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.UUID("workout_id").References("workouts").CascadeOnDelete()
		table.Integer("step_index")
		table.Enum("step_type", "warmup", "interval", "recovery", "steady", "cooldown")
		table.Enum("target_type", "time", "distance")
		table.Float("target_value")
		table.Integer("pace_min_sec_km").Nullable()
		table.Integer("pace_max_sec_km").Nullable()
		table.Text("hr_zone").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("workout_id", "step_index")
		table.Index("updated_at")
		table.Check("endurance_steps_step_index_check", "step_index >= 0")
		table.Check("endurance_steps_target_value_check", "target_value >= 0")
		table.Check("endurance_steps_pace_min_sec_km_check", "pace_min_sec_km is null or pace_min_sec_km >= 0")
		table.Check("endurance_steps_pace_max_sec_km_check", "pace_max_sec_km is null or pace_max_sec_km >= 0")
		table.Check("endurance_steps_pace_range_check", "pace_min_sec_km is null or pace_max_sec_km is null or pace_min_sec_km <= pace_max_sec_km")
	})
}
