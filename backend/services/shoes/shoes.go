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

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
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
	q := models.QueryWithTrashed[models.Shoe]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.Shoe{}
	}

	return rows, nil
}

// Get returns the shoe with the given id, including a soft-deleted
// row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.Shoe, error) {
	row, err := models.FindWithTrashed[models.Shoe](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.Shoe{}, ErrNotFound
		}

		return models.Shoe{}, err
	}

	return row, nil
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
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	var (
		row     models.Shoe
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			existing, err := lockShoe(ctx, in.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				row = models.Shoe{
					ID:              in.ID,
					Name:            in.Name,
					RetiredAt:       in.RetiredAt,
					StartKM:         in.StartKM,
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

			existing.Name = in.Name
			existing.RetiredAt = in.RetiredAt
			existing.StartKM = in.StartKM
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
			return models.Shoe{}, false, err
		}

		return row, created, nil
	}
}

// SoftDelete tombstones the shoe with the given id. The delete
// competes last-write-wins on the supplied client time (the server
// receipt time when nil): a stale delete leaves the row untouched,
// and a winning repeat delete against an existing tombstone keeps
// the original deleted_at while advancing client_updated_at, so an
// intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.Shoe, error) {
	var row models.Shoe

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockShoe(ctx, id)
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
		return models.Shoe{}, err
	}

	return row, nil
}

// errConcurrentInsert marks a lost insert race in Upsert: another
// transaction created the row first, so the attempt rolls back and
// retries once against the winner.
var errConcurrentInsert = errors.New("shoes: concurrent insert won the row")

// lockShoe reads a shoe for mutation inside a transaction, holding
// a row lock until that transaction ends, so the last-write-wins
// check and the write that follows it are serialized. Soft-deleted
// rows are included.
func lockShoe(ctx context.Context, id uuid.UUID) (models.Shoe, error) {
	return model.Query[models.Shoe]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// normalizeTime truncates t to the connection's timestamp precision.
// Bound timestamps are truncated on the way to the database, so an
// untruncated incoming client_updated_at would otherwise compare
// newer than its own stored form on every replay.
func normalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}
