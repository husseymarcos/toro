package planauthoring

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"uuid"

	"app/models"
	"app/services/guardrails"
	"app/services/trainingblocks"
	workoutsvc "app/services/workouts"
)

// suppressGuardrailCheck is the internal override reason handed to
// the inner per-write services while a whole-block save is in
// flight. Guardrails drop error-severity violations for any
// non-empty reason, which defers the verdict to the single
// whole-block pass at the end of SaveBlock's transaction (the
// intermediate warnings it produces are discarded). It is never
// recorded in workout notes: the audit note uses only the
// caller's real override reason.
const suppressGuardrailCheck = "planauthoring: whole-block check pending"

// BlockSave is one atomic whole-block authoring operation: the
// block row, the full desired workout aggregates for it (in the
// order they should be written and reported), and any workouts
// to soft-delete in the same transaction. A workout whose
// BlockID is nil joins the block; one naming another block is a
// validation error. OverrideReason, when non-empty, allows the
// save despite guardrail errors and is recorded in every written
// workout's notes.
type BlockSave struct {
	Block          trainingblocks.Input
	Workouts       []workoutsvc.WorkoutInput
	DeletedIDs     []uuid.UUID
	DeleteAt       *time.Time
	OverrideReason string
}

// BlockSaveResult is the committed outcome of SaveBlock. Workouts
// are the stored rows in input order; Warnings are the deduped
// advisory findings of the single whole-block guardrail pass.
type BlockSaveResult struct {
	Block    models.TrainingBlock
	Created  bool
	Workouts []models.Workout
	SavedIDs []uuid.UUID
	Warnings []guardrails.Violation
}

// SaveBlock persists a whole block plan atomically in a single
// db.Transaction: structural validation and reference checks run
// first, then the block upsert, each workout upsert, and each
// workout soft-delete join the transaction (the inner services'
// own transactions become savepoints), and finally one guardrail
// pass over the reconciled block — loaded from the transaction's
// own writes, so last-write-wins losers and untouched stored
// workouts are judged as stored, not as proposed — decides
// whether the transaction commits. Any failure (validation,
// references, guardrails, database) rolls the whole save back:
// nothing is half-saved. Error-severity violations without an
// override reason come back as *guardrails.Error; structural and
// reference failures as *ValidationError with "workouts.{i}."
// prefixed field paths (plus "block." paths for the block row).
func (s *Service) SaveBlock(ctx context.Context, in BlockSave) (BlockSaveResult, error) {
	override := strings.TrimSpace(in.OverrideReason)

	if fields := validateBlockSave(in); len(fields) > 0 {
		return BlockSaveResult{}, &ValidationError{Fields: fields}
	}

	workouts := make([]workoutsvc.WorkoutInput, len(in.Workouts))
	copy(workouts, in.Workouts)
	blockID := in.Block.ID
	for i := range workouts {
		workouts[i].BlockID = &blockID
		if override != "" {
			workouts[i].Notes = WithOverrideNote(workouts[i].Notes, override)
		}
	}

	suppress := override
	if suppress == "" {
		suppress = suppressGuardrailCheck
	}

	var result BlockSaveResult

	err := db.Transaction(ctx, func(txCtx context.Context) error {
		if fields, err := s.checkBlockRefs(txCtx, workouts, in.DeletedIDs, blockID); err != nil {
			return err
		} else if len(fields) > 0 {
			return &ValidationError{Fields: fields}
		}

		blockInput := in.Block
		blockInput.OverrideReason = suppress
		blockRow, created, _, err := s.blocks.Upsert(txCtx, blockInput)
		if err != nil {
			return err
		}
		result.Block = blockRow
		result.Created = created

		result.Workouts = make([]models.Workout, 0, len(workouts))
		result.SavedIDs = make([]uuid.UUID, 0, len(workouts))
		for _, wi := range workouts {
			wi.OverrideReason = suppress
			row, _, _, err := s.workouts.UpsertWorkout(txCtx, wi)
			if err != nil {
				return err
			}
			result.Workouts = append(result.Workouts, row)
			result.SavedIDs = append(result.SavedIDs, wi.ID)
		}

		for _, deletedID := range in.DeletedIDs {
			if _, err := s.workouts.DeleteWorkout(txCtx, deletedID, in.DeleteAt); err != nil {
				return err
			}
		}

		warnings, err := s.checkReconciledBlock(txCtx, blockInput, override)
		if err != nil {
			return err
		}
		result.Warnings = warnings

		return nil
	})
	if err != nil {
		return BlockSaveResult{}, err
	}

	if result.Warnings == nil {
		result.Warnings = []guardrails.Violation{}
	}

	return result, nil
}

