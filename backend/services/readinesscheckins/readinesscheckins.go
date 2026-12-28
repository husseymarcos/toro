// Package readinesscheckins is the readiness check-in domain
// service behind the REST endpoints. It owns the ADR-0001
// offline-sync rules (client-generated UUIDs, last-write-wins
// on client_updated_at, soft-delete tombstones, updated_since
// delta pulls) on top of the shared syncstore module, plus
// the one-live-check-in-per-date conflict rule and the read
// query (with the window averages the MCP read tools report)
// shared by the REST handler and the MCP tools. The HTTP
// handler is a thin transport adapter over this service.
package readinesscheckins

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

// ErrNotFound means no readiness check-in exists with the
// given id.
var ErrNotFound = errors.New("readinesscheckins: no check-in with that id")

// ErrDateConflict means an applied write would leave two live
// check-ins for one date. At most one live check-in exists per
// date; tombstones do not occupy their date.
var ErrDateConflict = errors.New("readinesscheckins: a live check-in already exists for that date")

// Service persists readiness check-ins. It is stateless.
type Service struct{}

// New builds the readiness check-in service.
func New() *Service {
	return &Service{}
}

// Input is a full readiness check-in as written by one sync
// upsert: every writable field plus the client write time
// that competes last-write-wins. Server-managed timestamps
// never appear here.
type Input struct {
	ID              uuid.UUID
	Date            date.Date
	BodyweightKg    *float64
	SleepHours      *float64
	Soreness15      *int64
	Energy15        *int64
	Notes           *string
	ClientUpdatedAt time.Time
}

// ListFilters narrows a List call. UpdatedSince turns the call
// into an ADR-0001 delta pull (tombstones included). From and To
// filter on the check-in date inclusively.
type ListFilters struct {
	UpdatedSince *time.Time
	From         *date.Date
	To           *date.Date
}

// List returns readiness check-ins ordered by updated_at, then
// id, mirroring the REST list handler's query exactly. Rows are
// soft-deleted included; MCP read tools exclude tombstones over
// the returned rows because they back coaching context, not
// offline-sync reconciliation.
func (s *Service) List(ctx context.Context, filters ListFilters) ([]models.ReadinessCheckin, error) {
	q := models.QueryWithTrashed[models.ReadinessCheckin]().
		OrderBy("updated_at").OrderBy("id")
	if filters.UpdatedSince != nil {
		q = q.WhereGe("updated_at", *filters.UpdatedSince)
	}
	if filters.From != nil {
		q = q.WhereGe("date", *filters.From)
	}
	if filters.To != nil {
		q = q.WhereLe("date", *filters.To)
	}

	rows, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.ReadinessCheckin{}
	}

	return rows, nil
}

// Get returns the readiness check-in with the given id,
// including a soft-deleted row, so clients can reconcile local
// state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.ReadinessCheckin, error) {
	return syncstore.Get[models.ReadinessCheckin](ctx, id, ErrNotFound)
}

// Upsert creates the readiness check-in or replaces it in
// full. A write whose ClientUpdatedAt is not strictly newer
// than the stored row's is accepted but superseded, so the
// stored row comes back unchanged (replaying a request is a
// no-op) and never trips the date rule. Against a tombstone,
// a strictly newer write restores the row. An applied write
// for a date already owned by a different live check-in
// reports ErrDateConflict and changes nothing. The boolean
// reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.ReadinessCheckin, bool, error) {
	candidate := &models.ReadinessCheckin{
		ID:              in.ID,
		Date:            in.Date,
		BodyweightKg:    in.BodyweightKg,
		SleepHours:      in.SleepHours,
		Soreness15:      in.Soreness15,
		Energy15:        in.Energy15,
		Notes:           in.Notes,
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	row, created, err := syncstore.Upsert(ctx, candidate, func(existing, candidate *models.ReadinessCheckin) {
		existing.Date = candidate.Date
		existing.BodyweightKg = candidate.BodyweightKg
		existing.SleepHours = candidate.SleepHours
		existing.Soreness15 = candidate.Soreness15
		existing.Energy15 = candidate.Energy15
		existing.Notes = candidate.Notes
	}, syncstore.UpsertOptions[models.ReadinessCheckin]{
		BeforeWrite: func(ctx context.Context) error {
			return checkDateConflict(ctx, in.ID, in.Date)
		},
	})
	if db.IsUniqueViolation(err) {
		// A concurrent write took the date between the
		// check and the insert; the partial unique index
		// is the backstop, and the conflict is the same.
		return models.ReadinessCheckin{}, false, ErrDateConflict
	}
	if err != nil {
		return models.ReadinessCheckin{}, false, err
	}

	return row, created, nil
}

// checkDateConflict reports ErrDateConflict when a live
// check-in other than id already owns day.
func checkDateConflict(ctx context.Context, id uuid.UUID, day date.Date) error {
	conflict, err := models.Query[models.ReadinessCheckin]().
		WhereEq("date", day).WhereNe("id", id).Exists(ctx)
	if err != nil {
		return err
	}
	if conflict {
		return ErrDateConflict
	}

	return nil
}

// SoftDelete tombstones the readiness check-in with the given
// id. The delete competes last-write-wins on the supplied
// client time (the server receipt time when nil): a stale
// delete leaves the row untouched, and a winning repeat delete
// against an existing tombstone keeps the original deleted_at
// while advancing client_updated_at, so an intervening write
// cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.ReadinessCheckin, error) {
	return syncstore.SoftDelete[models.ReadinessCheckin, *models.ReadinessCheckin](ctx, id, clientUpdatedAt, ErrNotFound)
}

// Averages is the mean of the live check-ins inside a window.
// Each average is nil when no live check-in in the window logged
// that measure, so "no data" never reads as a zero.
type Averages struct {
	Count             int64
	AverageEnergy15   *float64
	AverageSoreness15 *float64
	AverageSleepHours *float64
}

// AveragesSince computes the window averages over live
// check-ins whose date falls in [from, to] inclusive. It reuses
// List for the rows, so the REST query and this aggregation can
// never drift apart.
func (s *Service) AveragesSince(ctx context.Context, from, to date.Date) (Averages, error) {
	rows, err := s.List(ctx, ListFilters{From: &from, To: &to})
	if err != nil {
		return Averages{}, err
	}

	averages := Averages{}
	var energySum, sorenessSum, sleepSum float64
	var energyCount, sorenessCount, sleepCount int64
	for _, row := range rows {
		if row.DeletedAt != nil {
			continue
		}
		averages.Count++
		if row.Energy15 != nil {
			energySum += float64(*row.Energy15)
			energyCount++
		}
		if row.Soreness15 != nil {
			sorenessSum += float64(*row.Soreness15)
			sorenessCount++
		}
		if row.SleepHours != nil {
			sleepSum += *row.SleepHours
			sleepCount++
		}
	}
	averages.AverageEnergy15 = meanPtr(energySum, energyCount)
	averages.AverageSoreness15 = meanPtr(sorenessSum, sorenessCount)
	averages.AverageSleepHours = meanPtr(sleepSum, sleepCount)

	return averages, nil
}

func meanPtr(sum float64, count int64) *float64 {
	if count == 0 {
		return nil
	}
	mean := sum / float64(count)

	return &mean
}
