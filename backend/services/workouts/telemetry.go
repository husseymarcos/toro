package workouts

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

// TelemetryInput is one endurance telemetry record as written by a
// sync upsert: the recorded distance, pace, elevation, heart rate,
// splits document, and encoded route for a workout. Splits is the
// raw JSON document the recorder produced, stored verbatim.
type TelemetryInput struct {
	ID              uuid.UUID
	WorkoutID       uuid.UUID
	DistanceM       *float64
	AvgPaceSecKm    *float64
	ElevationGainM  *float64
	AvgHR           *float64
	Splits          *models.RawJSON
	RoutePolyline   *string
	ClientUpdatedAt time.Time
}

// GetTelemetry returns the telemetry record with the given id,
// including a soft-deleted row.
func (s *Service) GetTelemetry(ctx context.Context, id uuid.UUID) (models.EnduranceTelemetry, error) {
	row, err := models.FindWithTrashed[models.EnduranceTelemetry](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.EnduranceTelemetry{}, ErrNotFound
		}

		return models.EnduranceTelemetry{}, err
	}

	return row, nil
}

// ListTelemetry is the delta pull for endurance telemetry: with
// UpdatedSince, every row changed at or after that instant,
// tombstones included; without it, a full pull.
func (s *Service) ListTelemetry(ctx context.Context, updatedSince *time.Time) ([]models.EnduranceTelemetry, error) {
	q := models.QueryWithTrashed[models.EnduranceTelemetry]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.EnduranceTelemetry{}
	}

	return rows, nil
}

// UpsertTelemetry creates the telemetry record or replaces it in
// full, advancing the owning workout's updated_at when the row
// changes. The boolean reports creation.
//
// A workout carries at most one telemetry record: a write naming a
// new id for a workout that already has a record under a different
// id is rejected (re-uploads reuse the record's id, so replaying a
// request stays a no-op). A record may move to a workout with no
// telemetry yet, like any other child row.
func (s *Service) UpsertTelemetry(ctx context.Context, in TelemetryInput) (models.EnduranceTelemetry, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	if err := requireExists[models.Workout](ctx, in.WorkoutID); err != nil {
		if !db.IsNotFound(err) {
			return models.EnduranceTelemetry{}, false, err
		}

		return models.EnduranceTelemetry{}, false, &ValidationError{Fields: map[string][]string{
			"workout_id": {"The selected workout id is invalid."},
		}}
	}

	var (
		row     models.EnduranceTelemetry
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			// Parent workout(s) first, matching the aggregate
			// upsert's lock order.
			parentIDs := []uuid.UUID{in.WorkoutID}
			if prev, err := models.FindWithTrashed[models.EnduranceTelemetry](ctx, in.ID); err == nil && prev.WorkoutID != in.WorkoutID {
				parentIDs = append(parentIDs, prev.WorkoutID)
			}
			locked, err := lockWorkouts(ctx, parentIDs...)
			if err != nil {
				return err
			}

			stored, storedErr := lockTelemetry(ctx, in.ID)
			exists := storedErr == nil
			if storedErr != nil && !db.IsNotFound(storedErr) {
				return storedErr
			}
			if exists && !locked[stored.WorkoutID] {
				return errOwnershipChanged
			}

			// A stale replay is accepted but superseded
			// before any destination check: it returns the
			// stored row wherever it now lives (a replay of a
			// write that moved the record elsewhere must not
			// trip over the destination's new occupant).
			if exists && !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
				row = stored

				return nil
			}

			// One record per workout: a different record
			// already owning the destination workout
			// rejects the write.
			occupant, occErr := model.Query[models.EnduranceTelemetry]().
				WhereEq("workout_id", in.WorkoutID).LockForUpdate().First(ctx)
			if occErr != nil && !db.IsNotFound(occErr) {
				return occErr
			}
			if occErr == nil && occupant.ID != in.ID {
				return &ValidationError{Fields: map[string][]string{
					"workout_id": {"The workout already has a telemetry record."},
				}}
			}

			tRow, applied, err := applyTelemetry(ctx, in, stored, exists)
			if err != nil {
				if db.IsUniqueViolation(err) && attempt == 0 {
					return errConcurrentInsert
				}

				return err
			}
			row = tRow
			created = !exists && applied
			if !applied {
				return nil
			}

			if err := bumpWorkout(ctx, in.WorkoutID); err != nil {
				return err
			}
			if exists && stored.WorkoutID != in.WorkoutID {
				if err := bumpWorkout(ctx, stored.WorkoutID); err != nil {
					return err
				}
			}

			return nil
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.EnduranceTelemetry{}, false, err
		}

		break
	}

	return row, created, nil
}

