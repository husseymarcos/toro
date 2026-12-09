package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// exercises: the exercise library — seeded open-database entries plus
// custom exercises. UUID primary key, client_updated_at, and soft
// deletes per ADR-0001; updated_at is indexed as the delta-pull
// cursor. Secondary muscle tags are stored as a JSON array in
// secondary_muscles_json (nullable when unknown).
func createExercisesTable(ctx context.Context) error {
	return schema.Create(ctx, "exercises", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Text("name")
		table.Text("primary_muscle")
		table.JSON("secondary_muscles_json").Nullable()
		table.Text("equipment").Nullable()
		table.Text("cue_notes").Nullable()
		table.Text("video_url").Nullable()
		table.Boolean("is_custom").Default(false)
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("primary_muscle")
		table.Index("updated_at")
	})
}
