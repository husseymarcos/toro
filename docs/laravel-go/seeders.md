# Seeders

- Upstream: https://laravel.com/go/docs/0.x/seeding (retrieved 2026-12-09)

A seeder is a named function that populates the database with initial or
test data right after migrating: a test account, sample records, baseline
reference data. New apps list seeders in `database/seeders/seeders.go` and
pass the list in `bootstrap/app.go` (`Seeders: seeders.All`); `db:seed` runs
them in list order inside one transaction (the seeder `ctx` carries the run,
so everything commits or rolls back together).

## Writing seeders

```go
// database/seeders/seeders.go
var All = []laravel.Seeder{
	{Name: "users", Run: users},
	{Name: "roles", Run: roles},
}

func users(ctx context.Context) error {
	_, err := factories.User.Create(ctx, func(user *models.User) {
		user.Name = "Test User"
		user.Email = "test@example.com"
	})
	return err
}
```

- One file per seeder in `database/seeders/`; register each in `All` in the
  order its rows are needed. `Name` is what you pass to `db:seed` to run it
  alone.
- Inside a seeder, write with models, the query builder, raw SQL, or model
  factories (`database/factories/`). For rows that must be re-runnable, use
  idempotent writes such as `InsertOrIgnore` with a unique index, or
  first-or-create/upsert patterns.
- The seeder context reaches the rest of the app (`config.From(ctx)`,
  `storage.From(ctx)`, models). Model events can be muted for a seeding run.
- Installed packages may contribute seeders; they run before the app's own.

## Running seeders

```shell
laravel db:seed                 # every seeder, in order
laravel db:seed users           # one named seeder
laravel migrate:fresh --seed    # rebuild schema, then seed
```

Choose a non-default connection with `--database` (e.g.
`laravel db:seed --database reporting`). In production `db:seed` asks for
confirmation because seeding can change data; pass `--force` in a deploy
script (on a server, `./app db:seed roles --force`). Tests can seed via
`RefreshDatabase` plus seeders/factories — see testing.md.
