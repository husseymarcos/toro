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
)

// The standalone child endpoints apply the same per-row
// last-write-wins rules as the nested workout upsert, and any
// change through them advances the owning workout's updated_at so
// workout delta pulls never miss child edits.

// GetExercise returns the workout exercise with the given id,
// including a soft-deleted row, with its live sets loaded.
func (s *Service) GetExercise(ctx context.Context, id uuid.UUID) (models.WorkoutExercise, error) {
	row, err := models.FindWithTrashed[models.WorkoutExercise](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.WorkoutExercise{}, ErrNotFound
		}

		return models.WorkoutExercise{}, err
	}
	if err := model.Load(ctx, &row, "workout_sets"); err != nil {
		return models.WorkoutExercise{}, err
	}

	return row, nil
}

// ListExercises is the delta pull for workout exercises: with
// UpdatedSince, every row changed at or after that instant,
// tombstones included; without it, a full pull.
func (s *Service) ListExercises(ctx context.Context, updatedSince *time.Time) ([]models.WorkoutExercise, error) {
	q := models.QueryWithTrashed[models.WorkoutExercise]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").With("workout_sets").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.WorkoutExercise{}
	}

	return rows, nil
}

// UpsertExercise creates the exercise slot or replaces it in full,
// reconciling its embedded sets per row exactly as the nested
// workout upsert does. The boolean reports creation.
func (s *Service) UpsertExercise(ctx context.Context, in ExerciseInput) (models.WorkoutExercise, bool, []guardrails.Violation, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)
	for i := range in.Sets {
		in.Sets[i].ClientUpdatedAt = normalizeTime(ctx, in.Sets[i].ClientUpdatedAt)
	}

	fields := map[string][]string{}
	if err := requireExists[models.Workout](ctx, in.WorkoutID); err != nil {
		if !db.IsNotFound(err) {
			return models.WorkoutExercise{}, false, nil, err
		}
		fields["workout_id"] = []string{"The selected workout id is invalid."}
	}
	if err := requireExists[models.Exercise](ctx, in.ExerciseID); err != nil {
		if !db.IsNotFound(err) {
			return models.WorkoutExercise{}, false, nil, err
		}
		fields["exercise_id"] = []string{"The selected exercise id is invalid."}
	}
	if len(fields) > 0 {
		return models.WorkoutExercise{}, false, nil, &ValidationError{Fields: fields}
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

			owners := []uuid.UUID{in.WorkoutID}
			if prev, err := models.FindWithTrashed[models.WorkoutExercise](ctx, in.ID); err == nil && prev.WorkoutID != in.WorkoutID {
				owners = append(owners, prev.WorkoutID)
			}
			for _, set := range in.Sets {
				prevSet, err := models.FindWithTrashed[models.WorkoutSet](ctx, set.ID)
				if err != nil {
					continue
				}
				if wid, found, err := workoutOfExercise(ctx, prevSet.WorkoutExerciseID); err == nil && found {
					owners = append(owners, wid)
				}
			}
			priors, err := priorPhotos(ctx, owners)
			if err != nil {
				return err
			}

			var affectedIDs []uuid.UUID

			var applied bool

			created, affectedIDs, applied, err = s.reconcileExercise(ctx, in)
			if err != nil {
				if db.IsUniqueViolation(err) && attempt == 0 {
					return errConcurrentInsert
				}

				return err
			}

			if applied {
				// Check only owners reconciliation actually
				// affected; the pre-write owner list is for
				// prior photos only. Including it would let a
				// stale, rejected child move block this write
				// on an unrelated workout's stored violation.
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
			return models.WorkoutExercise{}, false, nil, err
		}

		break
	}

	row, err := s.GetExercise(ctx, in.ID)
	if err != nil {
		return models.WorkoutExercise{}, false, nil, err
	}

	return row, created, warnings, nil
}

