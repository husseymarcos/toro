package workouts

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services/guardrails"
	"app/services/syncstore"
)

// UpsertWorkout creates the workout aggregate or reconciles it
// against the stored one, atomically in a single transaction.
//
// The parent row follows the usual rule: it applies only when its
// client_updated_at is strictly newer than the stored row's, and a
// strictly newer write against a tombstone restores it. Embedded
// children reconcile per row, each on its own client_updated_at and
// independently of the parent's outcome: a present exercise, set,
// or step applies only when strictly newer than the stored child.
// A previously known child omitted from the payload is soft-deleted
// at the containing write's client_updated_at (the workout's for
// exercises and steps, the exercise's for sets, and the workout's
// again for sets of an omitted exercise) only when that timestamp
// is strictly newer than the stored child's. When anything changed
// without the parent winning, the parent's server updated_at still
// advances, so delta pulls never miss child edits. Replaying the
// same request changes nothing. The boolean reports creation.
// Guardrails run inside the transaction on the reconciled state
// (see guardrails.go); the returned violations are the warnings
// the committed plan carries.
func (s *Service) UpsertWorkout(ctx context.Context, in WorkoutInput) (models.Workout, bool, []guardrails.Violation, error) {
	normalizeWorkoutInput(ctx, &in)

	if err := s.checkWorkoutRefs(ctx, in); err != nil {
		return models.Workout{}, false, nil, err
	}

	var (
		created  bool
		warnings []guardrails.Violation
	)

	for attempt := 0; ; attempt++ {
		created = false
		warnings = nil
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := lockAllWorkouts(ctx); err != nil {
				return err
			}

			preIDs, err := collectAffectedWorkouts(ctx, in)
			if err != nil {
				return err
			}
			priors, err := priorPhotos(ctx, preIDs)
			if err != nil {
				return err
			}

			var affectedIDs []uuid.UUID

			var applied bool

			created, affectedIDs, applied, err = s.reconcileWorkout(ctx, in)
			if err != nil {
				if db.IsUniqueViolation(err) && attempt == 0 {
					return errConcurrentInsert
				}

				return err
			}

			if applied {
				warnings, err = s.checkWorkouts(ctx, affectedIDs, priors, in.OverrideReason)
			}

			return err
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.Workout{}, false, nil, err
		}

		break
	}

	row, err := s.Get(ctx, in.ID)
	if err != nil {
		return models.Workout{}, false, nil, err
	}

	return row, created, warnings, nil
}

// checkWorkoutRefs verifies the aggregate's foreign references name
// existing rows (soft-deleted rows count: the foreign keys accept
// them, and offline clients may sync against a tombstone). Block,
// shoe, and library-exercise references are the workout's own.
func (s *Service) checkWorkoutRefs(ctx context.Context, in WorkoutInput) error {
	fields := map[string][]string{}

	if in.BlockID != nil {
		if _, err := models.FindWithTrashed[models.TrainingBlock](ctx, *in.BlockID); err != nil {
			if !db.IsNotFound(err) {
				return err
			}
			fields["block_id"] = []string{"The selected block id is invalid."}
		}
	}
	if in.ShoeID != nil {
		if _, err := models.FindWithTrashed[models.Shoe](ctx, *in.ShoeID); err != nil {
			if !db.IsNotFound(err) {
				return err
			}
			fields["shoe_id"] = []string{"The selected shoe id is invalid."}
		}
	}
	for i, ex := range in.Exercises {
		if _, err := models.FindWithTrashed[models.Exercise](ctx, ex.ExerciseID); err != nil {
			if !db.IsNotFound(err) {
				return err
			}
			fields[fieldPath("workout_exercises", i, "exercise_id")] =
				[]string{"The selected exercise id is invalid."}
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}

	return nil
}

func fieldPath(prefix string, index int, leaf string) string {
	return prefix + "." + itoa(index) + "." + leaf
}

func itoa(i int) string {
	return strconv.Itoa(i)
}

// collectAffectedWorkouts reads the current owner of every child
// the payload names, plus the destination workout, without locks.
// The caller locks that set in shared order before locking any
// child (see lockWorkouts) and revalidates after the child locks.
func collectAffectedWorkouts(ctx context.Context, in WorkoutInput) ([]uuid.UUID, error) {
	ids := []uuid.UUID{in.ID}

	for _, ex := range in.Exercises {
		row, err := models.FindWithTrashed[models.WorkoutExercise](ctx, ex.ID)
		if err != nil {
			if !db.IsNotFound(err) {
				return nil, err
			}
			// A brand-new exercise has no owner yet, but its
			// sets may already exist under another workout
			// (a move into the new slot): still scan them.
		} else {
			ids = append(ids, row.WorkoutID)
		}

		for _, set := range ex.Sets {
			setRow, err := models.FindWithTrashed[models.WorkoutSet](ctx, set.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return nil, err
				}
				continue
			}
			if wid, found, err := workoutOfExercise(ctx, setRow.WorkoutExerciseID); err != nil {
				return nil, err
			} else if found {
				ids = append(ids, wid)
			}
		}
	}
	for _, step := range in.Steps {
		row, err := models.FindWithTrashed[models.EnduranceStep](ctx, step.ID)
		if err != nil {
			if !db.IsNotFound(err) {
				return nil, err
			}
			continue
		}
		ids = append(ids, row.WorkoutID)
	}
	for _, leg := range in.Legs {
		row, err := models.FindWithTrashed[models.BrickLeg](ctx, leg.ID)
		if err != nil {
			if !db.IsNotFound(err) {
				return nil, err
			}
			continue
		}
		ids = append(ids, row.WorkoutID)
	}

	return ids, nil
}