// DeleteTelemetry soft-deletes the telemetry record,
// last-write-wins, advancing the owning workout's updated_at on a
// winning delete.
func (s *Service) DeleteTelemetry(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.EnduranceTelemetry, error) {
	var row models.EnduranceTelemetry

	for attempt := 0; ; attempt++ {
		row = models.EnduranceTelemetry{}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			var locked map[uuid.UUID]bool
			if prev, err := models.FindWithTrashed[models.EnduranceTelemetry](ctx, id); err == nil {
				if locked, err = lockWorkouts(ctx, prev.WorkoutID); err != nil {
					return err
				}
			}

			existing, err := lockTelemetry(ctx, id)
			if err != nil {
				if db.IsNotFound(err) {
					return ErrNotFound
				}

				return err
			}
			row = existing
			if !locked[existing.WorkoutID] {
				return errOwnershipChanged
			}

			mutation := normalizeTime(ctx, date.Now(ctx))
			if clientUpdatedAt != nil {
				mutation = normalizeTime(ctx, *clientUpdatedAt)
			}
			if !mutation.After(existing.ClientUpdatedAt) {
				return nil
			}

			now := normalizeTime(ctx, date.Now(ctx))
			if err := tombstoneTelemetryRow(ctx, &existing, mutation, now); err != nil {
				return err
			}
			row = existing

			return bumpWorkout(ctx, existing.WorkoutID)
		})
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.EnduranceTelemetry{}, err
		}

		break
	}

	return row, nil
}

// lockTelemetry reads a telemetry record for mutation inside a
// transaction, holding a row lock until that transaction ends.
func lockTelemetry(ctx context.Context, id uuid.UUID) (models.EnduranceTelemetry, error) {
	return model.Query[models.EnduranceTelemetry]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// applyTelemetry creates the telemetry record, or replaces it in
// full when strictly newer (clearing any tombstone). It reports
// whether the row changed.
func applyTelemetry(ctx context.Context, in TelemetryInput, stored models.EnduranceTelemetry, exists bool) (models.EnduranceTelemetry, bool, error) {
	if !exists {
		row := models.EnduranceTelemetry{
			ID:              in.ID,
			WorkoutID:       in.WorkoutID,
			DistanceM:       in.DistanceM,
			AvgPaceSecKm:    in.AvgPaceSecKm,
			ElevationGainM:  in.ElevationGainM,
			AvgHR:           in.AvgHR,
			Splits:          in.Splits,
			RoutePolyline:   in.RoutePolyline,
			ClientUpdatedAt: in.ClientUpdatedAt,
		}
		if err := model.Create(ctx, &row); err != nil {
			return models.EnduranceTelemetry{}, false, err
		}

		return row, true, nil
	}
	if !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
		return stored, false, nil
	}

	stored.WorkoutID = in.WorkoutID
	stored.DistanceM = in.DistanceM
	stored.AvgPaceSecKm = in.AvgPaceSecKm
	stored.ElevationGainM = in.ElevationGainM
	stored.AvgHR = in.AvgHR
	stored.Splits = in.Splits
	stored.RoutePolyline = in.RoutePolyline
	stored.ClientUpdatedAt = in.ClientUpdatedAt
	stored.DeletedAt = nil
	if err := model.Save(ctx, &stored); err != nil {
		return models.EnduranceTelemetry{}, false, err
	}

	return stored, true, nil
}

func tombstoneTelemetryRow(ctx context.Context, row *models.EnduranceTelemetry, mutation, now time.Time) error {
	row.ClientUpdatedAt, row.DeletedAt = tombstoneState(row.DeletedAt, mutation, now)

	return model.Save(ctx, row)
}
