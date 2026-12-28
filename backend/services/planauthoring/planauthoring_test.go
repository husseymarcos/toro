package planauthoring_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services"
	"app/services/guardrails"
	"app/services/planauthoring"
	"app/services/trainingblocks"
	workoutsvc "app/services/workouts"
	"app/tests"
)

// Service tests for the planauthoring deep module, against the
// in-memory SQLite database the feature harness builds. They
// exercise the module directly (no HTTP/MCP transport) for the
// behaviors adapters used to implement privately and divergently:
// atomic whole-block rollback, override audit notes, partial
// patch merging, and canonical structural validation.

var (
	testTS  = time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	testTS2 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
)

func mustUUID(t *testing.T, seed int) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(fmt.Sprintf("00000000-0000-4000-8000-%012d", seed))
	if err != nil {
		t.Fatalf("parse seed %d: %v", seed, err)
	}

	return id
}

func int64Ptr(v int64) *int64 { return &v }

func strPtr(v string) *string { return &v }

func datePtr(year int, month time.Month, day int) *date.Date {
	d := date.Date{Year: year, Month: month, Day: day}

	return &d
}

func seedExercise(t *testing.T, ctx context.Context, id uuid.UUID, name, muscle string) {
	t.Helper()

	row := models.Exercise{
		ID:              id,
		Name:            name,
		PrimaryMuscle:   muscle,
		ClientUpdatedAt: testTS,
	}
	if err := model.Create(ctx, &row); err != nil {
		t.Fatalf("seed exercise %s: %v", name, err)
	}
}

// runInput builds one planned run with a single steady distance
// step of km kilometres on the given date.
func runInput(id, stepID uuid.UUID, scheduled *date.Date, km float64, ts time.Time) workoutsvc.WorkoutInput {
	return workoutsvc.WorkoutInput{
		ID:              id,
		Discipline:      models.DisciplineRun,
		Title:           "Long Run",
		ScheduledDate:   scheduled,
		Status:          models.WorkoutStatusPlanned,
		ClientUpdatedAt: ts,
		Steps: []workoutsvc.StepInput{{
			ID:              stepID,
			WorkoutID:       id,
			StepIndex:       0,
			StepType:        models.StepTypeSteady,
			TargetType:      models.TargetTypeDistance,
			TargetValue:     km * 1000,
			PaceMinSecKm:    int64Ptr(360),
			PaceMaxSecKm:    int64Ptr(420),
			ClientUpdatedAt: ts,
		}},
		Exercises: []workoutsvc.ExerciseInput{},
		Legs:      []workoutsvc.LegInput{},
	}
}

func rampBlockSave(blockID, run1ID, step1ID, run2ID, step2ID uuid.UUID, override string) planauthoring.BlockSave {
	return planauthoring.BlockSave{
		Block: trainingblocks.Input{
			ID:              blockID,
			Name:            "Ramp Block",
			StartDate:       datePtr(2026, time.January, 5),
			EndDate:         datePtr(2026, time.January, 18),
			Status:          models.TrainingBlockStatusPlanned,
			ClientUpdatedAt: testTS,
		},
		Workouts: []workoutsvc.WorkoutInput{
			runInput(run1ID, step1ID, datePtr(2026, time.January, 7), 10, testTS),
			runInput(run2ID, step2ID, datePtr(2026, time.January, 14), 20, testTS),
		},
		OverrideReason: override,
	}
}

