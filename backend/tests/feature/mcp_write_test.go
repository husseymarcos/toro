package feature_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"uuid"
)

// Integration tests for the #50 MCP coach write tools
// (create_training_block, upsert_planned_workout,
// suggest_progression). Each test boots the real HTTP server,
// drives the tools over the MCP client, and verifies stored
// state through REST reads, so the MCP surface is proven
// against the shared services rather than its own say-so.

// Mirror shapes of the write tools' structured output (the
// server-side types are unexported in routes).
type mcpWriteViolation struct {
	Rule       string   `json:"rule"`
	Severity   string   `json:"severity"`
	Message    string   `json:"message"`
	WorkoutIDs []string `json:"workout_ids"`
}

type mcpWriteBlock struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Goal            *string `json:"goal"`
	DisciplineFocus *string `json:"discipline_focus"`
	StartDate       *string `json:"start_date"`
	EndDate         *string `json:"end_date"`
	Status          string  `json:"status"`
}

type mcpWriteSet struct {
	ID string `json:"id"`
}

type mcpWriteExercise struct {
	ID          string        `json:"id"`
	ExerciseID  string        `json:"exercise_id"`
	TargetSets  *int64        `json:"target_sets"`
	WorkoutSets []mcpWriteSet `json:"workout_sets"`
}

type mcpWriteStep struct {
	ID          string  `json:"id"`
	TargetValue float64 `json:"target_value"`
}

type mcpWriteWorkout struct {
	ID               string             `json:"id"`
	BlockID          *string            `json:"block_id"`
	Discipline       string             `json:"discipline"`
	Title            string             `json:"title"`
	ScheduledDate    *string            `json:"scheduled_date"`
	Status           string             `json:"status"`
	Notes            *string            `json:"notes"`
	WorkoutExercises []mcpWriteExercise `json:"workout_exercises"`
	EnduranceSteps   []mcpWriteStep     `json:"endurance_steps"`
}

type mcpCreateBlockOut struct {
	Block             mcpWriteBlock       `json:"block"`
	Workouts          []mcpWriteWorkout   `json:"workouts"`
	Created           bool                `json:"created"`
	GuardrailWarnings []mcpWriteViolation `json:"guardrail_warnings"`
}

type mcpUpsertWorkoutOut struct {
	Workout           mcpWriteWorkout     `json:"workout"`
	Created           bool                `json:"created"`
	GuardrailWarnings []mcpWriteViolation `json:"guardrail_warnings"`
}

type mcpSuggestOut struct {
	ExerciseID        string   `json:"exercise_id"`
	ExerciseName      string   `json:"exercise_name"`
	CurrentWeightKg   *float64 `json:"current_weight_kg"`
	SuggestedWeightKg *float64 `json:"suggested_weight_kg"`
	SuggestedRepMin   int64    `json:"suggested_rep_min"`
	SuggestedRepMax   int64    `json:"suggested_rep_max"`
	SuggestedRIR      float64  `json:"suggested_rir"`
	Rationale         string   `json:"rationale"`
	HasHistory        bool     `json:"has_history"`
}

func mcpWriteMondayAfter(monday string, days int) string {
	parsed, err := time.Parse("2006-01-02", monday)
	if err != nil {
		panic(err)
	}

	return parsed.AddDate(0, 0, days).Format("2006-01-02")
}

func mcpWriteRESTGet(t *testing.T, baseURL, token, path string) (int, []byte) {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, baseURL+path, nil)
	if err != nil {
		t.Fatalf("new GET %s: %v", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read GET %s body: %v", path, err)
	}

	return resp.StatusCode, body
}

func mcpWriteCallOK(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()

	result := callMCPTool(t, ctx, session, name, arguments)
	if result.IsError {
		t.Fatalf("%s returned a tool error: %s", name, mcpToolErrorText(t, result))
	}

	return result
}