// reconcileExercise applies one standalone exercise write inside
// the caller's transaction, bumps the owning workout(s), and
// reports whether the exercise row was created.
func (s *Service) reconcileExercise(ctx context.Context, in ExerciseInput) (bool, []uuid.UUID, bool, error) {
	now := normalizeTime(ctx, date.Now(ctx))

	// Parent-first locking, matching the aggregate upsert: lock
	// the destination (and any source) workout before the slot,
	// including the current owners of any sets the payload moves.
	parents := []uuid.UUID{in.WorkoutID}
	if prev, err := models.FindWithTrashed[models.WorkoutExercise](ctx, in.ID); err == nil && prev.WorkoutID != in.WorkoutID {
		parents = append(parents, prev.WorkoutID)
	}
	for _, set := range in.Sets {
		prevSet, err := models.FindWithTrashed[models.WorkoutSet](ctx, set.ID)
		if err != nil {
			if db.IsNotFound(err) {
				continue
			}

			return false, nil, false, err
		}
		if wid, found, err := workoutOfExercise(ctx, prevSet.WorkoutExerciseID); err != nil {
			return false, nil, false, err
		} else if found {
			parents = append(parents, wid)
		}
	}
	locked, err := lockWorkouts(ctx, parents...)
	if err != nil {
		return false, nil, false, err
	}

	stored, storedErr := lockExercise(ctx, in.ID)
	exists := storedErr == nil
	if storedErr != nil && !db.IsNotFound(storedErr) {
		return false, nil, false, storedErr
	}
	if exists && !locked[stored.WorkoutID] {
		return false, nil, false, errOwnershipChanged
	}

	exRow, applied, err := applyExercise(ctx, in, stored, exists)
	if err != nil {
		return false, nil, false, err
	}
	changed := applied
	affected := map[uuid.UUID]bool{}
	if applied {
		if exists {
			affected[stored.WorkoutID] = true
		}
		affected[exRow.WorkoutID] = true
	}

	storedSets, err := model.Query[models.WorkoutSet]().
		WhereEq("workout_exercise_id", in.ID).LockForUpdate().Get(ctx)
	if err != nil {
		return false, nil, false, err
	}
	setsByID := map[uuid.UUID]models.WorkoutSet{}
	for _, row := range storedSets {
		setsByID[row.ID] = row
	}
	payloadSetIDs := make([]uuid.UUID, 0, len(in.Sets))
	for _, set := range in.Sets {
		payloadSetIDs = append(payloadSetIDs, set.ID)
	}
	if len(payloadSetIDs) > 0 {
		named, err := model.Query[models.WorkoutSet]().
			WhereIn("id", payloadSetIDs).LockForUpdate().Get(ctx)
		if err != nil {
			return false, nil, false, err
		}
		for _, row := range named {
			setsByID[row.ID] = row
		}
	}

	// Revalidate set ownership against the locked set: a set
	// moved in from a workout outside it needs a retry with that
	// workout locked first.
	for _, sStored := range setsByID {
		var owner uuid.UUID
		if sStored.WorkoutExerciseID == in.ID {
			owner = stored.WorkoutID
			if !exists {
				owner = exRow.WorkoutID
			}
		} else {
			wid, found, err := workoutOfExercise(ctx, sStored.WorkoutExerciseID)
			if err != nil {
				return false, nil, false, err
			}
			if !found {
				return false, nil, false, errOwnershipChanged
			}
			owner = wid
		}
		if !locked[owner] {
			return false, nil, false, errOwnershipChanged
		}
	}

	setOwnerBefore := func(sStored models.WorkoutSet) (uuid.UUID, bool, error) {
		if sStored.WorkoutExerciseID == in.ID {
			if exists {
				return stored.WorkoutID, true, nil
			}

			return uuid.UUID{}, false, nil
		}

		return workoutOfExercise(ctx, sStored.WorkoutExerciseID)
	}

	presentHere := map[uuid.UUID]bool{}
	for _, setIn := range in.Sets {
		presentHere[setIn.ID] = true
		sStored, sExists := setsByID[setIn.ID]
		sRow, sApplied, err := applySet(ctx, setIn, in.ID, sStored, sExists)
		if err != nil {
			return false, nil, false, err
		}
		setsByID[setIn.ID] = sRow
		changed = changed || sApplied
		if sApplied {
			if sExists {
				if before, found, err := setOwnerBefore(sStored); err != nil {
					return false, nil, false, err
				} else if found {
					affected[before] = true
				}
			}
			affected[exRow.WorkoutID] = true
		}
	}
	for _, sStored := range setsByID {
		if sStored.WorkoutExerciseID != in.ID || presentHere[sStored.ID] {
			continue
		}
		if in.ClientUpdatedAt.After(sStored.ClientUpdatedAt) {
			if err := tombstoneSetRow(ctx, &sStored, in.ClientUpdatedAt, now); err != nil {
				return false, nil, false, err
			}
			changed = true
			affected[exRow.WorkoutID] = true
			if exists {
				affected[stored.WorkoutID] = true
			}
		}
	}

	if changed {
		for _, ownerID := range sortedIDs(affected) {
			if err := bumpWorkout(ctx, ownerID); err != nil {
				return false, nil, false, err
			}
		}
	}

	return !exists && applied, sortedIDs(affected), changed, nil
}