// reconcileWorkout applies one aggregate write inside the caller's
// transaction and reports whether the workout row was created, the workouts that own applied children before or after the write (destination included), and whether anything applied.
func (s *Service) reconcileWorkout(ctx context.Context, in WorkoutInput) (bool, []uuid.UUID, bool, error) {
	now := syncstore.NormalizeTime(ctx, date.Now(ctx))

	// Lock every affected workout (destination plus each named
	// child's current owner) in shared order before any child
	// row is locked, so concurrent writes cannot deadlock.
	affectedPre, err := collectAffectedWorkouts(ctx, in)
	if err != nil {
		return false, nil, false, err
	}
	locked, err := lockWorkouts(ctx, affectedPre...)
	if err != nil {
		return false, nil, false, err
	}

	parent, parentErr := lockWorkout(ctx, in.ID)
	parentExists := parentErr == nil
	if parentErr != nil && !db.IsNotFound(parentErr) {
		return false, nil, false, parentErr
	}

	created := false
	parentWon := false
	if !parentExists {
		parent = models.Workout{
			ID:             in.ID,
			BlockID:        in.BlockID,
			Discipline:     in.Discipline,
			Title:          in.Title,
			ScheduledDate:  in.ScheduledDate,
			Status:         in.Status,
			StartedAt:      in.StartedAt,
			EndedAt:        in.EndedAt,
			DurationSec:    in.DurationSec,
			RPE:            in.RPE,
			Notes:          in.Notes,
			FuelingNotes:   in.FuelingNotes,
			ExternalSource: in.ExternalSource,
			ExternalID:     in.ExternalID,
			ShoeID:         in.ShoeID,

			SwimPoolLengthM:      in.SwimPoolLengthM,
			SwimEnvironment:      in.SwimEnvironment,
			SwimPaceSecPer100m:   in.SwimPaceSecPer100m,
			BikeAvgPowerW:        in.BikeAvgPowerW,
			BikeNormalizedPowerW: in.BikeNormalizedPowerW,
			BikeAvgCadenceRpm:    in.BikeAvgCadenceRpm,
			BikeEnvironment:      in.BikeEnvironment,
			BikeTSS:              in.BikeTSS,

			ClientUpdatedAt: in.ClientUpdatedAt,
		}
		if err := model.Create(ctx, &parent); err != nil {
			return false, nil, false, err
		}
		created = true
		parentWon = true
	} else if in.ClientUpdatedAt.After(parent.ClientUpdatedAt) {
		parent.BlockID = in.BlockID
		parent.Discipline = in.Discipline
		parent.Title = in.Title
		parent.ScheduledDate = in.ScheduledDate
		parent.Status = in.Status
		parent.StartedAt = in.StartedAt
		parent.EndedAt = in.EndedAt
		parent.DurationSec = in.DurationSec
		parent.RPE = in.RPE
		parent.Notes = in.Notes
		parent.FuelingNotes = in.FuelingNotes
		parent.ExternalSource = in.ExternalSource
		parent.ExternalID = in.ExternalID
		parent.ShoeID = in.ShoeID
		parent.SwimPoolLengthM = in.SwimPoolLengthM
		parent.SwimEnvironment = in.SwimEnvironment
		parent.SwimPaceSecPer100m = in.SwimPaceSecPer100m
		parent.BikeAvgPowerW = in.BikeAvgPowerW
		parent.BikeNormalizedPowerW = in.BikeNormalizedPowerW
		parent.BikeAvgCadenceRpm = in.BikeAvgCadenceRpm
		parent.BikeEnvironment = in.BikeEnvironment
		parent.BikeTSS = in.BikeTSS
		parent.ClientUpdatedAt = in.ClientUpdatedAt
		parent.DeletedAt = nil
		if err := model.Save(ctx, &parent); err != nil {
			return false, nil, false, err
		}
		parentWon = true
	}

	changed, affected, err := s.reconcileChildren(ctx, in, parent.Discipline, now, locked)
	if err != nil {
		return false, nil, false, err
	}

	// The destination bumps only when a change actually landed
	// under it (a winning set under another workout's slot that
	// stayed home changes nothing here).
	if affected[in.ID] && parentExists && !parentWon {
		if err := bumpWorkout(ctx, in.ID); err != nil {
			return false, nil, false, err
		}
	}
	// Every workout that owned an applied child before or
	// after the write (a move's source, or the true owner when an
	// exercise move loses but its set wins) gets the same bump:
	// its response changes either way, so its delta pull must
	// surface the write.
	for _, ownerID := range sortedIDs(affected) {
		if ownerID == in.ID && parentExists && !parentWon {
			continue
		}
		if err := bumpWorkout(ctx, ownerID); err != nil {
			return false, nil, false, err
		}
	}

	owners := sortedIDs(affected)
	if !affected[in.ID] {
		owners = append(owners, in.ID)
	}

	return created, owners, created || parentWon || changed, nil
}

