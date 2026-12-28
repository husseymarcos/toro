// Package syncstore is the one deep persistence module behind
// every ADR-0001 synced table. It owns the offline-sync rules
// the resource services used to duplicate row by row:
//
//   - DB-precision timestamp normalization, so a replayed
//     client_updated_at compares equal to its stored form;
//   - updated_since delta pulls (updated_at, then id,
//     tombstones included) and single-row reads with trashed
//     rows included;
//   - transactional last-write-wins upserts: the row is locked
//     with LockForUpdate, a write that is not strictly newer
//     than the stored row is accepted but superseded, a winning
//     write against a tombstone restores the row, and a lost
//     concurrent-insert race retries once against the winner;
//   - transactional last-write-wins soft deletes: a winning
//     repeat delete keeps the original deleted_at while
//     advancing client_updated_at, so an intervening write
//     cannot restore the row.
//
// A resource service keeps only its domain rules: it builds a
// candidate row and an apply function that copies the writable
// fields, and may pass hooks that run inside the upsert
// transaction (extra locks before the row lock, checks before
// an applied write lands, checks after it lands). Multi-table
// aggregates (workouts and their children) keep their own
// transaction orchestration and share only the helpers here
// (NormalizeTime, Lock, TombstoneState, List, Get).
package syncstore

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
)

// ErrNotFound is the default not-found error Get and SoftDelete
// return when the caller passes no error of its own. Resource
// services pass their package ErrNotFound so handlers keep
// matching on their own sentinel.
var ErrNotFound = errors.New("syncstore: no row with that id")

// errConcurrentInsert marks a lost insert race in Upsert:
// another transaction created the row first, so the attempt
// rolls back and retries once against the winner.
var errConcurrentInsert = errors.New("syncstore: concurrent insert won the row")

// Record is a synced-table row as the module needs it: its
// client-generated id, the client write time that competes
// last-write-wins, its soft-delete tombstone, and its
// server-managed updated_at. Models implement it with pointer
// receivers next to their Alive scope (see models/sync.go).
type Record interface {
	SyncID() uuid.UUID
	SyncClientUpdatedAt() time.Time
	SetSyncClientUpdatedAt(time.Time)
	SyncDeletedAt() *time.Time
	SetSyncDeletedAt(*time.Time)
	SyncUpdatedAt() time.Time
}

// synced constrains a generic row type T to its pointer form
// implementing Record, so Upsert and SoftDelete can read and
// stamp the sync fields of both the candidate and the stored
// row while the model builder keeps working with plain T
// values.
type synced[T any] interface {
	*T
	Record
}

// NormalizeTime truncates t to the connection's timestamp
// precision. Bound timestamps are truncated on the way to the
// database, so an untruncated incoming client_updated_at would
// otherwise compare newer than its own stored form on every
// replay.
func NormalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}

// TimePrecision is the connection's timestamp precision, the
// tick NormalizeTime truncates to.
func TimePrecision(ctx context.Context) time.Duration {
	return db.From(ctx).TimePrecision()
}

// EffectiveTime resolves a write's competing timestamp: the
// supplied client time when set, the server receipt time when
// nil, normalized either way.
func EffectiveTime(ctx context.Context, clientUpdatedAt *time.Time) time.Time {
	if clientUpdatedAt != nil {
		return NormalizeTime(ctx, *clientUpdatedAt)
	}

	return NormalizeTime(ctx, date.Now(ctx))
}

// TombstoneState computes the (client_updated_at, deleted_at)
// pair for a winning soft delete: the mutation time always
// advances the client write time, and deleted_at is set only
// on the first delete.
func TombstoneState(deletedAt *time.Time, mutation, now time.Time) (time.Time, *time.Time) {
	if deletedAt != nil {
		return mutation, deletedAt
	}

	return mutation, &now
}

// ApplyTombstone stamps a winning soft delete onto row using
// TombstoneState.
func ApplyTombstone[T any, PT synced[T]](row PT, mutation, now time.Time) {
	clientUpdatedAt, deletedAt := TombstoneState(row.SyncDeletedAt(), mutation, now)
	row.SetSyncClientUpdatedAt(clientUpdatedAt)
	row.SetSyncDeletedAt(deletedAt)
}

// Lock reads the row with the given id for mutation inside a
// transaction, holding a row lock until that transaction ends,
// so a last-write-wins check and the write that follows it are
// serialized. Soft-deleted rows are included.
func Lock[T any](ctx context.Context, id uuid.UUID) (T, error) {
	return model.Query[T]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// List returns rows ordered by updated_at, then id. With
// updatedSince set it is a delta pull: every row changed at or
// after that instant, soft-deleted rows included. Without it,
// it is a full pull, tombstones included.
func List[T any](ctx context.Context, updatedSince *time.Time) ([]T, error) {
	q := models.QueryWithTrashed[T]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []T{}
	}

	return rows, nil
}