// TestValidateWorkoutAggregateStructuralErrors proves the
// canonical validator catches every cross-field structural class
// in one pass, under caller-rooted field paths.
func TestValidateWorkoutAggregateStructuralErrors(t *testing.T) {
	workoutID := mustUUID(t, 101)
	otherID := mustUUID(t, 102)
	slotID := mustUUID(t, 103)
	exerciseID := mustUUID(t, 104)
	setID := mustUUID(t, 105)
	stepID := mustUUID(t, 106)
	legID := mustUUID(t, 107)

	in := workoutsvc.WorkoutInput{
		ID:         workoutID,
		Discipline: models.DisciplineBrick,
		Title:      "Brick",
		Status:     models.WorkoutStatusPlanned,
		Exercises: []workoutsvc.ExerciseInput{{
			ID:           slotID,
			WorkoutID:    otherID,
			ExerciseID:   exerciseID,
			OrderIndex:   0,
			TargetRepMin: int64Ptr(10),
			TargetRepMax: int64Ptr(5),
			Sets: []workoutsvc.SetInput{
				{ID: setID, WorkoutExerciseID: slotID, SetIndex: 0, SetType: models.SetTypeWorking},
				{ID: setID, WorkoutExerciseID: slotID, SetIndex: 1, SetType: models.SetTypeWorking},
			},
		}},
		Steps: []workoutsvc.StepInput{{
			ID:           stepID,
			WorkoutID:    workoutID,
			StepIndex:    0,
			StepType:     models.StepTypeSteady,
			TargetType:   models.TargetTypeDistance,
			TargetValue:  1000,
			PaceMinSecKm: int64Ptr(400),
			PaceMaxSecKm: int64Ptr(300),
		}},
		Legs: []workoutsvc.LegInput{{
			ID:         legID,
			WorkoutID:  workoutID,
			LegIndex:   0,
			Discipline: models.DisciplineRun,
		}},
	}

	fields := planauthoring.ValidateWorkoutAggregate(in, "")
	for _, key := range []string{
		"workout_exercises.0.workout_id",
		"workout_exercises.0.target_rep_max",
		"workout_exercises.0.workout_sets.1.id",
		"endurance_steps.0.pace_max_sec_km",
		"brick_legs.0.discipline",
	} {
		if len(fields[key]) == 0 {
			t.Errorf("fields = %v, want an error for %q", fields, key)
		}
	}

	clean := runInput(workoutID, stepID, datePtr(2026, time.January, 7), 10, testTS)
	if got := planauthoring.ValidateWorkoutAggregate(clean, ""); len(got) != 0 {
		t.Errorf("clean aggregate fields = %v, want none", got)
	}
}

// TestSaveBlockRollsBackAtomicallyOnGuardrailError: a +100% ramp
// in week 2 blocks the save at the final whole-block pass —
// after the block and first workout were written inside the
// transaction — and the rollback persists nothing.
func TestSaveBlockRollsBackAtomicallyOnGuardrailError(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	svc := services.From(ctx)

	blockID := mustUUID(t, 201)
	run1ID, step1ID := mustUUID(t, 202), mustUUID(t, 203)
	run2ID, step2ID := mustUUID(t, 204), mustUUID(t, 205)

	_, err := svc.PlanAuthoring.SaveBlock(ctx, rampBlockSave(blockID, run1ID, step1ID, run2ID, step2ID, ""))
	if err == nil {
		t.Fatal("SaveBlock with a ramp violation succeeded, want guardrails.Error")
	}
	var guardErr *guardrails.Error
	if !errors.As(err, &guardErr) {
		t.Fatalf("SaveBlock error = %T %v, want *guardrails.Error", err, err)
	}
	if len(guardErr.Violations) != 1 || guardErr.Violations[0].Rule != guardrails.RuleWeeklyRamp {
		t.Fatalf("violations = %+v, want one weekly_running_ramp", guardErr.Violations)
	}

	if _, err := svc.TrainingBlocks.Get(ctx, blockID); !errors.Is(err, trainingblocks.ErrNotFound) {
		t.Errorf("block after rollback: err = %v, want ErrNotFound (nothing persisted)", err)
	}
	for _, id := range []uuid.UUID{run1ID, run2ID} {
		if _, err := svc.Workouts.Get(ctx, id); !errors.Is(err, workoutsvc.ErrNotFound) {
			t.Errorf("workout %s after rollback: err = %v, want ErrNotFound", id, err)
		}
	}
}

// TestSaveBlockOverrideRecordsAuditNote: the same violating plan
// saves with an override reason, and the reason lands in every
// written workout's notes (the drift fix: the web editor save
// previously omitted this audit line).
func TestSaveBlockOverrideRecordsAuditNote(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	svc := services.From(ctx)

	blockID := mustUUID(t, 211)
	run1ID, step1ID := mustUUID(t, 212), mustUUID(t, 213)
	run2ID, step2ID := mustUUID(t, 214), mustUUID(t, 215)

	result, err := svc.PlanAuthoring.SaveBlock(ctx, rampBlockSave(blockID, run1ID, step1ID, run2ID, step2ID, "planned peak week"))
	if err != nil {
		t.Fatalf("SaveBlock with override: %v", err)
	}
	if !result.Created {
		t.Error("result.Created = false, want true for a new block")
	}
	if len(result.SavedIDs) != 2 {
		t.Fatalf("SavedIDs = %v, want both workout ids", result.SavedIDs)
	}

	row, err := svc.Workouts.Get(ctx, run2ID)
	if err != nil {
		t.Fatalf("get overridden workout: %v", err)
	}
	if row.Notes == nil || !strings.Contains(*row.Notes, "Guardrail override: planned peak week") {
		t.Errorf("workout notes = %v, want the recorded override audit line", row.Notes)
	}
}

