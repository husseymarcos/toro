// Package readinesscheckins is the readiness check-in domain
// service behind the REST endpoints. It owns the read query (and
// the window averages the MCP read tools report) in one place so
// the REST list handler and the MCP get_readiness_log /
// get_training_summary tools share exactly one query instead of
// duplicating it per surface. Writes stay in the handler for now:
// they carry the one-live-check-in-per-date conflict rule and the
// compare-and-swap-on-client_updated_at dance that the REST
// contract tests pin down.
package readinesscheckins

import (
	"context"
	"time"

	"go.laravel.com/date"

	"app/models"
)

// Service reads readiness check-ins. It is stateless.
type Service struct{}

// New builds the readiness check-in service.
func New() *Service {
	return &Service{}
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
