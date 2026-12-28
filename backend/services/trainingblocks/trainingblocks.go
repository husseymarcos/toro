// Package trainingblocks is the training-block domain service behind
// the REST endpoints. It owns the ADR-0001 offline-sync rules
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft-delete tombstones, updated_since delta pulls) in one place so
// the web plan editor and the MCP coach tools can share them later.
package trainingblocks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services/guardrails"
	"app/services/syncstore"
)

// ErrNotFound means no training block exists with the given id.
var ErrNotFound = errors.New("trainingblocks: no training block with that id")

// Service persists training blocks. It carries the guardrails
// options every block write is checked against.
type Service struct {
	guardrails guardrails.Options
}

// New builds the training-block service.
func New(opts guardrails.Options) *Service {
	return &Service{guardrails: opts}
}

// Input is a full training block as written by one sync upsert:
// every writable field plus the client write time that competes
// last-write-wins. Server-managed timestamps never appear here.
type Input struct {
	ID              uuid.UUID
	Name            string
	Goal            *string
	DisciplineFocus *string
	StartDate       *date.Date
	EndDate         *date.Date
	Status          string
	ClientUpdatedAt time.Time
	// OverrideReason, when non-empty, allows a write that would
	// otherwise be blocked by guardrail errors.
	OverrideReason string
}

// List returns training blocks ordered by updated_at, then id. With
// UpdatedSince set it is a delta pull: every row changed at or after
// that instant, soft-deleted rows included. Without it, it is a
// full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.TrainingBlock, error) {
	return syncstore.List[models.TrainingBlock](ctx, updatedSince)
}

// Get returns the training block with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.TrainingBlock, error) {
	return syncstore.Get[models.TrainingBlock](ctx, id, ErrNotFound)
}

// Upsert creates the training block or replaces it in full. A write
// whose ClientUpdatedAt is not strictly newer than the stored row's
// is accepted but superseded, so the stored row comes back unchanged
// (replaying a request is a no-op). Against a tombstone, a strictly
// newer write restores the row. The boolean reports creation.
// Guardrails run inside the transaction on applied writes only (a
// superseded write changes nothing and is never blocked); the
// returned violations are the warnings the committed plan carries.
func (s *Service) Upsert(ctx context.Context, in Input) (models.TrainingBlock, bool, []guardrails.Violation, error) {
	candidate := &models.TrainingBlock{
		ID:              in.ID,
		Name:            in.Name,
		Goal:            in.Goal,
		DisciplineFocus: in.DisciplineFocus,
		StartDate:       in.StartDate,
		EndDate:         in.EndDate,
		Status:          in.Status,
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	var warnings []guardrails.Violation
	row, created, err := syncstore.Upsert(ctx, candidate, func(existing, candidate *models.TrainingBlock) {
		existing.Name = candidate.Name
		existing.Goal = candidate.Goal
		existing.DisciplineFocus = candidate.DisciplineFocus
		existing.StartDate = candidate.StartDate
		existing.EndDate = candidate.EndDate
		existing.Status = candidate.Status
	}, syncstore.UpsertOptions[models.TrainingBlock]{
		BeforeLock: func(ctx context.Context) error {
			warnings = nil

			return lockAllWorkouts(ctx)
		},
		AfterWrite: func(ctx context.Context, _ *models.TrainingBlock, _ bool) error {
			var err error
			warnings, err = s.checkBlock(ctx, in)

			return err
		},
	})
	if err != nil {
		return models.TrainingBlock{}, false, nil, err
	}

	return row, created, warnings, nil
}

// SoftDelete tombstones the training block with the given id. The
// delete competes last-write-wins on the supplied client time (the
// server receipt time when nil): a stale delete leaves the row
// untouched, and a winning repeat delete against an existing
// tombstone keeps the original deleted_at while advancing
// client_updated_at, so an intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.TrainingBlock, error) {
	return syncstore.SoftDelete[models.TrainingBlock, *models.TrainingBlock](ctx, id, clientUpdatedAt, ErrNotFound)
}

// checkBlock runs the shared guardrails service over the block's
// stored workouts (with the proposed block identity and dates)
// against all live workouts as history. It must run inside the
// write transaction, after the block row is saved, with every
// workout row locked. A new or empty block has no workouts yet
// and always passes. Error-severity violations block the write
// (rolling the transaction back) unless the input carries an
// override reason; warnings are returned for the handler.
func (s *Service) checkBlock(ctx context.Context, in Input) ([]guardrails.Violation, error) {
	history, err := guardrails.LoadWorkouts(ctx, uuid.UUID{})
	if err != nil {
		return nil, err
	}

	planWorkouts := make([]guardrails.Workout, 0)
	for _, w := range history {
		if w.BlockID != nil && *w.BlockID == in.ID {
			planWorkouts = append(planWorkouts, w)
		}
	}

	plan := guardrails.Plan{
		Block:    &guardrails.Block{ID: in.ID, StartDate: in.StartDate, EndDate: in.EndDate},
		Workouts: planWorkouts,
	}
	opts := s.guardrails
	opts.OverrideReason = in.OverrideReason
	result := guardrails.Check(plan, history, opts)
	if errs := guardrails.Errors(result); len(errs) > 0 {
		return nil, &guardrails.Error{Violations: errs}
	}

	return result, nil
}

// lockAllWorkouts locks every workout row (tombstones included) in
// ID order inside the caller's transaction, serializing block
// writes against workout writes for the guardrail check (the
// workout service locks in the same order).
func lockAllWorkouts(ctx context.Context) error {
	if err := guardrails.AcquirePlanLock(ctx); err != nil {
		return err
	}

	rows, err := models.QueryWithTrashed[models.Workout]().Get(ctx)
	if err != nil {
		return err
	}

	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})
	for _, id := range ids {
		if _, err := model.Query[models.Workout]().
			WhereEq("id", id).
			LockForUpdate().
			First(ctx); err != nil {
			if db.IsNotFound(err) {
				continue
			}

			return err
		}
	}

	return nil
}