func sortedIDs(set map[uuid.UUID]bool) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})

	return ids
}

// reconcileChildren applies the embedded exercises, sets, and steps
// of one aggregate write. It reports whether any child row changed
// and the set of workouts that owned an applied child before or
// after the write, so the caller can bump every affected parent
// (a move's source, and the true owner when an exercise move loses
// but its set wins). locked is the pre-locked workout set from
// reconcileWorkout; ownership is revalidated against it after the
// child locks are taken. effectiveDiscipline is the parent
// workout's discipline after this write's own parent reconcile
// (the stored discipline when the parent write loses); brick-leg
// validation runs against it.
func (s *Service) reconcileChildren(ctx context.Context, in WorkoutInput, effectiveDiscipline string, now time.Time, locked map[uuid.UUID]bool) (bool, map[uuid.UUID]bool, error) {
	// Load every stored child this write can touch: rows already
	// under this workout (omission candidates) plus rows the
	// payload names by id, which may currently sit under a
	// different parent (a move reconciles instead of colliding).
	storedExercises, err := model.Query[models.WorkoutExercise]().
		WhereEq("workout_id", in.ID).LockForUpdate().Get(ctx)
	if err != nil {
		return false, nil, err
	}

	exerciseIDs := map[uuid.UUID]bool{}
	exercisesByID := map[uuid.UUID]models.WorkoutExercise{}
	for _, row := range storedExercises {
		exercisesByID[row.ID] = row
		exerciseIDs[row.ID] = true
	}
	payloadExerciseIDs := make([]uuid.UUID, 0, len(in.Exercises))
	for _, ex := range in.Exercises {
		payloadExerciseIDs = append(payloadExerciseIDs, ex.ID)
		exerciseIDs[ex.ID] = true
	}
	if len(payloadExerciseIDs) > 0 {
		named, err := model.Query[models.WorkoutExercise]().
			WhereIn("id", payloadExerciseIDs).LockForUpdate().Get(ctx)
		if err != nil {
			return false, nil, err
		}
		for _, row := range named {
			exercisesByID[row.ID] = row
		}
	}

	setsByID := map[uuid.UUID]models.WorkoutSet{}
	if len(exerciseIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(exerciseIDs))
		for id := range exerciseIDs {
			ids = append(ids, id)
		}
		storedSets, err := model.Query[models.WorkoutSet]().
			WhereIn("workout_exercise_id", ids).LockForUpdate().Get(ctx)
		if err != nil {
			return false, nil, err
		}
		for _, row := range storedSets {
			setsByID[row.ID] = row
		}
	}
	payloadSetIDs := make([]uuid.UUID, 0)
	for _, ex := range in.Exercises {
		for _, set := range ex.Sets {
			payloadSetIDs = append(payloadSetIDs, set.ID)
		}
	}
	if len(payloadSetIDs) > 0 {
		namedSets, err := model.Query[models.WorkoutSet]().
			WhereIn("id", payloadSetIDs).LockForUpdate().Get(ctx)
		if err != nil {
			return false, nil, err
		}
		for _, row := range namedSets {
			setsByID[row.ID] = row
		}
	}

	storedSteps, err := model.Query[models.EnduranceStep]().
		WhereEq("workout_id", in.ID).LockForUpdate().Get(ctx)
	if err != nil {
		return false, nil, err
	}
	stepsByID := map[uuid.UUID]models.EnduranceStep{}
	for _, row := range storedSteps {
		stepsByID[row.ID] = row
	}
	payloadStepIDs := make([]uuid.UUID, 0, len(in.Steps))
	for _, step := range in.Steps {
		payloadStepIDs = append(payloadStepIDs, step.ID)
	}
	if len(payloadStepIDs) > 0 {
		namedSteps, err := model.Query[models.EnduranceStep]().
			WhereIn("id", payloadStepIDs).LockForUpdate().Get(ctx)
		if err != nil {
			return false, nil, err
		}
		for _, row := range namedSteps {
			stepsByID[row.ID] = row
		}
	}

	storedLegs, err := model.Query[models.BrickLeg]().
		WhereEq("workout_id", in.ID).LockForUpdate().Get(ctx)
	if err != nil {
		return false, nil, err
	}
	legsByID := map[uuid.UUID]models.BrickLeg{}
	for _, row := range storedLegs {
		legsByID[row.ID] = row
	}
	payloadLegIDs := make([]uuid.UUID, 0, len(in.Legs))
	for _, leg := range in.Legs {
		payloadLegIDs = append(payloadLegIDs, leg.ID)
	}
	if len(payloadLegIDs) > 0 {
		namedLegs, err := model.Query[models.BrickLeg]().
			WhereIn("id", payloadLegIDs).LockForUpdate().Get(ctx)
		if err != nil {
			return false, nil, err
		}
		for _, row := range namedLegs {
			legsByID[row.ID] = row
		}
	}

	// Revalidate ownership now that the child locks are held: a
	// concurrent move since the pre-lock read would leave some
	// owner outside the locked set, and bumping it later could
	// deadlock or miss. Retry the whole transaction instead.
	if err := validateLockedOwnership(ctx, exercisesByID, setsByID, stepsByID, legsByID, locked); err != nil {
		return false, nil, err
	}
	exerciseOwnerBefore := map[uuid.UUID]uuid.UUID{}
	for id, row := range exercisesByID {
		exerciseOwnerBefore[id] = row.WorkoutID
	}

	presentExercises := map[uuid.UUID]bool{}
	presentSets := map[uuid.UUID]bool{}
	for _, ex := range in.Exercises {
		presentExercises[ex.ID] = true
		for _, set := range ex.Sets {
			presentSets[set.ID] = true
		}
	}
	presentSteps := map[uuid.UUID]bool{}
	for _, step := range in.Steps {
		presentSteps[step.ID] = true
	}
	presentLegs := map[uuid.UUID]bool{}
	for _, leg := range in.Legs {
		presentLegs[leg.ID] = true
	}

	changed := false
	affected := map[uuid.UUID]bool{}

	for _, exIn := range in.Exercises {
		stored, exists := exercisesByID[exIn.ID]
		row, applied, err := applyExercise(ctx, exIn, stored, exists)
		if err != nil {
			return false, nil, err
		}
		exercisesByID[exIn.ID] = row
		changed = changed || applied
		if applied {
			if exists {
				affected[stored.WorkoutID] = true
			}
			affected[exIn.WorkoutID] = true
		}

		presentHere := map[uuid.UUID]bool{}
		for _, setIn := range exIn.Sets {
			presentHere[setIn.ID] = true
			sStored, sExists := setsByID[setIn.ID]
			sRow, sApplied, err := applySet(ctx, setIn, exIn.ID, sStored, sExists)
			if err != nil {
				return false, nil, err
			}
			setsByID[setIn.ID] = sRow
			changed = changed || sApplied
			if sApplied {
				// The workout owning the set before this
				// write (its old exercise's owner, from
				// the pre-write snapshot when known) and
				// after it (the containing exercise's
				// owner now, which differs from the
				// destination when the exercise move
				// lost) both change response.
				if sExists {
					if before, ok := exerciseOwnerBefore[sStored.WorkoutExerciseID]; ok {
						affected[before] = true
					} else if wid, found, err := workoutOfExercise(ctx, sStored.WorkoutExerciseID); err != nil {
						return false, nil, err
					} else if found {
						affected[wid] = true
					}
				}
				affected[exercisesByID[exIn.ID].WorkoutID] = true
			}
		}

		// Sets stored under this exercise but absent from its
		// payload tombstone at the exercise write's time, when
		// that time is strictly newer than the set's own.
		for _, sStored := range setsByID {
			if sStored.WorkoutExerciseID != exIn.ID || presentHere[sStored.ID] || presentSets[sStored.ID] {
				continue
			}
			if exIn.ClientUpdatedAt.After(sStored.ClientUpdatedAt) {
				if err := tombstoneSetRow(ctx, &sStored, exIn.ClientUpdatedAt, now); err != nil {
					return false, nil, err
				}
				setsByID[sStored.ID] = sStored
				changed = true
				affected[exercisesByID[exIn.ID].WorkoutID] = true
				if before, ok := exerciseOwnerBefore[exIn.ID]; ok {
					affected[before] = true
				}
			}
		}
	}

	// Exercises omitted from the payload tombstone at the workout
	// write's time, cascading to their omitted sets.
	for id, stored := range exercisesByID {
		if presentExercises[id] || stored.WorkoutID != in.ID {
			continue
		}
		if in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
			if err := tombstoneExerciseRow(ctx, &stored, in.ClientUpdatedAt, now); err != nil {
				return false, nil, err
			}
			exercisesByID[id] = stored
			changed = true
			affected[in.ID] = true
			for _, sStored := range setsByID {
				if sStored.WorkoutExerciseID != id || presentSets[sStored.ID] {
					continue
				}
				if in.ClientUpdatedAt.After(sStored.ClientUpdatedAt) {
					if err := tombstoneSetRow(ctx, &sStored, in.ClientUpdatedAt, now); err != nil {
						return false, nil, err
					}
					setsByID[sStored.ID] = sStored
					changed = true
				}
			}
		}
	}

	for _, stepIn := range in.Steps {
		stored, exists := stepsByID[stepIn.ID]
		row, applied, err := applyStep(ctx, stepIn, stored, exists)
		if err != nil {
			return false, nil, err
		}
		stepsByID[stepIn.ID] = row
		changed = changed || applied
		if applied {
			if exists {
				affected[stored.WorkoutID] = true
			}
			affected[stepIn.WorkoutID] = true
		}
	}
	for id, stored := range stepsByID {
		if presentSteps[id] || stored.WorkoutID != in.ID || !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
			continue
		}
		if err := tombstoneStepRow(ctx, &stored, in.ClientUpdatedAt, now); err != nil {
			return false, nil, err
		}
		changed = true
		affected[in.ID] = true
	}

	// Brick legs reconcile only when the payload carries the
	// array: an absent brick_legs leaves stored legs untouched,
	// while a present array (possibly empty) applies and
	// tombstones omitted legs exactly like steps.
	if in.LegsPresent {
		for _, legIn := range in.Legs {
			stored, exists := legsByID[legIn.ID]
			row, applied, err := applyLeg(ctx, legIn, stored, exists)
			if err != nil {
				return false, nil, err
			}
			legsByID[legIn.ID] = row
			changed = changed || applied
			if applied {
				if exists {
					affected[stored.WorkoutID] = true
				}
				affected[legIn.WorkoutID] = true
			}
		}
		for id, stored := range legsByID {
			if presentLegs[id] || stored.WorkoutID != in.ID || !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
				continue
			}
			if err := tombstoneLegRow(ctx, &stored, in.ClientUpdatedAt, now); err != nil {
				return false, nil, err
			}
			legsByID[id] = stored
			changed = true
			affected[in.ID] = true
		}
	}

	// Brick sequence rules run on the final live rows (after
	// last-write-wins and omission tombstones), against the
	// parent's effective discipline: legs exist only on brick
	// workouts, leg_index 0 is the bike leg and 1 the run leg,
	// and no two live legs share an index. Empty and partial
	// sequences stay valid for incremental sync. A violation
	// rejects the whole write (the transaction rolls back).
	liveLegs := make([]models.BrickLeg, 0, len(legsByID))
	for _, leg := range legsByID {
		if leg.WorkoutID == in.ID && leg.DeletedAt == nil {
			liveLegs = append(liveLegs, leg)
		}
	}
	if _, message := brickLegProblem(liveLegs, effectiveDiscipline); message != "" {
		return false, nil, &ValidationError{Fields: map[string][]string{
			"brick_legs": {message},
		}}
	}

	return changed, affected, nil
}