// TestSaveBlockReferenceFailureRollsBack: a workout naming a
// library exercise that does not exist fails the whole save with
// a workouts.{i}. field path, and the block is not created.
func TestSaveBlockReferenceFailureRollsBack(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	svc := services.From(ctx)

	blockID := mustUUID(t, 221)
	liftID := mustUUID(t, 222)
	slotID := mustUUID(t, 223)
	unknownExerciseID := mustUUID(t, 999)

	lift := workoutsvc.WorkoutInput{
		ID:              liftID,
		Discipline:      models.DisciplineLift,
		Title:           "Push",
		ScheduledDate:   datePtr(2026, time.January, 5),
		Status:          models.WorkoutStatusPlanned,
		ClientUpdatedAt: testTS,
		Exercises: []workoutsvc.ExerciseInput{{
			ID:              slotID,
			WorkoutID:       liftID,
			ExerciseID:      unknownExerciseID,
			OrderIndex:      0,
			TargetSets:      int64Ptr(3),
			ClientUpdatedAt: testTS,
			Sets:            []workoutsvc.SetInput{},
		}},
		Steps: []workoutsvc.StepInput{},
		Legs:  []workoutsvc.LegInput{},
	}

	_, err := svc.PlanAuthoring.SaveBlock(ctx, planauthoring.BlockSave{
		Block: trainingblocks.Input{
			ID:              blockID,
			Name:            "Bad Ref Block",
			Status:          models.TrainingBlockStatusPlanned,
			ClientUpdatedAt: testTS,
		},
		Workouts: []workoutsvc.WorkoutInput{lift},
	})
	if err == nil {
		t.Fatal("SaveBlock with a dangling exercise succeeded, want ValidationError")
	}
	var valErr *planauthoring.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("SaveBlock error = %T %v, want *planauthoring.ValidationError", err, err)
	}
	if len(valErr.Fields["workouts.0.workout_exercises.0.exercise_id"]) == 0 {
		t.Errorf("fields = %v, want workouts.0.workout_exercises.0.exercise_id", valErr.Fields)
	}
	if _, err := svc.TrainingBlocks.Get(ctx, blockID); !errors.Is(err, trainingblocks.ErrNotFound) {
		t.Errorf("block after reference failure: err = %v, want ErrNotFound", err)
	}
}