// mcpWriteRunWorkout is an MCP planned-run payload: one steady
// distance step, no nested parent ids or indexes (the tool
// defaults them), and no client_updated_at (receipt time).
func mcpWriteRunWorkout(workoutID, stepID uuid.UUID, scheduled string, km float64) map[string]any {
	return map[string]any{
		"id":             workoutID.String(),
		"discipline":     "run",
		"title":          "MCP Write Run",
		"scheduled_date": scheduled,
		"status":         "planned",
		"endurance_steps": []map[string]any{{
			"id":              stepID.String(),
			"step_type":       "steady",
			"target_type":     "distance",
			"target_value":    km * 1000,
			"pace_min_sec_km": 400,
			"pace_max_sec_km": 420,
		}},
	}
}

// mcpWriteLiftWorkout is an MCP planned-lift payload with one
// slot carrying planned targets and no sets yet.
func mcpWriteLiftWorkout(workoutID, slotID, exerciseID uuid.UUID, scheduled string) map[string]any {
	return map[string]any{
		"id":             workoutID.String(),
		"discipline":     "lift",
		"title":          "MCP Write Lift",
		"scheduled_date": scheduled,
		"status":         "planned",
		"workout_exercises": []map[string]any{{
			"id":          slotID.String(),
			"exercise_id": exerciseID.String(),
			"target_sets": 3,
		}},
	}
}

// TestMCPCreateTrainingBlockValidCreatesBlockAndWorkouts is the
// happy path: a two-week block (10 km then 11 km, exactly the
// default +10% ramp) lands whole, and both REST surfaces agree
// the block and its workouts exist with the block linked.
func TestMCPCreateTrainingBlockValidCreatesBlockAndWorkouts(t *testing.T) {
	ctx, cancel, baseURL, token, _, session := mcpReadSession(t)
	defer cancel()

	blockID := uuid.New()
	run1ID, step1ID := uuid.New(), uuid.New()
	run2ID, step2ID := uuid.New(), uuid.New()
	week1 := mcpReadMonday(0)
	week2 := mcpWriteMondayAfter(week1, 7)

	result := mcpWriteCallOK(t, ctx, session, "create_training_block", map[string]any{
		"spec": map[string]any{
			"id":               blockID.String(),
			"name":             "MCP Write Block",
			"goal":             "Base building",
			"discipline_focus": "run",
			"start_date":       week1,
			"end_date":         mcpWriteMondayAfter(week2, 6),
			"status":           "active",
			"workouts": []map[string]any{
				mcpWriteRunWorkout(run1ID, step1ID, week1, 10),
				mcpWriteRunWorkout(run2ID, step2ID, week2, 11),
			},
		},
	})
	out := decodeMCPResult[mcpCreateBlockOut](t, result)
	if !out.Created {
		t.Error("created = false, want true for a newly created block")
	}
	if out.Block.ID != blockID.String() || out.Block.Name != "MCP Write Block" || out.Block.Status != "active" {
		t.Errorf("block = %+v, want the spec block %s", out.Block, blockID)
	}
	if len(out.GuardrailWarnings) != 0 {
		t.Errorf("guardrail_warnings = %v, want none for a +10 percent ramp", out.GuardrailWarnings)
	}
	if len(out.Workouts) != 2 {
		t.Fatalf("workouts = %d, want 2", len(out.Workouts))
	}
	for i, want := range []struct {
		id, stepID, scheduled string
		km                    float64
	}{
		{run1ID.String(), step1ID.String(), week1, 10000},
		{run2ID.String(), step2ID.String(), week2, 11000},
	} {
		got := out.Workouts[i]
		if got.ID != want.id {
			t.Errorf("workouts[%d].id = %s, want %s", i, got.ID, want.id)
		}
		if got.BlockID == nil || *got.BlockID != blockID.String() {
			t.Errorf("workouts[%d].block_id = %v, want the spec block %s (defaulted)", i, got.BlockID, blockID)
		}
		if got.ScheduledDate == nil || *got.ScheduledDate != want.scheduled {
			t.Errorf("workouts[%d].scheduled_date = %v, want %s", i, got.ScheduledDate, want.scheduled)
		}
		if len(got.EnduranceSteps) != 1 || got.EnduranceSteps[0].ID != want.stepID || got.EnduranceSteps[0].TargetValue != want.km {
			t.Errorf("workouts[%d].endurance_steps = %+v, want one %v m step %s", i, got.EnduranceSteps, want.km, want.stepID)
		}
	}

	if status, _ := mcpWriteRESTGet(t, baseURL, token, "/api/training-blocks/"+blockID.String()); status != http.StatusOK {
		t.Errorf("REST GET block status = %d, want 200 (block created)", status)
	}
	for _, tc := range []struct{ id, scheduled string }{{run1ID.String(), week1}, {run2ID.String(), week2}} {
		status, body := mcpWriteRESTGet(t, baseURL, token, "/api/workouts/"+tc.id)
		if status != http.StatusOK {
			t.Fatalf("REST GET workout %s status = %d, want 200", tc.id, status)
		}
		var stored workoutBody
		if err := json.Unmarshal(body, &stored); err != nil {
			t.Fatalf("decode stored workout %s: %v", tc.id, err)
		}
		if stored.BlockID == nil || *stored.BlockID != blockID.String() {
			t.Errorf("stored workout %s block_id = %v, want %s", tc.id, stored.BlockID, blockID)
		}
		if stored.ScheduledDate == nil || *stored.ScheduledDate != tc.scheduled {
			t.Errorf("stored workout %s scheduled_date = %v, want %s", tc.id, stored.ScheduledDate, tc.scheduled)
		}
	}
}

