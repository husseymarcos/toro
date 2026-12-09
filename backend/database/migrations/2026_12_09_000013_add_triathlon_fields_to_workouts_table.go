package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addTriathlonFieldsToWorkoutsTable adds the Ironman triathlon fields
// (issue #61) to workouts: fueling notes for long sessions, swim
// pool length/environment/pace per 100 m, and bike power/cadence/
// environment/TSS. Every column is nullable, so lift and run rows
// are unaffected. Brick legs live in their own table (the next
// migration) because they sync as ordered child rows under
// ADR-0001, exactly like endurance_steps.
func addTriathlonFieldsToWorkoutsTable(ctx context.Context) error {
	return schema.Alter(ctx, "workouts", func(table *schema.Blueprint) {
		table.Text("fueling_notes").Nullable()
		table.Float("swim_pool_length_m").Nullable()
		table.Enum("swim_environment", "pool", "open_water").Nullable()
		table.Float("swim_pace_sec_per_100m").Nullable()
		table.Float("bike_avg_power_w").Nullable()
		table.Float("bike_normalized_power_w").Nullable()
		table.Float("bike_avg_cadence_rpm").Nullable()
		table.Enum("bike_environment", "indoor", "outdoor").Nullable()
		table.Float("bike_tss").Nullable()
		table.Check("workouts_swim_pool_length_m_check", "swim_pool_length_m is null or swim_pool_length_m > 0")
		table.Check("workouts_swim_pace_sec_per_100m_check", "swim_pace_sec_per_100m is null or swim_pace_sec_per_100m > 0")
		table.Check("workouts_bike_avg_power_w_check", "bike_avg_power_w is null or bike_avg_power_w >= 0")
		table.Check("workouts_bike_normalized_power_w_check", "bike_normalized_power_w is null or bike_normalized_power_w >= 0")
		table.Check("workouts_bike_avg_cadence_rpm_check", "bike_avg_cadence_rpm is null or bike_avg_cadence_rpm >= 0")
		table.Check("workouts_bike_tss_check", "bike_tss is null or bike_tss >= 0")
	})
}
