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
	"uuid"

	"app/models"
	"app/services/syncstore"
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
	return syncstore.List[models.StepBucket](ctx, updatedSince)
}

// Get returns the step bucket with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.StepBucket, error) {
	return syncstore.Get[models.StepBucket](ctx, id, ErrNotFound)
}

// Upsert creates the step bucket or replaces it in full. A
// write whose ClientUpdatedAt is not strictly newer than the
// stored row's is accepted but superseded, so the stored row
// comes back unchanged (replaying a request is a no-op).
// Against a tombstone, a strictly newer write restores the
// row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.StepBucket, bool, error) {
	candidate := &models.StepBucket{
		ID:              in.ID,
		Date:            in.Date,
		Hour:            in.Hour,
		Steps:           in.Steps,
		DistanceM:       in.DistanceM,
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	return syncstore.Upsert(ctx, candidate, func(existing, candidate *models.StepBucket) {
		existing.Date = candidate.Date
		existing.Hour = candidate.Hour
		existing.Steps = candidate.Steps
		existing.DistanceM = candidate.DistanceM
	}, syncstore.UpsertOptions[models.StepBucket]{})
}

// SoftDelete tombstones the step bucket with the given id. The
// delete competes last-write-wins on the supplied client time
// (the server receipt time when nil): a stale delete leaves
// the row untouched, and a winning repeat delete against an
// existing tombstone keeps the original deleted_at while
// advancing client_updated_at, so an intervening write cannot
// restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.StepBucket, error) {
	return syncstore.SoftDelete[models.StepBucket, *models.StepBucket](ctx, id, clientUpdatedAt, ErrNotFound)
}