// DeleteExercise soft-deletes the exercise slot, last-write-wins.
// Its sets are left as they are.
func (s *Service) DeleteExercise(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.WorkoutExercise, error) {
	var err error

	for attempt := 0; ; attempt++ {
		err = db.Transaction(ctx, func(ctx context.Context) error {
			var locked map[uuid.UUID]bool
			if prev, err := models.FindWithTrashed[models.WorkoutExercise](ctx, id); err == nil {
				if locked, err = lockWorkouts(ctx, prev.WorkoutID); err != nil {
					return err
				}
			}

			existing, err := lockExercise(ctx, id)
			if err != nil {
				if db.IsNotFound(err) {
					return ErrNotFound
				}

				return err
			}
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
			if err := tombstoneExerciseRow(ctx, &existing, mutation, now); err != nil {
				return err
			}

			return bumpWorkout(ctx, existing.WorkoutID)
		})
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.WorkoutExercise{}, err
		}

		break
	}

	return s.GetExercise(ctx, id)
}

// GetSet returns the workout set with the given id, including a
// soft-deleted row.
func (s *Service) GetSet(ctx context.Context, id uuid.UUID) (models.WorkoutSet, error) {
	row, err := models.FindWithTrashed[models.WorkoutSet](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.WorkoutSet{}, ErrNotFound
		}

		return models.WorkoutSet{}, err
	}

	return row, nil
}

// ListSets is the delta pull for workout sets.
func (s *Service) ListSets(ctx context.Context, updatedSince *time.Time) ([]models.WorkoutSet, error) {
	q := models.QueryWithTrashed[models.WorkoutSet]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.WorkoutSet{}
	}

	return rows, nil
}

