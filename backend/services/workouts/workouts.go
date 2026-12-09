// Package workouts is the workout domain service behind the REST
// endpoints for workouts and their nested children (workout
// exercises with their sets, and endurance steps). It owns the
// ADR-0001 offline-sync rules in one place: client-generated UUIDs,
// last-write-wins on client_updated_at per row, soft-delete
// tombstones, and updated_since delta pulls. A workout upsert
// reconciles the parent and every embedded child independently on
// its own client_updated_at, applies atomically in one transaction,
// and advances the parent workout's updated_at whenever any child
// changes, so workout delta pulls never miss child edits.
package workouts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services/guardrails"
)

// ErrNotFound means no row exists with the given id.
var ErrNotFound = errors.New("workouts: no row with that id")

// ValidationError carries per-field messages for references that
// point at rows which do not exist (a missing training block, shoe,
// library exercise, workout, or workout exercise). The handler
// renders it as the contract's 400 validation_failed body.
type ValidationError struct {
	Fields map[string][]string
}

func (e *ValidationError) Error() string {
	return "workouts: validation failed"
}

// Service persists workouts and their children. It carries the
// guardrails options every plan write is checked against.
type Service struct {
	guardrails guardrails.Options
}

// New builds the workout service.
func New(opts guardrails.Options) *Service {
	return &Service{guardrails: opts}
}

// SetInput is one workout set as written by a sync upsert.
type SetInput struct {
	ID                uuid.UUID
	WorkoutExerciseID uuid.UUID
	SetIndex          int64
	SetType           string
	WeightKg          *float64
	Reps              *int64
	RIR               *float64
	CompletedAt       *time.Time
	ClientUpdatedAt   time.Time
}

// ExerciseInput is one workout exercise slot with its sets.
type ExerciseInput struct {
	ID              uuid.UUID
	WorkoutID       uuid.UUID
	ExerciseID      uuid.UUID
	OrderIndex      int64
	SupersetGroup   *string
	TargetSets      *int64
	TargetRepMin    *int64
	TargetRepMax    *int64
	TargetRIR       *float64
	RestSec         *int64
	ClientUpdatedAt time.Time
	Sets            []SetInput
	// OverrideReason suppresses guardrail errors for standalone
	// writes; nested aggregate writes use WorkoutInput's instead.
	OverrideReason string
}

// StepInput is one endurance step as written by a sync upsert.
type StepInput struct {
	ID              uuid.UUID
	WorkoutID       uuid.UUID
	StepIndex       int64
	StepType        string
	TargetType      string
	TargetValue     float64
	PaceMinSecKm    *int64
	PaceMaxSecKm    *int64
	HRZone          *string
	ClientUpdatedAt time.Time
	// OverrideReason suppresses guardrail errors for standalone
	// writes; nested aggregate writes use WorkoutInput's instead.
	OverrideReason string
}

// LegInput is one brick leg as written by a sync upsert.
type LegInput struct {
	ID                uuid.UUID
	WorkoutID         uuid.UUID
	LegIndex          int64
	Discipline        string
	TransitionTimeSec *int64
	ClientUpdatedAt   time.Time
}

// WorkoutInput is a full workout aggregate as written by one sync
// upsert: the parent row, its exercise slots with sets, its
// endurance steps, and (for brick workouts) its brick legs. Legs
// reconcile only when LegsPresent: the contract keeps brick_legs
// optional on input so pre-triathlon clients that omit it leave
// stored legs untouched, while a present array (possibly empty)
// reconciles exactly like steps.
type WorkoutInput struct {
	ID             uuid.UUID
	BlockID        *uuid.UUID
	Discipline     string
	Title          string
	ScheduledDate  *date.Date
	Status         string
	StartedAt      *time.Time
	EndedAt        *time.Time
	DurationSec    *int64
	RPE            *float64
	Notes          *string
	FuelingNotes   *string
	ExternalSource *string
	ExternalID     *string
	ShoeID         *uuid.UUID

	SwimPoolLengthM      *float64
	SwimEnvironment      *string
	SwimPaceSecPer100m   *float64
	BikeAvgPowerW        *float64
	BikeNormalizedPowerW *float64
	BikeAvgCadenceRpm    *float64
	BikeEnvironment      *string
	BikeTSS              *float64

	ClientUpdatedAt time.Time
	Exercises       []ExerciseInput
	Steps           []StepInput
	Legs            []LegInput
	LegsPresent     bool
	// OverrideReason, when non-empty, allows a write that would
	// otherwise be blocked by guardrail errors.
	OverrideReason string
}

// ListFilters narrows a List call. UpdatedSince turns the call into
// an ADR-0001 delta pull (tombstones included). From, To, and
// Discipline filter on scheduled_date and discipline; a listing
// filtered that way without UpdatedSince covers live rows only, so
// a calendar never shows deleted workouts.
type ListFilters struct {
	UpdatedSince *time.Time
	From         *date.Date
	To           *date.Date
	Discipline   *string
}

// List returns workouts ordered by updated_at, then id, each with
// its live exercises (with live sets) and live steps loaded.
func (s *Service) List(ctx context.Context, filters ListFilters) ([]models.Workout, error) {
	q := models.QueryWithTrashed[models.Workout]()
	if filters.UpdatedSince != nil {
		q = q.WhereGe("updated_at", *filters.UpdatedSince)
	} else if filters.From != nil || filters.To != nil || filters.Discipline != nil {
		q = q.Scope(models.Alive[models.Workout])
	}
	if filters.From != nil {
		q = q.WhereGe("scheduled_date", *filters.From)
	}
	if filters.To != nil {
		q = q.WhereLe("scheduled_date", *filters.To)
	}
	if filters.Discipline != nil {
		q = q.WhereEq("discipline", *filters.Discipline)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").
		With("workout_exercises.workout_sets", "steps", "brick_legs").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.Workout{}
	}

	return rows, nil
}

