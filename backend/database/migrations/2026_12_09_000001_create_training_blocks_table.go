package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// training_blocks: multi-week training blocks workouts optionally
// belong to. UUID primary key, client_updated_at, and soft deletes per
// ADR-0001; updated_at is indexed as the delta-pull cursor.
func createTrainingBlocksTable(ctx context.Context) error {
	return schema.Create(ctx, "training_blocks", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Text("name")
		table.Text("goal").Nullable()
		table.Enum("discipline_focus", "lift", "run", "bike", "swim", "brick").Nullable()
		table.Date("start_date").Nullable()
		table.Date("end_date").Nullable()
		table.Enum("status", "planned", "active", "completed", "archived").Default("planned")
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("updated_at")
	})
}
