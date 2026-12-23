package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createAppSettingsTable: the synced singleton settings row
// (issue #80), addressed by the well-known
// models.AppSettingsSingletonID. UUID primary key,
// client_updated_at, and soft deletes per ADR-0001; updated_at
// is indexed as the delta-pull cursor. Toro is single-user, so
// there is exactly one row.
func createAppSettingsTable(ctx context.Context) error {
	return schema.Create(ctx, "app_settings", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Integer("daily_step_goal").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("updated_at")
		table.Check("app_settings_daily_step_goal_check", "daily_step_goal is null or daily_step_goal > 0")
	})
}
