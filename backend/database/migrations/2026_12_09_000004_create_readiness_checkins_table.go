package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// readiness_checkins: daily check-ins (sleep, soreness, energy,
// bodyweight). UUID primary key, client_updated_at, and soft deletes
// per ADR-0001; updated_at is indexed as the delta-pull cursor.
func createReadinessCheckinsTable(ctx context.Context) error {
	return schema.Create(ctx, "readiness_checkins", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Date("date")
		table.Float("bodyweight_kg").Nullable()
		table.Float("sleep_hours").Nullable()
		table.Integer("soreness_1_5").Nullable()
		table.Integer("energy_1_5").Nullable()
		table.Text("notes").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("date")
		table.Index("updated_at")
		table.Check("readiness_checkins_sleep_hours_check", "sleep_hours is null or (sleep_hours >= 0 and sleep_hours <= 24)")
		table.Check("readiness_checkins_soreness_1_5_check", "soreness_1_5 is null or (soreness_1_5 >= 1 and soreness_1_5 <= 5)")
		table.Check("readiness_checkins_energy_1_5_check", "energy_1_5 is null or (energy_1_5 >= 1 and energy_1_5 <= 5)")
	})
}
