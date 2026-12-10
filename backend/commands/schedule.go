package commands

import (
	"context"

	"go.laravel.com/schedule"

	"app/jobs"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()
	// Intervals.icu import + structured-workout push (issue #64).
	// The job no-ops when INTERVALS_ICU_API_KEY or
	// INTERVALS_ICU_ATHLETE_ID is unset, so this stays registered
	// unconditionally and an unconfigured deploy schedules
	// harmlessly.
	s.Job(jobs.SyncIntervals{}).Hourly().WithoutOverlapping()
}
