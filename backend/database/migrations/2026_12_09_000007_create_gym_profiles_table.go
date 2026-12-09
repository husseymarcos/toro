package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// gym_profiles: equipment presets (commercial gym, home setup,
// travel) that filter exercise swaps. UUID primary key,
// client_updated_at, and soft deletes per ADR-0001; updated_at is
// indexed as the delta-pull cursor. Available equipment is stored
// as a JSON array in equipment_json (nullable when unknown).
func createGymProfilesTable(ctx context.Context) error {
	return schema.Create(ctx, "gym_profiles", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Text("name")
		table.JSON("equipment_json").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("updated_at")
	})
}
