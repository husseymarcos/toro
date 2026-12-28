package models

import (
	"context"

	"go.laravel.com/model"
)

// Soft-delete scopes for ADR-0001 synced tables.
//
// Laravel Go's model package has no built-in soft-delete behavior: Delete
// removes the row, and queries return soft-deleted rows like any other.
// Toro's offline-sync contract instead soft-deletes by setting deleted_at,
// excludes those rows from ordinary reads, and includes them in
// updated_since delta pulls so clients learn about deletions. These
// scopes are that contract at the model layer:
//
//   - Query (or .Scope(Alive)) is the default read path, and Find is
//     its single-row lookup; QueryAlive/FindAlive are descriptive
//     aliases for the same builders.
//   - QueryWithTrashed and FindWithTrashed include soft-deleted rows
//     on demand; delta pulls filter the query by updated_at,
//     tombstones included.
//   - OnlyTrashed returns just the tombstones.
//
// Each model also exposes an Alive method with this same behavior so
// relationships can name it as their scope (for example
// TrainingBlock.Workouts with scope=Alive).
//
// The write side of the same contract — row locking,
// last-write-wins upserts and soft deletes, and timestamp
// normalization — lives in app/services/syncstore. Each synced
// model implements that package's Record interface beside its
// Alive method.
func Alive[T any](q *model.Builder[T]) *model.Builder[T] {
	return q.WhereNull("deleted_at")
}

func OnlyTrashed[T any](q *model.Builder[T]) *model.Builder[T] {
	return q.WhereNotNull("deleted_at")
}

// Query starts a query over the rows that have not been soft-deleted.
// It is Toro's default read path for synced tables: callers opt out
// with QueryWithTrashed (delta pulls, sync lookups), never opt in to
// filtering. QueryAlive is kept as its descriptive alias.
func Query[T any]() *model.Builder[T] {
	return model.Query[T]().Scope(Alive[T])
}

func QueryAlive[T any]() *model.Builder[T] {
	return Query[T]()
}

// QueryWithTrashed starts a query over every row, soft-deleted included.
// Delta pulls (updated_since) use it so tombstones reach clients.
func QueryWithTrashed[T any]() *model.Builder[T] {
	return model.Query[T]()
}

// Find finds the row with the given key among rows that have not been
// soft-deleted, returning a not-found error when the row does not exist
// or is soft-deleted. FindAlive is kept as its descriptive alias.
func Find[T any](ctx context.Context, key any) (T, error) {
	return Query[T]().WhereEq("id", key).First(ctx)
}

func FindAlive[T any](ctx context.Context, key any) (T, error) {
	return Find[T](ctx, key)
}

// FindWithTrashed finds the row with the given key whether or not it has
// been soft-deleted. Sync code uses it to resolve client-supplied UUIDs
// whose rows may already carry a tombstone.
func FindWithTrashed[T any](ctx context.Context, key any) (T, error) {
	return model.Find[T](ctx, key)
}