// UpsertSet creates the set or replaces it in full, advancing the
// owning workout's updated_at when the row changes. The boolean
// reports creation.
func (s *Service) UpsertSet(ctx context.Context, in SetInput) (models.WorkoutSet, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	if err := requireExists[models.WorkoutExercise](ctx, in.WorkoutExerciseID); err != nil {
		if !db.IsNotFound(err) {
			return models.WorkoutSet{}, false, err
		}

		return models.WorkoutSet{}, false, &ValidationError{Fields: map[string][]string{
			"workout_exercise_id": {"The selected workout exercise id is invalid."},
		}}
	}

	var (
		row     models.WorkoutSet
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			// Parent workout(s) first, matching the aggregate
			// upsert's lock order.
			parentIDs := []uuid.UUID{}
			if wid, found, err := workoutOfExercise(ctx, in.WorkoutExerciseID); err != nil {
				return err
			} else if found {
				parentIDs = append(parentIDs, wid)
			}
			if prev, err := models.FindWithTrashed[models.WorkoutSet](ctx, in.ID); err == nil && prev.WorkoutExerciseID != in.WorkoutExerciseID {
				if wid, found, err := workoutOfExercise(ctx, prev.WorkoutExerciseID); err != nil {
					return err
				} else if found {
					parentIDs = append(parentIDs, wid)
				}
			}
			locked, err := lockWorkouts(ctx, parentIDs...)
			if err != nil {
				return err
			}

			stored, storedErr := lockSet(ctx, in.ID)
			exists := storedErr == nil
			if storedErr != nil && !db.IsNotFound(storedErr) {
				return storedErr
			}

			// Revalidate ownership after the set lock: an
			// exercise moved concurrently since the pre-lock
			// read leaves its workout outside the locked set.
			checkOwner := func(exerciseID uuid.UUID) error {
				wid, found, err := workoutOfExercise(ctx, exerciseID)
				if err != nil {
					return err
				}
				if !found || !locked[wid] {
					return errOwnershipChanged
				}

				return nil
			}
			if err := checkOwner(in.WorkoutExerciseID); err != nil {
				return err
			}
			if exists && stored.WorkoutExerciseID != in.WorkoutExerciseID {
				if err := checkOwner(stored.WorkoutExerciseID); err != nil {
					return err
				}
			}

			sRow, applied, err := applySet(ctx, in, in.WorkoutExerciseID, stored, exists)
			if err != nil {
				if db.IsUniqueViolation(err) && attempt == 0 {
					return errConcurrentInsert
				}

				return err
			}
			row = sRow
			created = !exists && applied
			if !applied {
				return nil
			}

			parents := map[uuid.UUID]bool{}
			if workoutID, found, err := workoutOfExercise(ctx, in.WorkoutExerciseID); err != nil {
				return err
			} else if found {
				parents[workoutID] = true
			}
			if exists && stored.WorkoutExerciseID != in.WorkoutExerciseID {
				if workoutID, found, err := workoutOfExercise(ctx, stored.WorkoutExerciseID); err != nil {
					return err
				} else if found {
					parents[workoutID] = true
				}
			}
			for parentID := range parents {
				if err := bumpWorkout(ctx, parentID); err != nil {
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
			return models.WorkoutSet{}, false, err
		}

		break
	}

	return row, created, nil
}

// DeleteSet soft-deletes the set, last-write-wins, advancing the
// owning workout's updated_at on a winning delete.
func (s *Service) DeleteSet(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.WorkoutSet, error) {
	var row models.WorkoutSet

	for attempt := 0; ; attempt++ {
		row = models.WorkoutSet{}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			var locked map[uuid.UUID]bool
			if prev, err := models.FindWithTrashed[models.WorkoutSet](ctx, id); err == nil {
				if wid, found, err := workoutOfExercise(ctx, prev.WorkoutExerciseID); err != nil {
					return err
				} else if found {
					if locked, err = lockWorkouts(ctx, wid); err != nil {
						return err
					}
				}
			}

			existing, err := lockSet(ctx, id)
			if err != nil {
				if db.IsNotFound(err) {
					return ErrNotFound
				}

				return err
			}
			row = existing

			workoutID, found, err := workoutOfExercise(ctx, existing.WorkoutExerciseID)
			if err != nil {
				return err
			}
			if !found || !locked[workoutID] {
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
			if err := tombstoneSetRow(ctx, &existing, mutation, now); err != nil {
				return err
			}
			row = existing

			return bumpWorkout(ctx, workoutID)
		})
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.WorkoutSet{}, err
		}

		break
	}

	return row, nil
}

// GetStep returns the endurance step with the given id, including
// a soft-deleted row.
func (s *Service) GetStep(ctx context.Context, id uuid.UUID) (models.EnduranceStep, error) {
	row, err := models.FindWithTrashed[models.EnduranceStep](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.EnduranceStep{}, ErrNotFound
		}

		return models.EnduranceStep{}, err
	}

	return row, nil
}

// ListSteps is the delta pull for endurance steps.
func (s *Service) ListSteps(ctx context.Context, updatedSince *time.Time) ([]models.EnduranceStep, error) {
	q := models.QueryWithTrashed[models.EnduranceStep]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.EnduranceStep{}
	}

	return rows, nil
}

