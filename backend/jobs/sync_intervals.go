package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/services"
)

// SyncIntervals runs one Intervals.icu sync pass (issue #64):
// import recent watch activities, then push planned structured
// workouts to the calendar. Without INTERVALS_ICU_API_KEY and
// INTERVALS_ICU_ATHLETE_ID the service is disabled and the job
// succeeds as a no-op.
type SyncIntervals struct{}

func (SyncIntervals) JobOptions() queue.Options {
	return queue.Options{
		Tries:   3,
		Backoff: []time.Duration{time.Minute, 5 * time.Minute},
		Timeout: 2 * time.Minute,
	}
}

func (j SyncIntervals) Handle(ctx context.Context) error {
	return services.From(ctx).IntervalsICU.Sync(ctx)
}
