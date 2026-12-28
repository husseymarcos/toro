// Package gymprofiles is the gym-profile domain service behind the
// REST endpoints. It owns the ADR-0001 offline-sync rules
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft-delete tombstones, updated_since delta pulls) in one place
// so the exercise library filter and the plan editor can share
// them later.
package gymprofiles

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/db"
	"uuid"

	"app/models"
	"app/services/syncstore"
)

// ErrNotFound means no gym profile exists with the given id.
var ErrNotFound = errors.New("gymprofiles: no gym profile with that id")

// Service persists gym profiles. It is stateless.
type Service struct{}

// New builds the gym-profile service.
func New() *Service {
	return &Service{}
}

// Input is a full gym profile as written by one sync upsert: every
// writable field plus the client write time that competes
// last-write-wins. Server-managed timestamps never appear here.
type Input struct {
	ID              uuid.UUID
	Name            string
	Equipment       []string
	ClientUpdatedAt time.Time
}

// List returns gym profiles ordered by updated_at, then id. With
// UpdatedSince set it is a delta pull: every row changed at or after
// that instant, soft-deleted rows included. Without it, it is a
// full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.GymProfile, error) {
	return syncstore.List[models.GymProfile](ctx, updatedSince)
}

// Get returns the gym profile with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.GymProfile, error) {
	return syncstore.Get[models.GymProfile](ctx, id, ErrNotFound)
}

// Upsert creates the gym profile or replaces it in full. A write
// whose ClientUpdatedAt is not strictly newer than the stored row's
// is accepted but superseded, so the stored row comes back unchanged
// (replaying a request is a no-op). Against a tombstone, a strictly
// newer write restores the row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.GymProfile, bool, error) {
	candidate := &models.GymProfile{
		ID:              in.ID,
		Name:            in.Name,
		Equipment:       stringListJSON(in.Equipment),
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	return syncstore.Upsert(ctx, candidate, func(existing, candidate *models.GymProfile) {
		existing.Name = candidate.Name
		existing.Equipment = candidate.Equipment
	}, syncstore.UpsertOptions[models.GymProfile]{})
}

// SoftDelete tombstones the gym profile with the given id. The
// delete competes last-write-wins on the supplied client time (the
// server receipt time when nil): a stale delete leaves the row
// untouched, and a winning repeat delete against an existing
// tombstone keeps the original deleted_at while advancing
// client_updated_at, so an intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.GymProfile, error) {
	return syncstore.SoftDelete[models.GymProfile, *models.GymProfile](ctx, id, clientUpdatedAt, ErrNotFound)
}

// stringListJSON wraps a string list for a JSON column. A nil list
// stays NULL; a provided list (even empty) is stored as given.
func stringListJSON(v []string) *db.JSON[[]string] {
	if v == nil {
		return nil
	}

	return &db.JSON[[]string]{V: v}
}