// Get returns the row with the given id, including a
// soft-deleted row, so clients can reconcile local state. A
// missing row reports notFound (ErrNotFound when nil).
func Get[T any](ctx context.Context, id uuid.UUID, notFound error) (T, error) {
	row, err := models.FindWithTrashed[T](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			var zero T

			return zero, notFoundOr(notFound)
		}

		var zero T

		return zero, err
	}

	return row, nil
}

// UpsertOptions carries the optional hooks Upsert runs inside
// its transaction. A hook error rolls the write back.
type UpsertOptions[T any] struct {
	// BeforeLock runs first inside the transaction, before
	// the row lock: room for aggregate locks the write must
	// hold in a shared order (trainingblocks locks every
	// workout row for its guardrail check here).
	BeforeLock func(ctx context.Context) error

	// BeforeWrite runs once the write is known to apply
	// (a new row, or strictly newer than the stored row),
	// before the insert or save: room for domain conflicts
	// an applied write must not land (readinesscheckins
	// rejects a second live check-in for one date here).
	// A superseded write never reaches it.
	BeforeWrite func(ctx context.Context) error

	// AfterWrite runs after the insert or save, still inside
	// the transaction: room for checks over the applied
	// state (trainingblocks runs its guardrails here). A
	// superseded write never reaches it.
	AfterWrite func(ctx context.Context, row *T, created bool) error
}

// Upsert creates the candidate row or replaces the stored row
// in full, applying the candidate's writable fields through
// apply. A write whose ClientUpdatedAt is not strictly newer
// than the stored row's is accepted but superseded, so the
// stored row comes back unchanged (replaying a request is a
// no-op) and no hook runs. Against a tombstone, a strictly
// newer write restores the row. The candidate's write time is
// normalized to the connection's timestamp precision before
// it competes. The boolean reports creation.
func Upsert[T any, PT synced[T]](
	ctx context.Context,
	candidate PT,
	apply func(existing PT, candidate PT),
	opts UpsertOptions[T],
) (T, bool, error) {
	candidate.SetSyncClientUpdatedAt(NormalizeTime(ctx, candidate.SyncClientUpdatedAt()))
	id := candidate.SyncID()

	var (
		result  T
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if opts.BeforeLock != nil {
				if err := opts.BeforeLock(ctx); err != nil {
					return err
				}
			}

			existing, err := Lock[T](ctx, id)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				if opts.BeforeWrite != nil {
					if err := opts.BeforeWrite(ctx); err != nil {
						return err
					}
				}

				if err := model.Create(ctx, candidate); err != nil {
					if db.IsUniqueViolation(err) && attempt == 0 {
						return errConcurrentInsert
					}

					return err
				}

				created = true
				result = *candidate

				if opts.AfterWrite != nil {
					return opts.AfterWrite(ctx, candidate, true)
				}

				return nil
			}

			existingPtr := PT(&existing)
			if !candidate.SyncClientUpdatedAt().After(existingPtr.SyncClientUpdatedAt()) {
				result = existing

				return nil
			}

			if opts.BeforeWrite != nil {
				if err := opts.BeforeWrite(ctx); err != nil {
					return err
				}
			}

			apply(existingPtr, candidate)
			existingPtr.SetSyncClientUpdatedAt(candidate.SyncClientUpdatedAt())
			existingPtr.SetSyncDeletedAt(nil)
			if err := model.Save(ctx, existingPtr); err != nil {
				return err
			}

			result = existing

			if opts.AfterWrite != nil {
				return opts.AfterWrite(ctx, existingPtr, false)
			}

			return nil
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if err != nil {
			var zero T

			return zero, false, err
		}

		return result, created, nil
	}
}

// SoftDelete tombstones the row with the given id. The delete
// competes last-write-wins on the supplied client time (the
// server receipt time when nil): a stale delete leaves the row
// untouched, and a winning repeat delete against an existing
// tombstone keeps the original deleted_at while advancing
// client_updated_at, so an intervening write cannot restore
// the row. A missing row reports notFound (ErrNotFound when
// nil).
func SoftDelete[T any, PT synced[T]](
	ctx context.Context,
	id uuid.UUID,
	clientUpdatedAt *time.Time,
	notFound error,
) (T, error) {
	var result T

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := Lock[T](ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return notFoundOr(notFound)
			}

			return err
		}

		existingPtr := PT(&existing)
		effective := EffectiveTime(ctx, clientUpdatedAt)
		if !effective.After(existingPtr.SyncClientUpdatedAt()) {
			result = existing

			return nil
		}

		ApplyTombstone(existingPtr, effective, NormalizeTime(ctx, date.Now(ctx)))
		if err := model.Save(ctx, existingPtr); err != nil {
			return err
		}

		result = existing

		return nil
	})
	if err != nil {
		var zero T

		return zero, err
	}

	return result, nil
}

func notFoundOr(err error) error {
	if err != nil {
		return err
	}

	return ErrNotFound
}