// TestPatchWorkoutMergesPartially: a one-field patch (the
// scheduled date) keeps the stored steps and notes; an explicit
// empty steps array clears them; a new workout without a title
// is a typed validation error.
func TestPatchWorkoutMergesPartially(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	svc := services.From(ctx)

	workoutID := mustUUID(t, 231)
	stepID := mustUUID(t, 232)
	in := runInput(workoutID, stepID, datePtr(2026, time.January, 7), 10, testTS)
	in.Notes = strPtr("long run")
	if _, _, _, err := svc.PlanAuthoring.UpsertWorkout(ctx, in); err != nil {
		t.Fatalf("seed workout: %v", err)
	}

	newDate := datePtr(2026, time.January, 8)
	patch := planauthoring.WorkoutPatch{
		ID:            workoutID,
		ScheduledDate: &newDate,
		Now:           testTS2,
	}
	row, created, _, err := svc.PlanAuthoring.PatchWorkout(ctx, patch)
	if err != nil {
		t.Fatalf("patch reschedule: %v", err)
	}
	if created {
		t.Error("patch created = true, want false for an existing workout")
	}
	if row.ScheduledDate == nil || row.ScheduledDate.String() != "2026-01-08" {
		t.Errorf("scheduled_date = %v, want 2026-01-08", row.ScheduledDate)
	}
	if len(row.Steps) != 1 || row.Steps[0].TargetValue != 10000 {
		t.Errorf("steps after patch = %+v, want the stored 10 km step preserved", row.Steps)
	}
	if row.Notes == nil || *row.Notes != "long run" {
		t.Errorf("notes after patch = %v, want stored notes preserved", row.Notes)
	}

	emptySteps := []planauthoring.StepPatch{}
	row, _, _, err = svc.PlanAuthoring.PatchWorkout(ctx, planauthoring.WorkoutPatch{
		ID:    workoutID,
		Steps: &emptySteps,
		Now:   testTS2.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("patch clear steps: %v", err)
	}
	if len(row.Steps) != 0 {
		t.Errorf("steps after empty-array patch = %d, want 0 (cleared)", len(row.Steps))
	}

	_, _, _, err = svc.PlanAuthoring.PatchWorkout(ctx, planauthoring.WorkoutPatch{
		ID:         mustUUID(t, 233),
		Discipline: strPtr(models.DisciplineRun),
		Now:        testTS2,
	})
	var valErr *planauthoring.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("new-workout patch error = %T %v, want *planauthoring.ValidationError", err, err)
	}
	if len(valErr.Fields["workout.title"]) == 0 {
		t.Errorf("fields = %v, want workout.title for a new workout", valErr.Fields)
	}
}

// TestSaveBlockSurfacesWarningsOnce: a heavy lower-body lift the
// day before a hard interval run saves with one deduped advisory
// warning from the single whole-block pass.
func TestSaveBlockSurfacesWarningsOnce(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	svc := services.From(ctx)

	squatID := mustUUID(t, 241)
	seedExercise(t, ctx, squatID, "Back Squat", "Quadriceps")

	blockID := mustUUID(t, 242)
	liftID := mustUUID(t, 243)
	slotID := mustUUID(t, 244)
	runID := mustUUID(t, 245)
	stepID := mustUUID(t, 246)

	lift := workoutsvc.WorkoutInput{
		ID:              liftID,
		Discipline:      models.DisciplineLift,
		Title:           "Legs",
		ScheduledDate:   datePtr(2026, time.January, 5),
		Status:          models.WorkoutStatusPlanned,
		ClientUpdatedAt: testTS,
		Exercises: []workoutsvc.ExerciseInput{{
			ID:              slotID,
			WorkoutID:       liftID,
			ExerciseID:      squatID,
			OrderIndex:      0,
			TargetSets:      int64Ptr(3),
			ClientUpdatedAt: testTS,
			Sets:            []workoutsvc.SetInput{},
		}},
		Steps: []workoutsvc.StepInput{},
		Legs:  []workoutsvc.LegInput{},
	}
	run := workoutsvc.WorkoutInput{
		ID:              runID,
		Discipline:      models.DisciplineRun,
		Title:           "Intervals",
		ScheduledDate:   datePtr(2026, time.January, 6),
		Status:          models.WorkoutStatusPlanned,
		ClientUpdatedAt: testTS,
		Steps: []workoutsvc.StepInput{{
			ID:              stepID,
			WorkoutID:       runID,
			StepIndex:       0,
			StepType:        models.StepTypeInterval,
			TargetType:      models.TargetTypeTime,
			TargetValue:     60,
			ClientUpdatedAt: testTS,
		}},
		Exercises: []workoutsvc.ExerciseInput{},
		Legs:      []workoutsvc.LegInput{},
	}

	result, err := svc.PlanAuthoring.SaveBlock(ctx, planauthoring.BlockSave{
		Block: trainingblocks.Input{
			ID:              blockID,
			Name:            "Hybrid Week",
			StartDate:       datePtr(2026, time.January, 5),
			EndDate:         datePtr(2026, time.January, 11),
			Status:          models.TrainingBlockStatusPlanned,
			ClientUpdatedAt: testTS,
		},
		Workouts: []workoutsvc.WorkoutInput{lift, run},
	})
	if err != nil {
		t.Fatalf("SaveBlock: %v", err)
	}
	if len(result.Warnings) != 1 || result.Warnings[0].Rule != guardrails.RuleLowerBodyHardRun {
		t.Fatalf("warnings = %+v, want one lower_body_hard_run warning", result.Warnings)
	}
}