// TestMCPCreateTrainingBlockRampViolationRejectedAtomically
// seeds a 10 km week through the upsert tool, then attempts a
// block whose only run jumps +20% the next week. The tool error
// must name the ramp rule and the override escape hatch, and
// atomicity means neither the block nor the run is stored.
func TestMCPCreateTrainingBlockRampViolationRejectedAtomically(t *testing.T) {
	ctx, cancel, baseURL, token, _, session := mcpReadSession(t)
	defer cancel()

	week1 := mcpReadMonday(0)
	week2 := mcpWriteMondayAfter(week1, 7)
	seedResult := mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout": mcpWriteRunWorkout(uuid.New(), uuid.New(), week1, 10),
	})
	seeded := decodeMCPResult[mcpUpsertWorkoutOut](t, seedResult)
	if !seeded.Created {
		t.Fatal("seed upsert created = false, want true")
	}

	blockID := uuid.New()
	runID := uuid.New()
	result := callMCPTool(t, ctx, session, "create_training_block", map[string]any{
		"spec": map[string]any{
			"id":         blockID.String(),
			"name":       "Ramp Block",
			"start_date": week2,
			"end_date":   mcpWriteMondayAfter(week2, 6),
			"status":     "planned",
			"workouts": []map[string]any{
				mcpWriteRunWorkout(runID, uuid.New(), week2, 12),
			},
		},
	})
	text := mcpToolErrorText(t, result)
	if !strings.Contains(text, "weekly_running_ramp") {
		t.Errorf("create_training_block error = %q, want it to name weekly_running_ramp", text)
	}
	if !strings.Contains(text, "override_reason") {
		t.Errorf("create_training_block error = %q, want it to mention override_reason", text)
	}

	if status, _ := mcpWriteRESTGet(t, baseURL, token, "/api/training-blocks/"+blockID.String()); status != http.StatusNotFound {
		t.Errorf("REST GET rejected block status = %d, want 404 (nothing stored)", status)
	}
	if status, _ := mcpWriteRESTGet(t, baseURL, token, "/api/workouts/"+runID.String()); status != http.StatusNotFound {
		t.Errorf("REST GET rejected run status = %d, want 404 (nothing stored)", status)
	}
}

