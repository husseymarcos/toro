package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// createPadelMatchesTable: logged padel matches (issue #79) as
// their own synced activity, separate from workouts. UUID primary
// key, client_updated_at, and soft deletes per ADR-0001; updated_at
// is indexed as the delta-pull cursor and played_date as the
// training-load anchor. Opponent names are a JSON string array in
// opponent_names_json (nullable when unknown).
func createPadelMatchesTable(ctx context.Context) error {
	return schema.Create(ctx, "padel_matches", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.Date("played_date")
		table.Enum("status", "planned", "completed", "skipped").Default("planned")
		table.Integer("duration_sec").Nullable()
		table.Float("rpe").Nullable()
		table.Text("partner_name").Nullable()
		table.JSON("opponent_names_json").Nullable()
		table.Enum("result", "won", "lost").Nullable()
		table.Text("score_text").Nullable()
		table.Text("notes").Nullable()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("played_date")
		table.Index("updated_at")
		table.Check("padel_matches_duration_sec_check", "duration_sec is null or duration_sec >= 0")
		table.Check("padel_matches_rpe_check", "rpe is null or (rpe >= 1 and rpe <= 10)")
	})
}
