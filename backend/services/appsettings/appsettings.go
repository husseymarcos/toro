// Package appsettings is the app-settings domain service
// behind the REST endpoints (issue #80). It owns the ADR-0001
// offline-sync rules (client-generated UUIDs, last-write-wins
// on client_updated_at, soft-delete tombstones, updated_since
// delta pulls) plus the singleton accessors the dashboards and
// MCP read the fixed daily step goal through. Toro is
// single-user, so every client addresses the one settings row
// by models.AppSettingsSingletonID.
package appsettings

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

// ErrNotFound means no app settings exist with the given id.
var ErrNotFound = errors.New("appsettings: no app settings with that id")

// SingletonID parses the well-known singleton settings id.
var SingletonID, _ = uuid.Parse(models.AppSettingsSingletonID)

// Service persists app settings. It is stateless.
type Service struct{}

// New builds the app-settings service.
func New() *Service {
	return &Service{}
}

// Input is the full settings row as written by one sync
// upsert: every writable field plus the client write time
// that competes last-write-wins. Server-managed timestamps
// never appear here.
type Input struct {
	ID              uuid.UUID
	DailyStepGoal   *int64
	ClientUpdatedAt time.Time
}

// List returns app settings ordered by updated_at, then id.
// With UpdatedSince set it is a delta pull: every row changed
// at or after that instant, soft-deleted rows included.
// Without it, it is a full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.AppSettings, error) {
	q := models.QueryWithTrashed[models.AppSettings]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.AppSettings{}
	}

	return rows, nil
}

// Get returns the app settings with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.AppSettings, error) {
	row, err := models.FindWithTrashed[models.AppSettings](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.AppSettings{}, ErrNotFound
		}

		return models.AppSettings{}, err
	}

	return row, nil
}

// DailyStepGoal reads the fixed daily step goal from the live
// singleton row, nil when no row exists, the row is
// soft-deleted, or no goal is set.
func (s *Service) DailyStepGoal(ctx context.Context) (*int64, error) {
	row, err := models.Find[models.AppSettings](ctx, SingletonID)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}

		return nil, err
	}

	return row.DailyStepGoal, nil
}

// SetDailyStepGoal writes the goal onto the singleton row
// (creating it on first use) through the same last-write-wins
// upsert the REST endpoint uses, stamped at the server receipt
// time. A nil goal clears it.
func (s *Service) SetDailyStepGoal(ctx context.Context, goal *int64) (models.AppSettings, error) {
	row, _, err := s.Upsert(ctx, Input{
		ID:              SingletonID,
		DailyStepGoal:   goal,
		ClientUpdatedAt: normalizeTime(ctx, date.Now(ctx)),
	})
	if err != nil {
		return models.AppSettings{}, err
	}

	return row, nil
}

// Upsert creates the app settings or replaces them in full. A
// write whose ClientUpdatedAt is not strictly newer than the
// stored row's is accepted but superseded, so the stored row
// comes back unchanged (replaying a request is a no-op).
// Against a tombstone, a strictly newer write restores the
// row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.AppSettings, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	var (
		row     models.AppSettings
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			existing, err := lockSettings(ctx, in.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				row = models.AppSettings{
					ID:              in.ID,
					DailyStepGoal:   in.DailyStepGoal,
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

			existing.DailyStepGoal = in.DailyStepGoal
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
			return models.AppSettings{}, false, err
		}

		return row, created, nil
	}
}

// SoftDelete tombstones the app settings with the given id.
// The delete competes last-write-wins on the supplied client
// time (the server receipt time when nil): a stale delete
// leaves the row untouched, and a winning repeat delete
// against an existing tombstone keeps the original deleted_at
// while advancing client_updated_at, so an intervening write
// cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.AppSettings, error) {
	var row models.AppSettings

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockSettings(ctx, id)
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
		return models.AppSettings{}, err
	}

	return row, nil
}

// errConcurrentInsert marks a lost insert race in Upsert:
// another transaction created the row first, so the attempt
// rolls back and retries once against the winner.
var errConcurrentInsert = errors.New("appsettings: concurrent insert won the row")

// lockSettings reads app settings for mutation inside a
// transaction, holding a row lock until that transaction ends,
// so the last-write-wins check and the write that follows it
// are serialized. Soft-deleted rows are included.
func lockSettings(ctx context.Context, id uuid.UUID) (models.AppSettings, error) {
	return model.Query[models.AppSettings]().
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
