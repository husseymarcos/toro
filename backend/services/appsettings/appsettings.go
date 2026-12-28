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
	"uuid"

	"app/models"
	"app/services/syncstore"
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
	return syncstore.List[models.AppSettings](ctx, updatedSince)
}

// Get returns the app settings with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.AppSettings, error) {
	return syncstore.Get[models.AppSettings](ctx, id, ErrNotFound)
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
		ClientUpdatedAt: date.Now(ctx),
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
	candidate := &models.AppSettings{
		ID:              in.ID,
		DailyStepGoal:   in.DailyStepGoal,
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	return syncstore.Upsert(ctx, candidate, func(existing, candidate *models.AppSettings) {
		existing.DailyStepGoal = candidate.DailyStepGoal
	}, syncstore.UpsertOptions[models.AppSettings]{})
}

// SoftDelete tombstones the app settings with the given id.
// The delete competes last-write-wins on the supplied client
// time (the server receipt time when nil): a stale delete
// leaves the row untouched, and a winning repeat delete
// against an existing tombstone keeps the original deleted_at
// while advancing client_updated_at, so an intervening write
// cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.AppSettings, error) {
	return syncstore.SoftDelete[models.AppSettings, *models.AppSettings](ctx, id, clientUpdatedAt, ErrNotFound)
}