// UpsertStep creates the step or replaces it in full, advancing
// the owning workout's updated_at when the row changes. The
// boolean reports creation. Guardrails run inside the transaction
// on the applied state (see guardrails.go); the returned
// violations are the warnings the committed plan carries.
func (s *Service) UpsertStep(ctx context.Context, in StepInput) (models.EnduranceStep, bool, []guardrails.Violation, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	if err := requireExists[models.Workout](ctx, in.WorkoutID); err != nil {
		if !db.IsNotFound(err) {
			return models.EnduranceStep{}, false, nil, err
		}

		return models.EnduranceStep{}, false, nil, &ValidationError{Fields: map[string][]string{
			"workout_id": {"The selected workout id is invalid."},
		}}
	}

	var (
		row      models.EnduranceStep
		created  bool
		warnings []guardrails.Violation
	)

	for attempt := 0; ; attempt++ {
		created = false
		warnings = nil
		row = models.EnduranceStep{}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := lockAllWorkouts(ctx); err != nil {
				return err
			}
			// Parent workout(s) first, matching the aggregate
			// upsert's lock order.
			parentIDs := []uuid.UUID{in.WorkoutID}
			if prev, err := models.FindWithTrashed[models.EnduranceStep](ctx, in.ID); err == nil && prev.WorkoutID != in.WorkoutID {
				parentIDs = append(parentIDs, prev.WorkoutID)
			}
			locked, err := lockWorkouts(ctx, parentIDs...)
			if err != nil {
				return err
			}

			stored, storedErr := lockStep(ctx, in.ID)
			exists := storedErr == nil
			if storedErr != nil && !db.IsNotFound(storedErr) {
				return storedErr
			}
			if exists && !locked[stored.WorkoutID] {
				return errOwnershipChanged
			}

			var priors []guardrails.Workout
			if exists {
				priorIDs := []uuid.UUID{in.WorkoutID}
				if stored.WorkoutID != in.WorkoutID {
					priorIDs = append(priorIDs, stored.WorkoutID)
				}
				priors, err = priorPhotos(ctx, priorIDs)
				if err != nil {
					return err
				}
			}

			sRow, applied, err := applyStep(ctx, in, stored, exists)
			if err != nil {
				if db.IsUniqueViolation(err) && attempt == 0 {
					return errConcurrentInsert
				}

				return err
			}
			row = sRow
			created = !exists && applied
			if !applied {
				return nil
			}

			if err := bumpWorkout(ctx, in.WorkoutID); err != nil {
				return err
			}
			owners := []uuid.UUID{in.WorkoutID}
			if exists && stored.WorkoutID != in.WorkoutID {
				if err := bumpWorkout(ctx, stored.WorkoutID); err != nil {
					return err
				}
				owners = append(owners, stored.WorkoutID)
			}

			warnings, err = s.checkWorkouts(ctx, owners, priors, in.OverrideReason)

			return err
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.EnduranceStep{}, false, nil, err
		}

		break
	}

	return row, created, warnings, nil
}

// DeleteStep soft-deletes the step, last-write-wins, advancing the
// owning workout's updated_at on a winning delete.
func (s *Service) DeleteStep(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.EnduranceStep, error) {
	var row models.EnduranceStep

	for attempt := 0; ; attempt++ {
		row = models.EnduranceStep{}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			var locked map[uuid.UUID]bool
			if prev, err := models.FindWithTrashed[models.EnduranceStep](ctx, id); err == nil {
				if locked, err = lockWorkouts(ctx, prev.WorkoutID); err != nil {
					return err
				}
			}

			existing, err := lockStep(ctx, id)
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
			if err := tombstoneStepRow(ctx, &existing, mutation, now); err != nil {
				return err
			}
			row = existing

			return bumpWorkout(ctx, existing.WorkoutID)
		})
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.EnduranceStep{}, err
		}

		break
	}

	return row, nil
}

// GetLeg returns the brick leg with the given id, including a
// soft-deleted row.
func (s *Service) GetLeg(ctx context.Context, id uuid.UUID) (models.BrickLeg, error) {
	row, err := models.FindWithTrashed[models.BrickLeg](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.BrickLeg{}, ErrNotFound
		}

		return models.BrickLeg{}, err
	}

	return row, nil
}