// Get returns the workout with the given id, including a
// soft-deleted row, with its live children loaded.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.Workout, error) {
	row, err := models.FindWithTrashed[models.Workout](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.Workout{}, ErrNotFound
		}

		return models.Workout{}, err
	}
	if err := loadWorkoutChildren(ctx, &row); err != nil {
		return models.Workout{}, err
	}

	return row, nil
}

// loadWorkoutChildren eager-loads a workout's live exercises with
// their live sets, its live steps, and its live brick legs, in
// position order.
func loadWorkoutChildren(ctx context.Context, row *models.Workout) error {
	return model.Load(ctx, row, "workout_exercises.workout_sets", "steps", "brick_legs")
}

// errConcurrentInsert marks a lost insert race: another transaction
// created the row first, so the attempt rolls back and retries
// once against the winner.
var errConcurrentInsert = errors.New("workouts: concurrent insert won the row")

func lockWorkout(ctx context.Context, id uuid.UUID) (models.Workout, error) {
	return model.Query[models.Workout]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

func lockExercise(ctx context.Context, id uuid.UUID) (models.WorkoutExercise, error) {
	return model.Query[models.WorkoutExercise]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

func lockSet(ctx context.Context, id uuid.UUID) (models.WorkoutSet, error) {
	return model.Query[models.WorkoutSet]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

func lockStep(ctx context.Context, id uuid.UUID) (models.EnduranceStep, error) {
	return model.Query[models.EnduranceStep]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

func lockLeg(ctx context.Context, id uuid.UUID) (models.BrickLeg, error) {
	return model.Query[models.BrickLeg]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// normalizeTime truncates t to the connection's timestamp precision,
// so a replayed client_updated_at compares equal to its stored form.
func normalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}

func normalizeWorkoutInput(ctx context.Context, in *WorkoutInput) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)
	for i := range in.Exercises {
		in.Exercises[i].ClientUpdatedAt = normalizeTime(ctx, in.Exercises[i].ClientUpdatedAt)
		for j := range in.Exercises[i].Sets {
			in.Exercises[i].Sets[j].ClientUpdatedAt = normalizeTime(ctx, in.Exercises[i].Sets[j].ClientUpdatedAt)
		}
	}
	for i := range in.Steps {
		in.Steps[i].ClientUpdatedAt = normalizeTime(ctx, in.Steps[i].ClientUpdatedAt)
	}
	for i := range in.Legs {
		in.Legs[i].ClientUpdatedAt = normalizeTime(ctx, in.Legs[i].ClientUpdatedAt)
	}
}

// tombstoneState computes the (client_updated_at, deleted_at) pair
// for a winning soft delete: the mutation time always advances the
// client write time, and deleted_at is set only on the first delete.
func tombstoneState(deletedAt *time.Time, mutation, now time.Time) (time.Time, *time.Time) {
	if deletedAt != nil {
		return mutation, deletedAt
	}

	return mutation, &now
}

// bumpWorkout advances a workout's server updated_at without
// touching any other column, so child-only changes reach workout
// delta pulls and a concurrent parent edit can never be clobbered
// by a stale snapshot. A missing workout matches no rows and is
// not an error.
func bumpWorkout(ctx context.Context, id uuid.UUID) error {
	_, err := model.Query[models.Workout]().WhereEq("id", id).
		Update(ctx, db.Values{"updated_at": normalizeTime(ctx, date.Now(ctx))})

	return err
}

// errOwnershipChanged marks a write whose affected-workout set
// changed after the pre-lock ownership read: a concurrent write
// moved a child between the read and the child locks. The caller
// rolls back and retries the whole transaction so every affected
// workout is locked, in shared id order, before any child row.
var errOwnershipChanged = errors.New("workouts: ownership changed; retry")

// lockWorkouts locks the given workout rows in id order, before
// any child row is locked, and returns the locked set. Every
// write path (aggregate and standalone) locks parents before
// children in this shared order so overlapping sync writes
// cannot deadlock on PostgreSQL. Missing workouts are skipped;
// callers validate references separately.
func lockWorkouts(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]bool, error) {
	seen := map[uuid.UUID]bool{}
	ordered := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			ordered = append(ordered, id)
		}
	}
	slices.SortFunc(ordered, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})

	locked := map[uuid.UUID]bool{}
	for _, id := range ordered {
		if _, err := lockWorkout(ctx, id); err != nil {
			if db.IsNotFound(err) {
				continue
			}

			return nil, err
		}
		locked[id] = true
	}

	return locked, nil
}

// workoutOfExercise resolves the workout owning a workout exercise.
func workoutOfExercise(ctx context.Context, exerciseID uuid.UUID) (uuid.UUID, bool, error) {
	row, err := models.FindWithTrashed[models.WorkoutExercise](ctx, exerciseID)
	if err != nil {
		if db.IsNotFound(err) {
			return uuid.UUID{}, false, nil
		}

		return uuid.UUID{}, false, err
	}

	return row.WorkoutID, true, nil
}
