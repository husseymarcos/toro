package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// feedback_items: in-app bug, UX, idea, and coach reports. UUID
// primary key, client_updated_at, and soft deletes per ADR-0001;
// updated_at is indexed as the delta-pull cursor. Capture context is
// stored as JSON in context_json.
func createFeedbackItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "feedback_items", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Enum("category", "bug", "ux", "idea", "coach")
		table.Text("message")
		table.Text("screen_name").Nullable()
		table.JSON("context_json").Nullable()
		table.Text("screenshot_path").Nullable()
		table.Enum("status", "open", "in_progress", "done").Default("open")
		table.Text("github_issue_url").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("status")
		table.Index("updated_at")
	})
}