// brickLegProblem reports the first brick-sequence problem in a
// workout's final live legs: kind is "parent" (legs on a
// non-brick workout), "index" (leg_index outside 0–1),
// "discipline" (the leg at an index is the wrong sport), or
// "duplicate" (two live legs at one index). Empty means valid;
// partial sequences (one leg only) are valid.
func brickLegProblem(live []models.BrickLeg, effectiveDiscipline string) (kind, message string) {
	if len(live) == 0 {
		return "", ""
	}
	if effectiveDiscipline != models.DisciplineBrick {
		return "parent", "Brick legs require a brick workout."
	}

	seen := map[int64]bool{}
	for _, leg := range live {
		want := ""
		switch leg.LegIndex {
		case 0:
			want = models.DisciplineBike
		case 1:
			want = models.DisciplineRun
		default:
			return "index", "A brick has a bike leg at leg_index 0 followed by a run leg at leg_index 1."
		}
		if seen[leg.LegIndex] {
			return "duplicate", "The leg_index field is duplicated for this workout."
		}
		seen[leg.LegIndex] = true
		if leg.Discipline != want {
			return "discipline", "A brick has a bike leg at leg_index 0 followed by a run leg at leg_index 1."
		}
	}

	return "", ""
}

// validateLockedOwnership checks every loaded child's current
// owner against the pre-locked workout set. An owner outside the
// set means a concurrent write moved the child after the pre-lock
// read; the caller retries the whole transaction.
func validateLockedOwnership(ctx context.Context, exercisesByID map[uuid.UUID]models.WorkoutExercise, setsByID map[uuid.UUID]models.WorkoutSet, stepsByID map[uuid.UUID]models.EnduranceStep, legsByID map[uuid.UUID]models.BrickLeg, locked map[uuid.UUID]bool) error {
	for _, row := range exercisesByID {
		if !locked[row.WorkoutID] {
			return errOwnershipChanged
		}
	}
	for _, set := range setsByID {
		var owner uuid.UUID
		if ex, ok := exercisesByID[set.WorkoutExerciseID]; ok {
			owner = ex.WorkoutID
		} else {
			wid, found, err := workoutOfExercise(ctx, set.WorkoutExerciseID)
			if err != nil {
				return err
			}
			if !found {
				return errOwnershipChanged
			}
			owner = wid
		}
		if !locked[owner] {
			return errOwnershipChanged
		}
	}
	for _, row := range stepsByID {
		if !locked[row.WorkoutID] {
			return errOwnershipChanged
		}
	}
	for _, row := range legsByID {
		if !locked[row.WorkoutID] {
			return errOwnershipChanged
		}
	}

	return nil
}

