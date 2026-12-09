package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// endurance_telemetry: recorded post-workout telemetry for an endurance
// workout (distance, pace, elevation, splits, route). One telemetry
// record per workout. UUID primary key, client_updated_at, and soft
// deletes per ADR-0001; updated_at is indexed as the delta-pull cursor.
// Telemetry belongs to a workout, so it is removed with it.
func createEnduranceTelemetryTable(ctx context.Context) error {
	return schema.Create(ctx, "endurance_telemetry", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.UUID("workout_id").References("workouts").CascadeOnDelete()
		table.Float("distance_m").Nullable()
		table.Float("avg_pace_sec_km").Nullable()
		table.Float("elevation_gain_m").Nullable()
		table.Float("avg_hr").Nullable()
		table.JSON("splits_json").Nullable()
		table.Text("route_polyline").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Unique("workout_id")
		table.Index("updated_at")
		table.Check("endurance_telemetry_distance_m_check", "distance_m is null or distance_m >= 0")
		table.Check("endurance_telemetry_avg_pace_sec_km_check", "avg_pace_sec_km is null or avg_pace_sec_km >= 0")
		table.Check("endurance_telemetry_avg_hr_check", "avg_hr is null or avg_hr >= 0")
	})
}