// TestMCPUpsertPlannedWorkoutOverrideRecordedInNotes covers the
// single-workout ramp flow: rejected without an override,
// accepted with one, and the reason persisted in the stored
// workout's notes (verified through REST). It then reschedules
// with a partial payload (steps and notes preserved) and clears
// the steps with an explicit empty array.
func TestMCPUpsertPlannedWorkoutOverrideRecordedInNotes(t *testing.T) {
	ctx, cancel, baseURL, token, _, session := mcpReadSession(t)
	defer cancel()

	week1 := mcpReadMonday(0)
	week2 := mcpWriteMondayAfter(week1, 7)
	mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout": mcpWriteRunWorkout(uuid.New(), uuid.New(), week1, 10),
	})

	run2ID, step2ID := uuid.New(), uuid.New()
	payload := mcpWriteRunWorkout(run2ID, step2ID, week2, 12)
	rejected := callMCPTool(t, ctx, session, "upsert_planned_workout", map[string]any{"workout": payload})
	if text := mcpToolErrorText(t, rejected); !strings.Contains(text, "weekly_running_ramp") {
		t.Fatalf("upsert without override error = %q, want weekly_running_ramp", text)
	}
	if status, _ := mcpWriteRESTGet(t, baseURL, token, "/api/workouts/"+run2ID.String()); status != http.StatusNotFound {
		t.Fatalf("REST GET rejected run status = %d, want 404 (nothing stored)", status)
	}

	result := mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout":         payload,
		"override_reason": "planned peak week",
	})
	out := decodeMCPResult[mcpUpsertWorkoutOut](t, result)
	if !out.Created {
		t.Error("override upsert created = false, want true")
	}
	if out.Workout.Notes == nil || !strings.Contains(*out.Workout.Notes, "Guardrail override: planned peak week") {
		t.Errorf("workout notes = %v, want the recorded guardrail override", out.Workout.Notes)
	}
	if len(out.GuardrailWarnings) != 0 {
		t.Errorf("guardrail_warnings = %v, want none (the error was overridden)", out.GuardrailWarnings)
	}

	status, body := mcpWriteRESTGet(t, baseURL, token, "/api/workouts/"+run2ID.String())
	if status != http.StatusOK {
		t.Fatalf("REST GET overridden run status = %d, want 200", status)
	}
	var stored workoutBody
	if err := json.Unmarshal(body, &stored); err != nil {
		t.Fatalf("decode stored workout: %v", err)
	}
	if stored.Notes == nil || !strings.Contains(*stored.Notes, "Guardrail override: planned peak week") {
		t.Errorf("stored notes = %v, want the override recorded in notes", stored.Notes)
	}
	if len(stored.EnduranceSteps) != 1 || stored.EnduranceSteps[0].TargetValue != 12000 {
		t.Fatalf("stored steps = %+v, want one 12000 m step", stored.EnduranceSteps)
	}

	// Reschedule within the same Monday week with a partial
	// payload: the stored step and notes carry over. The
	// overridden spike still violates the ramp in the combined
	// plan, so the same override must ride along -- and the
	// recorded note must not duplicate.
	moved := mcpWriteMondayAfter(week2, 1)
	moveResult := mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout":         map[string]any{"id": run2ID.String(), "scheduled_date": moved},
		"override_reason": "planned peak week",
	})
	movedOut := decodeMCPResult[mcpUpsertWorkoutOut](t, moveResult)
	if movedOut.Created {
		t.Error("reschedule created = true, want false for an existing workout")
	}
	if movedOut.Workout.ScheduledDate == nil || *movedOut.Workout.ScheduledDate != moved {
		t.Errorf("rescheduled date = %v, want %s", movedOut.Workout.ScheduledDate, moved)
	}
	if len(movedOut.Workout.EnduranceSteps) != 1 {
		t.Errorf("reschedule steps = %d, want the stored step preserved", len(movedOut.Workout.EnduranceSteps))
	}
	if movedOut.Workout.Notes == nil || strings.Count(*movedOut.Workout.Notes, "Guardrail override: planned peak week") != 1 {
		t.Errorf("reschedule notes = %v, want the stored override note preserved exactly once", movedOut.Workout.Notes)
	}

	// An explicit empty array clears the stored steps.
	clearResult := mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout": map[string]any{"id": run2ID.String(), "endurance_steps": []any{}},
	})
	clearedOut := decodeMCPResult[mcpUpsertWorkoutOut](t, clearResult)
	if len(clearedOut.Workout.EnduranceSteps) != 0 {
		t.Errorf("cleared steps = %d, want 0 after an explicit empty array", len(clearedOut.Workout.EnduranceSteps))
	}
}