// applyExercise creates the exercise slot, or replaces it in full
// when the write is strictly newer than the stored row (clearing
// any tombstone). It reports whether the row changed.
func applyExercise(ctx context.Context, in ExerciseInput, stored models.WorkoutExercise, exists bool) (models.WorkoutExercise, bool, error) {
	if !exists {
		row := models.WorkoutExercise{
			ID:              in.ID,
			WorkoutID:       in.WorkoutID,
			ExerciseID:      in.ExerciseID,
			OrderIndex:      in.OrderIndex,
			SupersetGroup:   in.SupersetGroup,
			TargetSets:      in.TargetSets,
			TargetRepMin:    in.TargetRepMin,
			TargetRepMax:    in.TargetRepMax,
			TargetRIR:       in.TargetRIR,
			RestSec:         in.RestSec,
			ClientUpdatedAt: in.ClientUpdatedAt,
		}
		if err := model.Create(ctx, &row); err != nil {
			return models.WorkoutExercise{}, false, err
		}

		return row, true, nil
	}
	if !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
		return stored, false, nil
	}

	stored.WorkoutID = in.WorkoutID
	stored.ExerciseID = in.ExerciseID
	stored.OrderIndex = in.OrderIndex
	stored.SupersetGroup = in.SupersetGroup
	stored.TargetSets = in.TargetSets
	stored.TargetRepMin = in.TargetRepMin
	stored.TargetRepMax = in.TargetRepMax
	stored.TargetRIR = in.TargetRIR
	stored.RestSec = in.RestSec
	stored.ClientUpdatedAt = in.ClientUpdatedAt
	stored.DeletedAt = nil
	if err := model.Save(ctx, &stored); err != nil {
		return models.WorkoutExercise{}, false, err
	}

	return stored, true, nil
}

