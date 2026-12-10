# ORM models

- Upstream: https://laravel.com/go/docs/0.x/models (retrieved 2026-12-09)
- Relationships upstream: https://laravel.com/go/docs/0.x/model-relationships (retrieved 2026-12-09)

Laravel's ORM maps database tables to plain Go structs — no base struct, no
code generation. Each field is a column; each instance is a row. Models sit
on the same query builder as raw tables. Configure the database and create
the table with a migration first. Models live in the `models` package, one
file per model, alongside the included `User` model:

```go
// models/post.go
package models

import "time"

type Post struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Title       string     `json:"title"`
	Body        *string    `json:"body"`
	Votes       int64      `json:"votes" db:",default"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}
```

## Conventions

- Nullable columns use pointer types (`*string`, `*time.Time`); `nil` is
  `NULL`.
- `db:",default"` marks a column with a database default, so it can be
  omitted on create and the DB-assigned value comes back. Keys may be
  integers, `uuid.UUID` (`db:",uuid"`), or ULID; caller-set keys are kept.
- Timestamps, enums, JSON columns, and multi-column values are supported;
  relationship fields are not columns — they are declared with the `model`
  struct tag (e.g. `belongs_to`) and eager-loaded explicitly (no lazy
  loading).
- Every model function takes a `context.Context` carrying the DB connection;
  `*web.Request` implements it, so handlers pass `r` directly.

## Querying and writing

```go
posts, err := model.Query[models.Post]().
	WhereGt("votes", 100).
	WhereNotNull("published_at").
	Latest("published_at").
	Get(r)
```

- Retrieve: `Get`, `First`, `Sole`, `FindMany`, `Pluck[T]`, `Value[T]`;
  filters (`WhereEq`, `WhereIn`, `WhereNull`/...), ordering, limits,
  pagination, aggregates (`Count`, `Exists`, `Sum`), subqueries, scopes,
  chunking/streaming. Missing rows: check `db.IsNotFound(err)`.
- From a route: `model.FromRoute[models.Post](r, "post")` resolves the
  route parameter to a model (404 when absent/unparseable); custom keys and
  nested models are supported.
- Create: `model.Create(r, &post)`; also create-many, first-or-create,
  upserts, replicate. Copy only allowed fields from a validated request
  struct into the model (see validation.md).
- Update: save all columns, update only fields the request sent,
  increment/decrement, bulk-update many rows, reload with `Refresh`.
- Delete, transactions, serialization (json tags + `omitzero`), model
  hooks, and model events (including muting events) round out the guide.

Toro note: models are the natural home for the `SPEC.md` data model
(`workouts`, `exercises`, `workout_sets`, ...), one struct per table.