// TestMCPUpsertPlannedWorkoutWarningsReturnedAlongsideSuccess
// stacks a hard interval run the day after a heavy lower-body
// lift: the write succeeds and the warning rides alongside.
func TestMCPUpsertPlannedWorkoutWarningsReturnedAlongsideSuccess(t *testing.T) {
	ctx, cancel, _, _, seedCtx, session := mcpReadSession(t)
	defer cancel()

	squatID := uuid.New()
	seedMCPReadExercise(t, seedCtx, squatID, "Barbell Squat", "Quadriceps", nil)
	liftID, slotID := uuid.New(), uuid.New()
	liftResult := mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout": mcpWriteLiftWorkout(liftID, slotID, squatID, mcpReadDayStr(1)),
	})
	liftOut := decodeMCPResult[mcpUpsertWorkoutOut](t, liftResult)
	if len(liftOut.GuardrailWarnings) != 0 {
		t.Fatalf("lift warnings = %v, want none before the hard run exists", liftOut.GuardrailWarnings)
	}
	if len(liftOut.Workout.WorkoutExercises) != 1 || liftOut.Workout.WorkoutExercises[0].ExerciseID != squatID.String() {
		t.Fatalf("lift exercises = %+v, want the squat slot", liftOut.Workout.WorkoutExercises)
	}

	runID, stepID := uuid.New(), uuid.New()
	runResult := mcpWriteCallOK(t, ctx, session, "upsert_planned_workout", map[string]any{
		"workout": map[string]any{
			"id":             runID.String(),
			"discipline":     "run",
			"title":          "Intervals",
			"scheduled_date": mcpReadDayStr(2),
			"status":         "planned",
			"endurance_steps": []map[string]any{{
				"id":           stepID.String(),
				"step_type":    "interval",
				"target_type":  "time",
				"target_value": 60.0,
			}},
		},
	})
	runOut := decodeMCPResult[mcpUpsertWorkoutOut](t, runResult)
	if len(runOut.GuardrailWarnings) != 1 {
		t.Fatalf("run warnings = %v, want one lower-body/hard-run warning alongside success", runOut.GuardrailWarnings)
	}
	w := runOut.GuardrailWarnings[0]
	if w.Rule != "lower_body_hard_run" || w.Severity != "warning" {
		t.Errorf("warning = %+v, want lower_body_hard_run/warning", w)
	}
	ids := map[string]bool{}
	for _, id := range w.WorkoutIDs {
		ids[id] = true
	}
	if !ids[liftID.String()] || !ids[runID.String()] {
		t.Errorf("warning workout_ids = %v, want lift %s and run %s", w.WorkoutIDs, liftID, runID)
	}
}