// applySet creates the set under exerciseID, or replaces it in
// full when strictly newer. It reports whether the row changed.
func applySet(ctx context.Context, in SetInput, exerciseID uuid.UUID, stored models.WorkoutSet, exists bool) (models.WorkoutSet, bool, error) {
	if !exists {
		row := models.WorkoutSet{
			ID:                in.ID,
			WorkoutExerciseID: exerciseID,
			SetIndex:          in.SetIndex,
			SetType:           in.SetType,
			WeightKg:          in.WeightKg,
			Reps:              in.Reps,
			RIR:               in.RIR,
			CompletedAt:       in.CompletedAt,
			ClientUpdatedAt:   in.ClientUpdatedAt,
		}
		if err := model.Create(ctx, &row); err != nil {
			return models.WorkoutSet{}, false, err
		}

		return row, true, nil
	}
	if !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
		return stored, false, nil
	}

	stored.WorkoutExerciseID = exerciseID
	stored.SetIndex = in.SetIndex
	stored.SetType = in.SetType
	stored.WeightKg = in.WeightKg
	stored.Reps = in.Reps
	stored.RIR = in.RIR
	stored.CompletedAt = in.CompletedAt
	stored.ClientUpdatedAt = in.ClientUpdatedAt
	stored.DeletedAt = nil
	if err := model.Save(ctx, &stored); err != nil {
		return models.WorkoutSet{}, false, err
	}

	return stored, true, nil
}

