// Package padel is the padel-match domain service behind the REST
// endpoints (issue #79). It owns the ADR-0001 offline-sync rules
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft-delete tombstones, updated_since delta pulls) in one place.
// Padel matches are their own synced activity, separate from the
// workout disciplines; completed matches feed the unified training
// load model in the workouts service.
package padel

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

// ErrNotFound means no padel match exists with the given id.
var ErrNotFound = errors.New("padel: no padel match with that id")

// Service persists padel matches. It is stateless.
type Service struct{}

// New builds the padel service.
func New() *Service {
	return &Service{}
}

// Input is a full padel match as written by one sync upsert: every
// writable field plus the client write time that competes
// last-write-wins. Server-managed timestamps never appear here.
type Input struct {
	ID              uuid.UUID
	PlayedDate      date.Date
	Status          string
	DurationSec     *int64
	RPE             *float64
	PartnerName     *string
	OpponentNames   []string
	Result          *string
	ScoreText       *string
	Notes           *string
	ClientUpdatedAt time.Time
}

// List returns padel matches ordered by updated_at, then id. With
// UpdatedSince set it is a delta pull: every row changed at or after
// that instant, soft-deleted rows included. Without it, it is a
// full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.PadelMatch, error) {
	return syncstore.List[models.PadelMatch](ctx, updatedSince)
}

// Get returns the padel match with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.PadelMatch, error) {
	return syncstore.Get[models.PadelMatch](ctx, id, ErrNotFound)
}

// Upsert creates the padel match or replaces it in full. A write whose
// ClientUpdatedAt is not strictly newer than the stored row's is
// accepted but superseded, so the stored row comes back unchanged
// (replaying a request is a no-op). Against a tombstone, a strictly
// newer write restores the row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.PadelMatch, bool, error) {
	candidate := &models.PadelMatch{
		ID:              in.ID,
		PlayedDate:      in.PlayedDate,
		Status:          in.Status,
		DurationSec:     in.DurationSec,
		RPE:             in.RPE,
		PartnerName:     in.PartnerName,
		OpponentNames:   stringListJSON(in.OpponentNames),
		Result:          in.Result,
		ScoreText:       in.ScoreText,
		Notes:           in.Notes,
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	return syncstore.Upsert(ctx, candidate, func(existing, candidate *models.PadelMatch) {
		existing.PlayedDate = candidate.PlayedDate
		existing.Status = candidate.Status
		existing.DurationSec = candidate.DurationSec
		existing.RPE = candidate.RPE
		existing.PartnerName = candidate.PartnerName
		existing.OpponentNames = candidate.OpponentNames
		existing.Result = candidate.Result
		existing.ScoreText = candidate.ScoreText
		existing.Notes = candidate.Notes
	}, syncstore.UpsertOptions[models.PadelMatch]{})
}

// SoftDelete tombstones the padel match with the given id. The delete
// competes last-write-wins on the supplied client time (the server
// receipt time when nil): a stale delete leaves the row untouched,
// and a winning repeat delete against an existing tombstone keeps
// the original deleted_at while advancing client_updated_at, so an
// intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.PadelMatch, error) {
	return syncstore.SoftDelete[models.PadelMatch, *models.PadelMatch](ctx, id, clientUpdatedAt, ErrNotFound)
}

// stringListJSON wraps a string list for a JSON column. A nil list
// stays NULL; a provided list (even empty) is stored as given.
func stringListJSON(v []string) *db.JSON[[]string] {
	if v == nil {
		return nil
	}

	return &db.JSON[[]string]{V: v}
}
