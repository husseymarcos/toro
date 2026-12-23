// Package steps is the step-bucket domain service behind the
// REST endpoints (issue #80). It owns the ADR-0001 offline-sync
// rules (client-generated UUIDs, last-write-wins on
// client_updated_at, soft-delete tombstones, updated_since
// delta pulls) in one place, plus the derived reads the
// dashboards and MCP consume: daily totals, one day's hourly
// buckets, and ISO-week totals, all summed from the stored
// hourly buckets. Buckets are context only — nothing here
// feeds the training load model (#62).
package steps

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

// ErrNotFound means no step bucket exists with the given id.
var ErrNotFound = errors.New("steps: no step bucket with that id")

// Service persists step buckets. It is stateless.
type Service struct{}

// New builds the step-bucket service.
func New() *Service {
	return &Service{}
}

// Input is a full step bucket as written by one sync upsert:
// every writable field plus the client write time that
// competes last-write-wins. Server-managed timestamps never
// appear here.
type Input struct {
	ID              uuid.UUID
	Date            date.Date
	Hour            int64
	Steps           int64
	DistanceM       *float64
	ClientUpdatedAt time.Time
}

// List returns step buckets ordered by updated_at, then id.
// With UpdatedSince set it is a delta pull: every row changed
// at or after that instant, soft-deleted rows included.
// Without it, it is a full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.StepBucket, error) {
	q := models.QueryWithTrashed[models.StepBucket]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.StepBucket{}
	}

	return rows, nil
}

// Get returns the step bucket with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.StepBucket, error) {
	row, err := models.FindWithTrashed[models.StepBucket](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.StepBucket{}, ErrNotFound
		}

		return models.StepBucket{}, err
	}

	return row, nil
}

// Upsert creates the step bucket or replaces it in full. A
// write whose ClientUpdatedAt is not strictly newer than the
// stored row's is accepted but superseded, so the stored row
// comes back unchanged (replaying a request is a no-op).
// Against a tombstone, a strictly newer write restores the
// row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.StepBucket, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	var (
		row     models.StepBucket
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			existing, err := lockBucket(ctx, in.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				row = models.StepBucket{
					ID:              in.ID,
					Date:            in.Date,
					Hour:            in.Hour,
					Steps:           in.Steps,
					DistanceM:       in.DistanceM,
					ClientUpdatedAt: in.ClientUpdatedAt,
				}
				if err := model.Create(ctx, &row); err != nil {
					if db.IsUniqueViolation(err) && attempt == 0 {
						return errConcurrentInsert
					}

					return err
				}

				created = true

				return nil
			}

			if !in.ClientUpdatedAt.After(existing.ClientUpdatedAt) {
				row = existing

				return nil
			}

			existing.Date = in.Date
			existing.Hour = in.Hour
			existing.Steps = in.Steps
			existing.DistanceM = in.DistanceM
			existing.ClientUpdatedAt = in.ClientUpdatedAt
			existing.DeletedAt = nil
			if err := model.Save(ctx, &existing); err != nil {
				return err
			}

			row = existing

			return nil
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if err != nil {
			return models.StepBucket{}, false, err
		}

		return row, created, nil
	}
}

// SoftDelete tombstones the step bucket with the given id. The
// delete competes last-write-wins on the supplied client time
// (the server receipt time when nil): a stale delete leaves
// the row untouched, and a winning repeat delete against an
// existing tombstone keeps the original deleted_at while
// advancing client_updated_at, so an intervening write cannot
// restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.StepBucket, error) {
	var row models.StepBucket

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockBucket(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}

		effective := normalizeTime(ctx, date.Now(ctx))
		if clientUpdatedAt != nil {
			effective = normalizeTime(ctx, *clientUpdatedAt)
		}
		if !effective.After(existing.ClientUpdatedAt) {
			row = existing

			return nil
		}

		existing.ClientUpdatedAt = effective
		if existing.DeletedAt == nil {
			now := normalizeTime(ctx, date.Now(ctx))
			existing.DeletedAt = &now
		}
		if err := model.Save(ctx, &existing); err != nil {
			return err
		}

		row = existing

		return nil
	})
	if err != nil {
		return models.StepBucket{}, err
	}

	return row, nil
}

// errConcurrentInsert marks a lost insert race in Upsert:
// another transaction created the row first, so the attempt
// rolls back and retries once against the winner.
var errConcurrentInsert = errors.New("steps: concurrent insert won the row")

// lockBucket reads a step bucket for mutation inside a
// transaction, holding a row lock until that transaction ends,
// so the last-write-wins check and the write that follows it
// are serialized. Soft-deleted rows are included.
func lockBucket(ctx context.Context, id uuid.UUID) (models.StepBucket, error) {
	return model.Query[models.StepBucket]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// normalizeTime truncates t to the connection's timestamp
// precision. Bound timestamps are truncated on the way to the
// database, so an untruncated incoming client_updated_at
// would otherwise compare newer than its own stored form on
// every replay.
func normalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}