// applyStep creates the step, or replaces it in full when strictly
// newer. It reports whether the row changed.
func applyStep(ctx context.Context, in StepInput, stored models.EnduranceStep, exists bool) (models.EnduranceStep, bool, error) {
	if !exists {
		row := models.EnduranceStep{
			ID:              in.ID,
			WorkoutID:       in.WorkoutID,
			StepIndex:       in.StepIndex,
			StepType:        in.StepType,
			TargetType:      in.TargetType,
			TargetValue:     in.TargetValue,
			PaceMinSecKm:    in.PaceMinSecKm,
			PaceMaxSecKm:    in.PaceMaxSecKm,
			HRZone:          in.HRZone,
			ClientUpdatedAt: in.ClientUpdatedAt,
		}
		if err := model.Create(ctx, &row); err != nil {
			return models.EnduranceStep{}, false, err
		}

		return row, true, nil
	}
	if !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
		return stored, false, nil
	}

	stored.WorkoutID = in.WorkoutID
	stored.StepIndex = in.StepIndex
	stored.StepType = in.StepType
	stored.TargetType = in.TargetType
	stored.TargetValue = in.TargetValue
	stored.PaceMinSecKm = in.PaceMinSecKm
	stored.PaceMaxSecKm = in.PaceMaxSecKm
	stored.HRZone = in.HRZone
	stored.ClientUpdatedAt = in.ClientUpdatedAt
	stored.DeletedAt = nil
	if err := model.Save(ctx, &stored); err != nil {
		return models.EnduranceStep{}, false, err
	}

	return stored, true, nil
}

