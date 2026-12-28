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
	"app/services/guardrails"
	"app/services/syncstore"
)

// ErrNotReschedulable means the workout cannot be moved: only
// planned workouts reschedule. Completed (and skipped) sessions
// are history, so the calendar leaves them where they happened.
var ErrNotReschedulable = errors.New("workouts: only planned workouts can be rescheduled")

// Reschedule moves one planned workout to another day. It is the
// narrow write behind the calendar's drag-to-reschedule: only
// scheduled_date (and the client's write time) change; the rest of
// the aggregate stays exactly as stored. The move runs inside one
// transaction under the shared plan lock and passes the same
// guardrails check as a full upsert on the reconciled state, with
// the vacated week fed back as history, so a ramp spike or a
// stranded deload week created by the move blocks it (returned as
// a *guardrails.Error) while warnings pass through to the caller.
//
// Conflicts follow ADR-0001: a client_updated_at that is not
// strictly newer than the stored row's supersedes nothing — the
// stored workout is returned unchanged. Moving to the current day
// is likewise a no-op. A zero client_updated_at means the server
// receipt time.
func (s *Service) Reschedule(ctx context.Context, id uuid.UUID, newDate date.Date, clientUpdatedAt time.Time, overrideReason string) (models.Workout, []guardrails.Violation, error) {
	if clientUpdatedAt.IsZero() {
		clientUpdatedAt = date.Now(ctx)
	}
	clientUpdatedAt = syncstore.NormalizeTime(ctx, clientUpdatedAt)

	var warnings []guardrails.Violation

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := lockAllWorkouts(ctx); err != nil {
			return err
		}
		if _, err := lockWorkouts(ctx, id); err != nil {
			return err
		}

		row, err := lockWorkout(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}
		if row.Status != models.WorkoutStatusPlanned {
			return ErrNotReschedulable
		}
		if !clientUpdatedAt.After(row.ClientUpdatedAt) {
			return nil
		}
		if row.ScheduledDate != nil && row.ScheduledDate.String() == newDate.String() {
			return nil
		}

		priors, err := priorPhotos(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}

		moved := newDate
		row.ScheduledDate = &moved
		row.ClientUpdatedAt = clientUpdatedAt
		if err := model.Save(ctx, &row); err != nil {
			return err
		}

		warnings, err = s.checkWorkouts(ctx, []uuid.UUID{id}, priors, overrideReason)

		return err
	})
	if err != nil {
		return models.Workout{}, nil, err
	}

	row, err := s.Get(ctx, id)
	if err != nil {
		return models.Workout{}, nil, err
	}

	return row, warnings, nil
}
