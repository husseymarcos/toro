package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPersonalAccessTokensTable(ctx context.Context) error {
	return schema.Create(ctx, "personal_access_tokens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("name").Unique()
		table.String("token").Unique()
		table.Timestamp("last_used_at").Nullable()
		table.Timestamps()
	})
}
