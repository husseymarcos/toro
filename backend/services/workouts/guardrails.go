// Guardrail enforcement for workout writes. Every upsert path
// (aggregate, standalone exercise, standalone step) runs the check
// inside its write transaction, after last-write-wins
// reconciliation, against the reconciled stored state — never
// against the raw payload, whose older children may lose (or
// survive omission) during reconciliation and leave a committed
// plan different from the one proposed. A violation returns an
// error from the transaction closure, rolling the write back.
//
// The check covers every workout the write affected (the
// destination plus each child's previous owner when a move lands
// elsewhere), and each candidate is checked against its previous
// block as well as its new one, so moving a workout (or its sole
// deload week) out of a block cannot strand the old block in
// violation. Prior scheduled dates and block IDs (photos captured
// before reconciliation) are passed as history so the ramp rule
// still sees the weeks a move vacates; volumes always come from
// the reconciled rows because the plan version wins in Check.
//
// Concurrency: each write transaction first takes the shared plan
// lock (guardrails.AcquirePlanLock, a PostgreSQL advisory lock
// that exists even on an empty database) and then locks every
// workout row in shared ID order, so the guardrail read and the
// write it guards are serialized against other plan writes
// instead of racing on a shared weekly baseline. The reconcile
// step then re-locks its subset in the same order, which is a
// no-op for rows this transaction already holds.
//
// On success the warning-severity violations are returned for the
// handler to surface; error-severity violations are returned as a
// *guardrails.Error (warnings are discarded on a blocked write).
package workouts

import (
	"context"
	"strings"

	"uuid"

	"app/models"
	"app/services/guardrails"
)

// lockAllWorkouts serializes plan writes inside the caller's
// transaction: the shared advisory plan lock first, then every
// workout row (tombstones included) in ID order. Missing rows
// cannot occur between the ID read and the locks inside one
// transaction on the supported drivers, and lockWorkouts skips
// any that do.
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
	_, err = lockWorkouts(ctx, ids...)

	return err
}

// priorPhotos snapshots the scheduled date and block of the given
// workouts before reconciliation. The resulting minimal DTOs are
// passed to checkWorkouts as history: Check's plan-wins merge
// keeps volumes from the reconciled rows while the ramp rule
// still sees the weeks and blocks the write vacated.
func priorPhotos(ctx context.Context, ids []uuid.UUID) ([]guardrails.Workout, error) {
	photos := make([]guardrails.Workout, 0, len(ids))
	for _, id := range ids {
		row, err := models.FindWithTrashed[models.Workout](ctx, id)
		if err != nil {
			continue
		}
		photos = append(photos, guardrails.Workout{
			ID:            row.ID,
			BlockID:       row.BlockID,
			ScheduledDate: row.ScheduledDate,
		})
	}

	return photos, nil
}

// checkWorkouts guardrail-checks the reconciled state of each
// affected workout against all other live workouts. It must run
// inside the write transaction, after reconciliation. Owners with
// no live row (a tombstoned workout) are skipped. Each candidate
// is checked once per distinct block it belongs to before and
// after the write. Warnings are returned deduplicated.
func (s *Service) checkWorkouts(ctx context.Context, ownerIDs []uuid.UUID, prior []guardrails.Workout, overrideReason string) ([]guardrails.Violation, error) {
	all, err := guardrails.LoadWorkouts(ctx, uuid.UUID{})
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]guardrails.Workout, len(all))
	for _, w := range all {
		byID[w.ID] = w
	}
	priorByID := make(map[uuid.UUID]guardrails.Workout, len(prior))
	for _, w := range prior {
		priorByID[w.ID] = w
	}

	var warnings []guardrails.Violation
	seen := map[string]bool{}
	opts := s.guardrails
	opts.OverrideReason = overrideReason

	for _, id := range ownerIDs {
		candidate, ok := byID[id]
		if !ok {
			continue
		}
		history := make([]guardrails.Workout, 0, len(all))
		for _, w := range all {
			if w.ID != id {
				history = append(history, w)
			}
		}
		if photo, ok := priorByID[id]; ok {
			history = append(history, photo)
		}

		blocks, err := s.blocksToCheck(ctx, candidate, priorByID[id])
		if err != nil {
			return nil, err
		}
		for _, block := range blocks {
			plan := guardrails.Plan{
				Block:    block,
				Workouts: []guardrails.Workout{candidate},
			}
			result := guardrails.Check(plan, history, opts)
			if errs := guardrails.Errors(result); len(errs) > 0 {
				return nil, &guardrails.Error{Violations: errs}
			}
			for _, v := range result {
				key := v.Rule + "|" + violationIDKey(v.WorkoutIDs)
				if !seen[key] {
					seen[key] = true
					warnings = append(warnings, v)
				}
			}
		}
	}

	return warnings, nil
}

// blocksToCheck returns the distinct blocks a candidate belongs to
// after the write and (when it changed) before it. A missing or
// tombstoned block yields nil for that entry; when the candidate
// has no block on either side the result is a single nil.
func (s *Service) blocksToCheck(ctx context.Context, candidate, prior guardrails.Workout) ([]*guardrails.Block, error) {
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, blockID := range []*uuid.UUID{candidate.BlockID, prior.BlockID} {
		if blockID != nil && !seen[*blockID] {
			seen[*blockID] = true
			ids = append(ids, *blockID)
		}
	}
	if len(ids) == 0 {
		return []*guardrails.Block{nil}, nil
	}

	blocks := make([]*guardrails.Block, 0, len(ids))
	for _, id := range ids {
		block, err := guardrails.LoadBlock(ctx, id)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}

	return blocks, nil
}

func violationIDKey(ids []uuid.UUID) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id.String())
	}

	return strings.Join(parts, ",")
}