// validateBlockSave is the structural gate for SaveBlock: block
// enum/date agreement, duplicate workout and deletion ids,
// workout/deletion overlap, per-workout block agreement, and each
// workout's canonical aggregate validation.
func validateBlockSave(in BlockSave) map[string][]string {
	fields := map[string][]string{}
	block := in.Block

	if strings.TrimSpace(block.Name) == "" {
		fields["block.name"] = []string{"The name field is required."}
	}
	checkEnum(blockStatuses, block.Status, "block.status", "status", fields)
	if block.DisciplineFocus != nil {
		checkEnum(disciplines, *block.DisciplineFocus, "block.discipline_focus", "discipline focus", fields)
	}
	if block.StartDate != nil && block.EndDate != nil && block.EndDate.Before(*block.StartDate) {
		fields["block.end_date"] = []string{"The end date field must be after or on the start date field."}
	}

	deletedSet := map[uuid.UUID]bool{}
	for _, id := range in.DeletedIDs {
		if deletedSet[id] {
			fields["deleted_workout_ids"] = []string{"The deleted workout ids field is duplicated."}
		}
		deletedSet[id] = true
	}

	seenWorkouts := map[uuid.UUID]bool{}
	for i, w := range in.Workouts {
		prefix := fmt.Sprintf("workouts.%d.", i)
		if seenWorkouts[w.ID] {
			fields[prefix+"id"] = []string{msgDuplicated}
		}
		seenWorkouts[w.ID] = true
		if deletedSet[w.ID] {
			fields[prefix+"id"] = []string{"The id field is also listed in deleted_workout_ids."}
		}
		if w.BlockID != nil && *w.BlockID != block.ID {
			fields[prefix+"block_id"] = []string{msgBlockMatch}
		}
		for key, messages := range ValidateWorkoutAggregate(w, prefix) {
			fields[key] = messages
		}
	}

	return fields
}

// checkBlockRefs verifies every foreign reference in the save
// names a real row (soft-deleted rows count, mirroring the
// workout service) and every deletion belongs to this block. It
// runs inside SaveBlock's transaction before any write, so a bad
// reference fails the whole save with workouts.{i}. field paths.
func (s *Service) checkBlockRefs(ctx context.Context, workouts []workoutsvc.WorkoutInput, deletedIDs []uuid.UUID, blockID uuid.UUID) (map[string][]string, error) {
	fields := map[string][]string{}

	for i, in := range workouts {
		prefix := fmt.Sprintf("workouts.%d.", i)
		for j, ex := range in.Exercises {
			if _, err := models.FindWithTrashed[models.Exercise](ctx, ex.ExerciseID); err != nil {
				if db.IsNotFound(err) {
					fields[fmt.Sprintf("%sworkout_exercises.%d.exercise_id", prefix, j)] =
						[]string{"The selected exercise id is invalid."}
					continue
				}

				return nil, err
			}
		}
		if in.ShoeID != nil {
			if _, err := models.FindWithTrashed[models.Shoe](ctx, *in.ShoeID); err != nil {
				if db.IsNotFound(err) {
					fields[prefix+"shoe_id"] = []string{"The selected shoe id is invalid."}
					continue
				}

				return nil, err
			}
		}
	}

	for _, deletedID := range deletedIDs {
		row, found, err := findWorkout(ctx, deletedID)
		if err != nil {
			return nil, err
		}
		if !found {
			fields["deleted_workout_ids"] = []string{"The selected deleted workout id is invalid."}

			continue
		}
		if row.BlockID == nil || *row.BlockID != blockID {
			fields["deleted_workout_ids"] = []string{"The selected deleted workout id does not belong to this block."}
		}
	}

	return fields, nil
}

func findWorkout(ctx context.Context, id uuid.UUID) (models.Workout, bool, error) {
	row, err := models.FindWithTrashed[models.Workout](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.Workout{}, false, nil
		}

		return models.Workout{}, false, err
	}

	return row, true, nil
}

// checkReconciledBlock runs the single guardrail pass over the
// block as the transaction has reconciled it: every live workout
// the block owns (written, untouched, or restored) is the plan,
// every other live workout is history. It must run inside
// SaveBlock's transaction after all writes. Without an override
// reason, error-severity violations roll the save back as a
// *guardrails.Error; with one, only the deduped warnings return.
func (s *Service) checkReconciledBlock(ctx context.Context, block trainingblocks.Input, override string) ([]guardrails.Violation, error) {
	all, err := guardrails.LoadWorkouts(ctx, uuid.UUID{})
	if err != nil {
		return nil, err
	}

	var planWorkouts []guardrails.Workout
	history := make([]guardrails.Workout, 0, len(all))
	for _, w := range all {
		if w.BlockID != nil && *w.BlockID == block.ID {
			planWorkouts = append(planWorkouts, w)
		} else {
			history = append(history, w)
		}
	}

	plan := guardrails.Plan{
		Block:    &guardrails.Block{ID: block.ID, StartDate: block.StartDate, EndDate: block.EndDate},
		Workouts: planWorkouts,
	}
	opts := s.guardrails
	opts.OverrideReason = ""
	result := guardrails.Check(plan, history, opts)

	if errs := guardrails.Errors(result); len(errs) > 0 && override == "" {
		return nil, &guardrails.Error{Violations: errs}
	}

	warnings := make([]guardrails.Violation, 0, len(result))
	for _, v := range result {
		if v.Severity != guardrails.SeverityError {
			warnings = append(warnings, v)
		}
	}

	return DedupeViolations(warnings), nil
}
