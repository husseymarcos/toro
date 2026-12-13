package trainingblocks

import (
	"context"

	"go.laravel.com/date"
	"uuid"

	"app/services/guardrails"
)

// CheckProposedBlock runs the shared guardrails check over a whole
// proposed block plan (the web plan editor's save shape) without
// writing anything. The proposed workouts are the plan; every other
// live workout is history, except the ones named in workouts or
// excludeIDs (workouts the same save deletes), which the plan side
// already represents or removes. The check always runs without an
// override reason so callers can render the error-severity subset
// themselves; the configured guardrail options (ramp cap, threshold
// pace) are the service's own.
func (s *Service) CheckProposedBlock(ctx context.Context, blockID uuid.UUID, startDate, endDate *date.Date, workouts []guardrails.Workout, excludeIDs []uuid.UUID) ([]guardrails.Violation, error) {
	all, err := guardrails.LoadWorkouts(ctx, uuid.UUID{})
	if err != nil {
		return nil, err
	}

	excluded := make(map[uuid.UUID]bool, len(workouts)+len(excludeIDs))
	for _, w := range workouts {
		excluded[w.ID] = true
	}
	for _, id := range excludeIDs {
		excluded[id] = true
	}

	history := make([]guardrails.Workout, 0, len(all))
	for _, w := range all {
		if !excluded[w.ID] {
			history = append(history, w)
		}
	}

	plan := guardrails.Plan{
		Block:    &guardrails.Block{ID: blockID, StartDate: startDate, EndDate: endDate},
		Workouts: workouts,
	}
	opts := s.guardrails
	opts.OverrideReason = ""

	return guardrails.Check(plan, history, opts), nil
}
