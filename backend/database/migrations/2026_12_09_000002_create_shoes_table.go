package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// shoes: running shoes workouts can reference. UUID primary key,
// client_updated_at, and soft deletes per ADR-0001; updated_at is
// indexed as the delta-pull cursor.
func createShoesTable(ctx context.Context) error {
	return schema.Create(ctx, "shoes", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Text("name")
		table.Timestamp("retired_at").Nullable()
		table.Float("start_km").Default(0)
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("updated_at")
		table.Check("shoes_start_km_check", "start_km >= 0")
	})
}
