// Package shoes is the shoe domain service behind the REST
// endpoints. It owns the ADR-0001 offline-sync rules
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft-delete tombstones, updated_since delta pulls) in one place,
// plus the derived mileage: start_km plus the recorded distances
// of completed run workouts worn in the shoe.
package shoes

import (
	"context"
	"errors"
	"time"

	"uuid"

	"app/models"
	"app/services/syncstore"
)

// ErrNotFound means no shoe exists with the given id.
var ErrNotFound = errors.New("shoes: no shoe with that id")

// Service persists shoes. It is stateless.
type Service struct{}

// New builds the shoe service.
func New() *Service {
	return &Service{}
}

// Input is a full shoe as written by one sync upsert: every
// writable field plus the client write time that competes
// last-write-wins. Server-managed timestamps never appear here, and
// neither does total_km: mileage is computed on read, never stored.
type Input struct {
	ID              uuid.UUID
	Name            string
	RetiredAt       *time.Time
	StartKM         float64
	ClientUpdatedAt time.Time
}

// List returns shoes ordered by updated_at, then id. With
// UpdatedSince set it is a delta pull: every row changed at or after
// that instant, soft-deleted rows included. Without it, it is a
// full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.Shoe, error) {
	return syncstore.List[models.Shoe](ctx, updatedSince)
}

// Get returns the shoe with the given id, including a soft-deleted
// row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.Shoe, error) {
	return syncstore.Get[models.Shoe](ctx, id, ErrNotFound)
}

// Mileages computes the derived total kilometres for each shoe:
// start_km plus every completed run workout's recorded distance
// (endurance_telemetry.distance_m, converted to kilometres) where
// the workout's shoe_id points at the shoe. Planned and skipped
// workouts, non-run disciplines, soft-deleted workouts and
// telemetry, and telemetry without a distance never count.
func (s *Service) Mileages(ctx context.Context, shoes []models.Shoe) (map[uuid.UUID]float64, error) {
	totals := make(map[uuid.UUID]float64, len(shoes))
	ids := make([]uuid.UUID, 0, len(shoes))
	for _, shoe := range shoes {
		totals[shoe.ID] = shoe.StartKM
		ids = append(ids, shoe.ID)
	}
	if len(ids) == 0 {
		return totals, nil
	}

	workouts, err := models.Query[models.Workout]().
		WhereIn("shoe_id", ids).
		WhereEq("discipline", models.DisciplineRun).
		WhereEq("status", models.WorkoutStatusCompleted).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(workouts) == 0 {
		return totals, nil
	}

	workoutShoe := make(map[uuid.UUID]uuid.UUID, len(workouts))
	workoutIDs := make([]uuid.UUID, 0, len(workouts))
	for _, workout := range workouts {
		workoutShoe[workout.ID] = *workout.ShoeID
		workoutIDs = append(workoutIDs, workout.ID)
	}

	telemetry, err := models.Query[models.EnduranceTelemetry]().
		WhereIn("workout_id", workoutIDs).
		WhereNotNull("distance_m").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	for _, record := range telemetry {
		totals[workoutShoe[record.WorkoutID]] += *record.DistanceM / 1000
	}

	return totals, nil
}

// Upsert creates the shoe or replaces it in full. A write whose
// ClientUpdatedAt is not strictly newer than the stored row's is
// accepted but superseded, so the stored row comes back unchanged
// (replaying a request is a no-op). Against a tombstone, a strictly
// newer write restores the row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.Shoe, bool, error) {
	candidate := &models.Shoe{
		ID:              in.ID,
		Name:            in.Name,
		RetiredAt:       in.RetiredAt,
		StartKM:         in.StartKM,
		ClientUpdatedAt: in.ClientUpdatedAt,
	}

	return syncstore.Upsert(ctx, candidate, func(existing, candidate *models.Shoe) {
		existing.Name = candidate.Name
		existing.RetiredAt = candidate.RetiredAt
		existing.StartKM = candidate.StartKM
	}, syncstore.UpsertOptions[models.Shoe]{})
}

// SoftDelete tombstones the shoe with the given id. The delete
// competes last-write-wins on the supplied client time (the server
// receipt time when nil): a stale delete leaves the row untouched,
// and a winning repeat delete against an existing tombstone keeps
// the original deleted_at while advancing client_updated_at, so an
// intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.Shoe, error) {
	return syncstore.SoftDelete[models.Shoe, *models.Shoe](ctx, id, clientUpdatedAt, ErrNotFound)
}