// applyLeg creates the brick leg, or replaces it in full when
// strictly newer. It reports whether the row changed.
func applyLeg(ctx context.Context, in LegInput, stored models.BrickLeg, exists bool) (models.BrickLeg, bool, error) {
	if !exists {
		row := models.BrickLeg{
			ID:                in.ID,
			WorkoutID:         in.WorkoutID,
			LegIndex:          in.LegIndex,
			Discipline:        in.Discipline,
			TransitionTimeSec: in.TransitionTimeSec,
			ClientUpdatedAt:   in.ClientUpdatedAt,
		}
		if err := model.Create(ctx, &row); err != nil {
			return models.BrickLeg{}, false, err
		}

		return row, true, nil
	}
	if !in.ClientUpdatedAt.After(stored.ClientUpdatedAt) {
		return stored, false, nil
	}

	stored.WorkoutID = in.WorkoutID
	stored.LegIndex = in.LegIndex
	stored.Discipline = in.Discipline
	stored.TransitionTimeSec = in.TransitionTimeSec
	stored.ClientUpdatedAt = in.ClientUpdatedAt
	stored.DeletedAt = nil
	if err := model.Save(ctx, &stored); err != nil {
		return models.BrickLeg{}, false, err
	}

	return stored, true, nil
}

func tombstoneExerciseRow(ctx context.Context, row *models.WorkoutExercise, mutation, now time.Time) error {
	row.ClientUpdatedAt, row.DeletedAt = syncstore.TombstoneState(row.DeletedAt, mutation, now)

	return model.Save(ctx, row)
}

func tombstoneSetRow(ctx context.Context, row *models.WorkoutSet, mutation, now time.Time) error {
	row.ClientUpdatedAt, row.DeletedAt = syncstore.TombstoneState(row.DeletedAt, mutation, now)

	return model.Save(ctx, row)
}

func tombstoneStepRow(ctx context.Context, row *models.EnduranceStep, mutation, now time.Time) error {
	row.ClientUpdatedAt, row.DeletedAt = syncstore.TombstoneState(row.DeletedAt, mutation, now)

	return model.Save(ctx, row)
}

func tombstoneLegRow(ctx context.Context, row *models.BrickLeg, mutation, now time.Time) error {
	row.ClientUpdatedAt, row.DeletedAt = syncstore.TombstoneState(row.DeletedAt, mutation, now)

	return model.Save(ctx, row)
}

// DeleteWorkout soft-deletes the workout with the given id. The
// delete competes last-write-wins on the supplied client time (the
// server receipt time when nil): a stale delete leaves the row
// untouched, and a winning repeat delete keeps the original
// deleted_at while advancing client_updated_at. Child rows are
// left as they are; the tombstoned parent still reads back with
// its live children so clients can reconcile.
func (s *Service) DeleteWorkout(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.Workout, error) {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockWorkout(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}

		mutation := syncstore.EffectiveTime(ctx, clientUpdatedAt)
		if !mutation.After(existing.ClientUpdatedAt) {
			return nil
		}

		now := syncstore.NormalizeTime(ctx, date.Now(ctx))
		existing.ClientUpdatedAt, existing.DeletedAt = syncstore.TombstoneState(existing.DeletedAt, mutation, now)

		return model.Save(ctx, &existing)
	})
	if err != nil {
		return models.Workout{}, err
	}

	return s.Get(ctx, id)
}