// ListLegs is the delta pull for brick legs.
func (s *Service) ListLegs(ctx context.Context, updatedSince *time.Time) ([]models.BrickLeg, error) {
	q := models.QueryWithTrashed[models.BrickLeg]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.BrickLeg{}
	}

	return rows, nil
}

// UpsertLeg creates the leg or replaces it in full, advancing the
// owning workout's updated_at when the row changes. The boolean
// reports creation.
func (s *Service) UpsertLeg(ctx context.Context, in LegInput) (models.BrickLeg, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	if err := requireExists[models.Workout](ctx, in.WorkoutID); err != nil {
		if !db.IsNotFound(err) {
			return models.BrickLeg{}, false, err
		}

		return models.BrickLeg{}, false, &ValidationError{Fields: map[string][]string{
			"workout_id": {"The selected workout id is invalid."},
		}}
	}

	var (
		row     models.BrickLeg
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			// Parent workout(s) first, matching the aggregate
			// upsert's lock order.
			parentIDs := []uuid.UUID{in.WorkoutID}
			if prev, err := models.FindWithTrashed[models.BrickLeg](ctx, in.ID); err == nil && prev.WorkoutID != in.WorkoutID {
				parentIDs = append(parentIDs, prev.WorkoutID)
			}
			locked, err := lockWorkouts(ctx, parentIDs...)
			if err != nil {
				return err
			}

			stored, storedErr := lockLeg(ctx, in.ID)
			exists := storedErr == nil
			if storedErr != nil && !db.IsNotFound(storedErr) {
				return storedErr
			}
			if exists && !locked[stored.WorkoutID] {
				return errOwnershipChanged
			}

			lRow, applied, err := applyLeg(ctx, in, stored, exists)
			if err != nil {
				if db.IsUniqueViolation(err) && attempt == 0 {
					return errConcurrentInsert
				}

				return err
			}
			row = lRow
			created = !exists && applied
			if !applied {
				return nil
			}

			// The same brick-sequence rules as the aggregate
			// upsert, on the destination workout's final live
			// legs: the parent must be a brick, leg 0 is bike
			// and leg 1 is run, one live leg per index.
			parent, err := lockWorkout(ctx, in.WorkoutID)
			if err != nil {
				return err
			}
			liveLegs, err := models.Query[models.BrickLeg]().
				WhereEq("workout_id", in.WorkoutID).Get(ctx)
			if err != nil {
				return err
			}
			if kind, message := brickLegProblem(liveLegs, parent.Discipline); message != "" {
				field := "leg_index"
				switch kind {
				case "parent":
					field = "workout_id"
				case "discipline":
					field = "discipline"
				}

				return &ValidationError{Fields: map[string][]string{field: {message}}}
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
			return models.BrickLeg{}, false, err
		}

		break
	}

	return row, created, nil
}

// DeleteLeg soft-deletes the leg, last-write-wins, advancing the
// owning workout's updated_at on a winning delete.
func (s *Service) DeleteLeg(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.BrickLeg, error) {
	var row models.BrickLeg

	for attempt := 0; ; attempt++ {
		row = models.BrickLeg{}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			var locked map[uuid.UUID]bool
			if prev, err := models.FindWithTrashed[models.BrickLeg](ctx, id); err == nil {
				if locked, err = lockWorkouts(ctx, prev.WorkoutID); err != nil {
					return err
				}
			}

			existing, err := lockLeg(ctx, id)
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
			if err := tombstoneLegRow(ctx, &existing, mutation, now); err != nil {
				return err
			}
			row = existing

			return bumpWorkout(ctx, existing.WorkoutID)
		})
		if errors.Is(err, errOwnershipChanged) && attempt < 3 {
			continue
		}
		if err != nil {
			return models.BrickLeg{}, err
		}

		break
	}

	return row, nil
}

// requireExists loads the row with the given id, tombstone
// included, returning a not-found error when it does not exist.
func requireExists[T any](ctx context.Context, id uuid.UUID) error {
	_, err := models.FindWithTrashed[T](ctx, id)

	return err
}
