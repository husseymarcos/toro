package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// workouts: the shared parent row for lift and endurance sessions.
// UUID primary key, client_updated_at, and soft deletes per ADR-0001;
// updated_at is indexed as the delta-pull cursor. block_id and shoe_id
// are optional parents and clear (never cascade-delete the workout)
// when the parent row is removed.
func createWorkoutsTable(ctx context.Context) error {
	return schema.Create(ctx, "workouts", func(table *schema.Blueprint) {
		table.UUID("id").Primary()
		table.UUID("block_id").Nullable().References("training_blocks").NullOnDelete()
		table.Enum("discipline", "lift", "run", "bike", "swim", "brick")
		table.Text("title")
		table.Date("scheduled_date").Nullable()
		table.Enum("status", "planned", "completed", "skipped").Default("planned")
		table.Timestamp("started_at").Nullable()
		table.Timestamp("ended_at").Nullable()
		table.Integer("duration_sec").Nullable()
		table.Float("rpe").Nullable()
		table.Text("notes").Nullable()
		table.Text("external_source").Nullable()
		table.Text("external_id").Nullable()
		table.UUID("shoe_id").Nullable().References("shoes").NullOnDelete()
		table.Timestamp("client_updated_at")
		table.Timestamps()
		table.SoftDeletes()
		table.Index("block_id")
		table.Index("shoe_id")
		table.Index("scheduled_date")
		table.Index("updated_at")
		table.Check("workouts_duration_sec_check", "duration_sec is null or duration_sec >= 0")
		table.Check("workouts_rpe_check", "rpe is null or (rpe >= 1 and rpe <= 10)")
	})
}