// TestMCPCreateTrainingBlockValidationRejectsAtomically proves
// bad input fails as a tool error before anything is stored:
// a malformed block id, then a workout referencing an exercise
// that does not exist in the library.
func TestMCPCreateTrainingBlockValidationRejectsAtomically(t *testing.T) {
	ctx, cancel, baseURL, token, _, session := mcpReadSession(t)
	defer cancel()

	badID := callMCPTool(t, ctx, session, "create_training_block", map[string]any{
		"spec": map[string]any{"id": "banana", "name": "Bad", "status": "planned"},
	})
	if text := mcpToolErrorText(t, badID); !strings.Contains(text, "spec.id") {
		t.Errorf("malformed spec.id error = %q, want it to name spec.id", text)
	}

	blockID := uuid.New()
	workoutID := uuid.New()
	rejected := callMCPTool(t, ctx, session, "create_training_block", map[string]any{
		"spec": map[string]any{
			"id":     blockID.String(),
			"name":   "Bad Ref Block",
			"status": "planned",
			"workouts": []map[string]any{
				mcpWriteLiftWorkout(workoutID, uuid.New(), uuid.New(), mcpReadDayStr(3)),
			},
		},
	})
	if text := mcpToolErrorText(t, rejected); !strings.Contains(text, "exercise_id") {
		t.Errorf("unknown exercise error = %q, want it to name exercise_id", text)
	}
	if status, _ := mcpWriteRESTGet(t, baseURL, token, "/api/training-blocks/"+blockID.String()); status != http.StatusNotFound {
		t.Errorf("REST GET invalid block status = %d, want 404 (nothing stored)", status)
	}
	if status, _ := mcpWriteRESTGet(t, baseURL, token, "/api/workouts/"+workoutID.String()); status != http.StatusNotFound {
		t.Errorf("REST GET invalid workout status = %d, want 404 (nothing stored)", status)
	}
}

// TestMCPSuggestProgressionReturnsSuggestion drives the shared
// progression service through the tool: two 12-rep working sets
// at RIR 2 (the default 8-12 range top) earn a load increase.
func TestMCPSuggestProgressionReturnsSuggestion(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()

	benchID := uuid.New()
	seedMCPReadExercise(t, seedCtx, benchID, "Bench Press", "Chest", []string{"Triceps"})
	seedMCPReadLift(t, baseURL, token, uuid.New(), -1, "Progression Lift", "completed", benchID, []mcpReadSet{
		{weight: 60, reps: 12, completed: true},
		{weight: 60, reps: 12, completed: true},
	})

	result := mcpWriteCallOK(t, ctx, session, "suggest_progression", map[string]any{"exercise_id": benchID.String()})
	out := decodeMCPResult[mcpSuggestOut](t, result)
	if out.ExerciseID != benchID.String() || out.ExerciseName != "Bench Press" {
		t.Errorf("suggestion identity = %s/%s, want the seeded bench press", out.ExerciseID, out.ExerciseName)
	}
	if out.SuggestedWeightKg == nil {
		t.Fatal("suggested_weight_kg = nil, want 62.5 after topping the rep range")
	}
	mcpReadClose(t, "suggested_weight_kg", *out.SuggestedWeightKg, 62.5)
	if out.CurrentWeightKg == nil {
		t.Fatal("current_weight_kg = nil, want 60")
	}
	mcpReadClose(t, "current_weight_kg", *out.CurrentWeightKg, 60)
	if out.SuggestedRepMin != 8 || out.SuggestedRepMax != 8 {
		t.Errorf("suggested reps = %d-%d, want 8-8 (reset to the bottom after loading up)", out.SuggestedRepMin, out.SuggestedRepMax)
	}
	if !out.HasHistory {
		t.Error("has_history = false, want true after performed sets")
	}
	if !strings.Contains(out.Rationale, "add 2.5 kg") {
		t.Errorf("rationale = %q, want it to explain the added load", out.Rationale)
	}

	unknown := callMCPTool(t, ctx, session, "suggest_progression", map[string]any{"exercise_id": uuid.New().String()})
	if text := mcpToolErrorText(t, unknown); !strings.Contains(text, "no exercise") {
		t.Errorf("unknown exercise error = %q, want a no-exercise tool error", text)
	}
	malformed := callMCPTool(t, ctx, session, "suggest_progression", map[string]any{"exercise_id": "banana"})
	if text := mcpToolErrorText(t, malformed); !strings.Contains(text, "invalid exercise_id") {
		t.Errorf("malformed exercise_id error = %q, want an invalid-exercise_id tool error", text)
	}
}
