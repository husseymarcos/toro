package migrations

import (
	"context"

	"go.laravel.com/db"
)

// addLiveDateUniqueIndexToReadinessCheckinsTable enforces one live
// check-in per date at the database level: a partial unique index on
// date where deleted_at is null. Soft-deleted rows (tombstones) do
// not occupy the date, so a new UUID may replace a deleted check-in
// while two live check-ins for one date always conflict. It runs as
// raw SQL because the schema blueprint has no partial-index option;
// the statement is valid on both SQLite and PostgreSQL, the app's
// two drivers.
func addLiveDateUniqueIndexToReadinessCheckinsTable(ctx context.Context) error {
	if _, err := db.Exec(ctx, "drop index if exists readiness_checkins_date_index"); err != nil {
		return err
	}

	_, err := db.Exec(ctx, "create unique index if not exists readiness_checkins_date_live_unique on readiness_checkins (date) where deleted_at is null")
	return err
}
