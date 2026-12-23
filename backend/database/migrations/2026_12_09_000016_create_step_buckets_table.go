package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createStepBucketsTable: hourly step buckets imported from
// Apple Health (issue #80). UUID primary key (derived
// deterministically from date+hour by the iOS importer),
// client_updated_at, and soft deletes per ADR-0001; date is
// indexed for the daily/weekly sums, updated_at as the
// delta-pull cursor. Daily totals are derived by summing the
// day's buckets, so they are not stored.
func createStepBucketsTable(ctx context.Context) error {
	return schema.Create(ctx, "step_buckets", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Date("date")
		table.Integer("hour")
		table.Integer("steps")
		table.Float("distance_m").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("date")
		table.Index("updated_at")
		table.Check("step_buckets_hour_check", "hour >= 0 and hour <= 23")
		table.Check("step_buckets_steps_check", "steps >= 0")
		table.Check("step_buckets_distance_m_check", "distance_m is null or distance_m >= 0")
	})
}
