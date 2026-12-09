# Migrations

- Upstream: https://laravel.com/go/docs/0.x/migrations (retrieved 2026-12-09)

A migration is a Go function in `database/migrations` that changes the schema
with the schema builder (`go.laravel.com/schema`) or SQL. Laravel records run
migrations in a `migrations` table and runs only unseen ones. Migrations
compile into the binary, so a deployed server needs no source files to
migrate. One function, no down-migration counterpart: rollback is by
rebuilding (`migrate:fresh`) rather than reversing each step.

## Generating and structure

```shell
laravel make:migration create_posts_table
laravel make:migration add_featured_flag --table=posts
```

The generated file is timestamp-prefixed (UTC, so creation order is run
order) and is added to the `All` list in `database/migrations/migrations.go`,
which the app passes via `bootstrap/app.go` (`Migrations: migrations.All`).
Names like `create_posts_table` start with an `id` + timestamps skeleton;
`add_slug_to_posts_table` starts with an empty `schema.Alter`.

```go
// database/migrations/2026_11_10_120000_create_posts_table.go
func createPostsTable(ctx context.Context) error {
	return schema.Create(ctx, "posts", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("title")
		table.Timestamp("published_at").Nullable()
		table.Timestamps()
		table.Index("user_id", "published_at")
	})
}
```

The schema builder emits dialect-correct SQL for PostgreSQL, MySQL,
MariaDB, and SQLite. Migrations can also run queries (`db.Exec`, models,
query builder), skip transactions per-migration, and branch per database.

## Running

- `laravel migrate` — run pending migrations (creates a missing database
  when offered).
- `laravel migrate:status` (check which have run), `laravel migrate:fresh`
  (rebuild from scratch), `laravel migrate:fresh --seed`,
  `laravel migrate --database reporting` (choose a connection).
- Production: `migrate` asks for confirmation; deploy scripts pass
  `./app migrate --force`. Laravel holds a DB lock, so concurrent deploys
  still run each migration once.
- Framework tables (sessions, queues, cache, jobs) have their own migrations;
  package migrations can ship with installed packages.
- Squashing: `schema:dump` writes a schema dump under `database/schema/` so
  fresh installs skip the whole migration history.
