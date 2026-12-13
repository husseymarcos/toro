package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"
	"uuid"

	"app/models"
	"app/tests"
)

// Web plan editor proof (issue #58): the session-authenticated
// JSON save behind /plans/{id}/save creates a whole multi-week
// hybrid block end to end, guardrail errors block the save with
// clear messages and persist nothing, and edits reconcile like
// the REST sync writes they reuse.

const planTS = "2026-01-01T09:00:00Z"
const planTS2 = "2026-01-02T09:00:00Z"

func planID(seed int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", seed)
}

// planEditorClient returns a signed-in session client plus a
// bearer token for independent API read-back assertions.
func planEditorClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "web-test")
	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")

	return client, token
}

func planBlockPayload(id, startDate, endDate, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"name":              "Hybrid Base",
		"goal":              "Aerobic base plus strength maintenance",
		"discipline_focus":  nil,
		"start_date":        startDate,
		"end_date":          endDate,
		"status":            "planned",
		"client_updated_at": clientUpdatedAt,
	}
}

func planSlotPayload(id, workoutID, exerciseID string, targetSets int64, order int64, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"workout_id":        workoutID,
		"exercise_id":       exerciseID,
		"order_index":       order,
		"superset_group":    nil,
		"target_sets":       targetSets,
		"target_rep_min":    int64(6),
		"target_rep_max":    int64(10),
		"target_rir":        2.0,
		"rest_sec":          int64(120),
		"workout_sets":      []map[string]any{},
		"client_updated_at": clientUpdatedAt,
	}
}

func planStepPayload(id, workoutID string, index int64, stepType, targetType string, value float64, paceMin, paceMax *int64, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"workout_id":        workoutID,
		"step_index":        index,
		"step_type":         stepType,
		"target_type":       targetType,
		"target_value":      value,
		"pace_min_sec_km":   paceMin,
		"pace_max_sec_km":   paceMax,
		"hr_zone":           nil,
		"client_updated_at": clientUpdatedAt,
	}
}

func planWorkoutPayload(id, blockID, discipline, title, scheduledDate, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"block_id":          blockID,
		"discipline":        discipline,
		"title":             title,
		"scheduled_date":    scheduledDate,
		"status":            "planned",
		"started_at":        nil,
		"ended_at":          nil,
		"duration_sec":      nil,
		"rpe":               nil,
		"notes":             nil,
		"fueling_notes":     nil,
		"external_source":   nil,
		"external_id":       nil,
		"shoe_id":           nil,
		"workout_exercises": []map[string]any{},
		"endurance_steps":   []map[string]any{},
		"brick_legs":        []map[string]any{},
		"client_updated_at": clientUpdatedAt,
	}
}

func planSavePayload(block map[string]any, workouts []map[string]any) map[string]any {
	return map[string]any{
		"block":               block,
		"workouts":            workouts,
		"deleted_workout_ids": []string{},
		"override_reason":     nil,
	}
}

type planSaveBody struct {
	Block struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"block"`
	Created           bool     `json:"created"`
	SavedWorkoutIDs   []string `json:"saved_workout_ids"`
	GuardrailWarnings []struct {
		Rule    string `json:"rule"`
		Message string `json:"message"`
	} `json:"guardrail_warnings"`
}

type planErrorBody struct {
	Error struct {
		Code       string              `json:"code"`
		Message    string              `json:"message"`
		Fields     map[string][]string `json:"fields"`
		Violations []struct {
			Rule       string   `json:"rule"`
			Severity   string   `json:"severity"`
			Message    string   `json:"message"`
			WorkoutIDs []string `json:"workout_ids"`
		} `json:"violations"`
	} `json:"error"`
}

func int64Ptr(v int64) *int64 { return &v }

// TestPlanEditorCreatesSixWeekHybridBlock is the issue's headline
// acceptance criterion: one web save creates a 6-week hybrid
// block (lift + run every week, deload in week 6) and the stored
// plan reads back through the REST API exactly as planned.
func TestPlanEditorCreatesSixWeekHybridBlock(t *testing.T) {
	client, token := planEditorClient(t)

	blockID := planID(101)
	squatID := planID(201)
	benchID := planID(202)
	createMuscleExercise(t, client, squatID, "Back Squat", "Quadriceps")
	createMuscleExercise(t, client, benchID, "Bench Press", "Chest")

	mondays := []string{"2026-01-05", "2026-01-12", "2026-01-19", "2026-01-26", "2026-02-02", "2026-02-09"}
	wednesdays := []string{"2026-01-07", "2026-01-14", "2026-01-21", "2026-01-28", "2026-02-04", "2026-02-11"}

	workouts := []map[string]any{}
	for week := 0; week < 6; week++ {
		deload := week == 5
		liftSets := int64(4)
		runKm := 10000.0
		if deload {
			liftSets = 2
			runKm = 4000
		}

		liftID := planID(300 + week)
		lift := planWorkoutPayload(liftID, blockID, "lift", "Strength A", mondays[week], planTS)
		lift["workout_exercises"] = []map[string]any{
			planSlotPayload(planID(500+week*2), liftID, squatID, liftSets, 0, planTS),
			planSlotPayload(planID(501+week*2), liftID, benchID, liftSets, 1, planTS),
		}
		workouts = append(workouts, lift)

		runID := planID(400 + week)
		run := planWorkoutPayload(runID, blockID, "run", "Steady Run", wednesdays[week], planTS)
		run["endurance_steps"] = []map[string]any{
			planStepPayload(planID(600+week*3), runID, 0, "warmup", "time", 600, nil, nil, planTS),
			planStepPayload(planID(601+week*3), runID, 1, "steady", "distance", runKm, int64Ptr(360), int64Ptr(420), planTS),
			planStepPayload(planID(602+week*3), runID, 2, "cooldown", "time", 600, nil, nil, planTS),
		}
		workouts = append(workouts, run)
	}

	block := planBlockPayload(blockID, "2026-01-05", "2026-02-15", planTS)
	res := client.PostJSON("/plans/"+blockID+"/save", planSavePayload(block, workouts))
	res.AssertOK()

	saved := res.JSON[planSaveBody]()
	if !saved.Created {
		t.Errorf("created = false, want true for a new block")
	}
	if saved.Block.ID != blockID || saved.Block.Name != "Hybrid Base" {
		t.Errorf("saved block = %+v, want %s Hybrid Base", saved.Block, blockID)
	}
	if len(saved.SavedWorkoutIDs) != 12 {
		t.Errorf("saved %d workouts, want 12 (6 lifts + 6 runs)", len(saved.SavedWorkoutIDs))
	}
	if len(saved.GuardrailWarnings) != 0 {
		t.Errorf("guardrail warnings = %v, want none for this plan", saved.GuardrailWarnings)
	}

	// Read back through the REST API (token auth), independent of
	// the save response shape.
	blockRes := client.WithToken(token).GetJSON("/api/training-blocks/" + blockID)
	blockRes.AssertOK()
	if body := blockRes.JSON[trainingBlockBody](); body.Name != "Hybrid Base" || body.StartDate == nil || *body.StartDate != "2026-01-05" || body.EndDate == nil || *body.EndDate != "2026-02-15" {
		t.Errorf("stored block = %+v", body)
	}

	ctx := client.Context()
	parsedBlock, _ := uuid.Parse(blockID)
	rows, err := models.Query[models.Workout]().WhereEq("block_id", parsedBlock).Get(ctx)
	if err != nil {
		t.Fatalf("query block workouts: %v", err)
	}
	if len(rows) != 12 {
		t.Fatalf("stored workouts = %d, want 12", len(rows))
	}

	// Week 1 lift targets and week 6 deload reductions survived.
	week1Lift, err := model.Query[models.Workout]().With("workout_exercises").
		WhereEq("id", mustUUID(t, planID(300))).First(ctx)
	if err != nil {
		t.Fatalf("load week 1 lift: %v", err)
	}
	if len(week1Lift.WorkoutExercises) != 2 {
		t.Fatalf("week 1 lift slots = %d, want 2", len(week1Lift.WorkoutExercises))
	}
	for _, slot := range week1Lift.WorkoutExercises {
		if slot.TargetSets == nil || *slot.TargetSets != 4 || slot.TargetRepMin == nil || *slot.TargetRepMin != 6 ||
			slot.TargetRepMax == nil || *slot.TargetRepMax != 10 || slot.TargetRIR == nil || *slot.TargetRIR != 2 ||
			slot.RestSec == nil || *slot.RestSec != 120 {
			t.Errorf("week 1 slot targets = sets %v reps %v-%v rir %v rest %v, want 4 / 6-10 / 2 / 120",
				slot.TargetSets, slot.TargetRepMin, slot.TargetRepMax, slot.TargetRIR, slot.RestSec)
		}
	}

	week6Run, err := model.Query[models.Workout]().With("steps").
		WhereEq("id", mustUUID(t, planID(405))).First(ctx)
	if err != nil {
		t.Fatalf("load week 6 run: %v", err)
	}
	if len(week6Run.Steps) != 3 {
		t.Fatalf("week 6 run steps = %d, want 3", len(week6Run.Steps))
	}
	if week6Run.Steps[1].TargetValue != 4000 {
		t.Errorf("week 6 run distance = %v m, want deload 4000", week6Run.Steps[1].TargetValue)
	}
}

func mustUUID(t *testing.T, raw string) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}

	return id
}

// TestPlanEditorGuardrailErrorsBlockSave covers the second
// acceptance criterion: a weekly-ramp violation and a missing
// deload both block the save with clear messages and persist
// nothing; an explicit override reason saves the same payload.
func TestPlanEditorGuardrailErrorsBlockSave(t *testing.T) {
	t.Run("weekly ramp", func(t *testing.T) {
		client, token := planEditorClient(t)
		blockID := planID(111)

		run1 := planWorkoutPayload(planID(410), blockID, "run", "Long Run", "2026-01-07", planTS)
		run1["endurance_steps"] = []map[string]any{
			planStepPayload(planID(610), planID(410), 0, "steady", "distance", 10000, int64Ptr(360), int64Ptr(420), planTS),
		}
		run2 := planWorkoutPayload(planID(411), blockID, "run", "Long Run", "2026-01-14", planTS)
		run2["endurance_steps"] = []map[string]any{
			planStepPayload(planID(611), planID(411), 0, "steady", "distance", 20000, int64Ptr(360), int64Ptr(420), planTS),
		}

		payload := planSavePayload(planBlockPayload(blockID, "2026-01-05", "2026-01-18", planTS),
			[]map[string]any{run1, run2})
		blocked := client.PostJSON("/plans/"+blockID+"/save", payload)
		blocked.AssertStatus(422)

		body := blocked.JSON[planErrorBody]()
		if body.Error.Code != "guardrail_violation" {
			t.Fatalf("error code = %q, want guardrail_violation", body.Error.Code)
		}
		if len(body.Error.Violations) != 1 || body.Error.Violations[0].Rule != "weekly_running_ramp" {
			t.Fatalf("violations = %+v, want one weekly_running_ramp", body.Error.Violations)
		}
		if !strings.Contains(body.Error.Violations[0].Message, "rose 100.0%") {
			t.Errorf("violation message = %q, want it to name the 100.0%% rise", body.Error.Violations[0].Message)
		}

		// Nothing persisted: the block does not exist yet.
		client.WithToken(token).GetJSON("/api/training-blocks/" + blockID).AssertNotFound()

		// An explicit override reason saves the same payload.
		payload["override_reason"] = "Race-directed build week."
		client.PostJSON("/plans/"+blockID+"/save", payload).AssertOK()
		client.WithToken(token).GetJSON("/api/training-blocks/" + blockID).AssertOK()
	})

	t.Run("missing deload", func(t *testing.T) {
		client, token := planEditorClient(t)
		blockID := planID(112)

		workouts := []map[string]any{}
		mondays := []string{"2026-01-05", "2026-01-12", "2026-01-19", "2026-01-26", "2026-02-02", "2026-02-09"}
		for week, monday := range mondays {
			runID := planID(420 + week)
			run := planWorkoutPayload(runID, blockID, "run", "Steady Run", monday, planTS)
			run["endurance_steps"] = []map[string]any{
				planStepPayload(planID(620+week), runID, 0, "steady", "distance", 10000, int64Ptr(360), int64Ptr(420), planTS),
			}
			workouts = append(workouts, run)
		}

		blocked := client.PostJSON("/plans/"+blockID+"/save",
			planSavePayload(planBlockPayload(blockID, "2026-01-05", "2026-02-15", planTS), workouts))
		blocked.AssertStatus(422)

		body := blocked.JSON[planErrorBody]()
		if len(body.Error.Violations) != 1 || body.Error.Violations[0].Rule != "deload_cadence" {
			t.Fatalf("violations = %+v, want one deload_cadence", body.Error.Violations)
		}
		if !strings.Contains(body.Error.Violations[0].Message, "spans 6 weeks without a deload week") {
			t.Errorf("violation message = %q, want it to name the missing deload", body.Error.Violations[0].Message)
		}
		client.WithToken(token).GetJSON("/api/training-blocks/" + blockID).AssertNotFound()
	})
}

// TestPlanEditorValidationErrors: inverted rep ranges and unknown
// library references fail the whole save with field messages and
// persist nothing.
func TestPlanEditorValidationErrors(t *testing.T) {
	t.Run("inverted rep range", func(t *testing.T) {
		client, token := planEditorClient(t)
		blockID := planID(121)
		exerciseID := planID(221)
		createMuscleExercise(t, client, exerciseID, "Bench Press", "Chest")

		liftID := planID(430)
		lift := planWorkoutPayload(liftID, blockID, "lift", "Push", "2026-01-05", planTS)
		slot := planSlotPayload(planID(630), liftID, exerciseID, 4, 0, planTS)
		slot["target_rep_min"] = int64(10)
		slot["target_rep_max"] = int64(5)
		lift["workout_exercises"] = []map[string]any{slot}

		res := client.PostJSON("/plans/"+blockID+"/save",
			planSavePayload(planBlockPayload(blockID, "2026-01-05", "2026-01-11", planTS), []map[string]any{lift}))
		res.AssertBadRequest()

		body := res.JSON[planErrorBody]()
		if body.Error.Code != "validation_failed" {
			t.Fatalf("error code = %q, want validation_failed", body.Error.Code)
		}
		if !hasFieldContaining(body.Error.Fields, "target_rep_max") {
			t.Errorf("fields = %v, want a target_rep_max error", body.Error.Fields)
		}
		client.WithToken(token).GetJSON("/api/training-blocks/" + blockID).AssertNotFound()
	})

	t.Run("unknown exercise", func(t *testing.T) {
		client, _ := planEditorClient(t)
		blockID := planID(122)

		liftID := planID(431)
		lift := planWorkoutPayload(liftID, blockID, "lift", "Push", "2026-01-05", planTS)
		lift["workout_exercises"] = []map[string]any{
			planSlotPayload(planID(631), liftID, planID(999), 4, 0, planTS),
		}

		res := client.PostJSON("/plans/"+blockID+"/save",
			planSavePayload(planBlockPayload(blockID, "2026-01-05", "2026-01-11", planTS), []map[string]any{lift}))
		res.AssertBadRequest()

		body := res.JSON[planErrorBody]()
		if !hasFieldContaining(body.Error.Fields, "exercise_id") {
			t.Errorf("fields = %v, want an exercise_id error", body.Error.Fields)
		}
	})

	t.Run("path id mismatch", func(t *testing.T) {
		client, _ := planEditorClient(t)

		res := client.PostJSON("/plans/"+planID(123)+"/save",
			planSavePayload(planBlockPayload(planID(124), "2026-01-05", "2026-01-11", planTS), []map[string]any{}))
		res.AssertBadRequest()

		body := res.JSON[planErrorBody]()
		if len(body.Error.Fields["block.id"]) == 0 {
			t.Errorf("fields = %v, want a block.id error", body.Error.Fields)
		}
	})
}

// TestPlanEditorEditAndDeleteRoundTrip: a second save renames the
// block, retargets one slot, removes another, and deletes one
// workout; the stored plan reflects exactly that.
func TestPlanEditorEditAndDeleteRoundTrip(t *testing.T) {
	client, token := planEditorClient(t)
	blockID := planID(131)
	exerciseID := planID(231)
	createMuscleExercise(t, client, exerciseID, "Bench Press", "Chest")

	liftID := planID(440)
	lift := planWorkoutPayload(liftID, blockID, "lift", "Push", "2026-01-05", planTS)
	lift["workout_exercises"] = []map[string]any{
		planSlotPayload(planID(640), liftID, exerciseID, 4, 0, planTS),
		planSlotPayload(planID(641), liftID, exerciseID, 3, 1, planTS),
	}
	runID := planID(441)
	run := planWorkoutPayload(runID, blockID, "run", "Easy Run", "2026-01-07", planTS)
	run["endurance_steps"] = []map[string]any{
		planStepPayload(planID(642), runID, 0, "steady", "distance", 5000, int64Ptr(360), int64Ptr(420), planTS),
	}

	block := planBlockPayload(blockID, "2026-01-05", "2026-01-11", planTS)
	client.PostJSON("/plans/"+blockID+"/save",
		planSavePayload(block, []map[string]any{lift, run})).AssertOK()

	// Edit: rename, drop the second slot, retarget the first to
	// 5 sets, delete the run.
	block["name"] = "Hybrid Base — Renamed"
	lift["workout_exercises"] = []map[string]any{
		planSlotPayload(planID(640), liftID, exerciseID, 5, 0, planTS2),
	}
	lift["client_updated_at"] = planTS2
	block["client_updated_at"] = planTS2
	edited := planSavePayload(block, []map[string]any{lift})
	edited["deleted_workout_ids"] = []string{runID}

	res := client.PostJSON("/plans/"+blockID+"/save", edited)
	res.AssertOK()
	if saved := res.JSON[planSaveBody](); saved.Created {
		t.Error("created = true on edit save, want false")
	}

	ctx := client.Context()
	parsedBlock := mustUUID(t, blockID)
	rows, err := models.Query[models.Workout]().WhereEq("block_id", parsedBlock).Get(ctx)
	if err != nil {
		t.Fatalf("query workouts: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("live workouts after edit = %d, want 1 (run deleted)", len(rows))
	}

	// The deleted run is a tombstone the API still returns.
	deleted := client.WithToken(token).GetJSON("/api/workouts/" + runID).AssertOK().JSON[workoutBody]()
	if deleted.DeletedAt == nil {
		t.Error("deleted run has deleted_at = null, want a tombstone")
	}

	// The edited lift has one slot at 5 sets.
	liftBody := client.WithToken(token).GetJSON("/api/workouts/" + liftID).AssertOK().JSON[workoutBody]()
	if len(liftBody.WorkoutExercises) != 1 {
		t.Fatalf("lift slots after edit = %d, want 1", len(liftBody.WorkoutExercises))
	}
	if got := liftBody.WorkoutExercises[0].TargetSets; got == nil || *got != 5 {
		t.Errorf("slot target_sets = %v, want 5", got)
	}

	blockRes := client.WithToken(token).GetJSON("/api/training-blocks/" + blockID).AssertOK().JSON[trainingBlockBody]()
	if blockRes.Name != "Hybrid Base — Renamed" {
		t.Errorf("block name = %q, want renamed", blockRes.Name)
	}
}

// TestPlanEditorPages: guests redirect to login, the new-block
// page renders the editor with the exercise library, an existing
// block renders with its workouts, unknown ids 404, and the
// index carries the block with its workout count.
func TestPlanEditorPages(t *testing.T) {
	t.Run("guests redirect", func(t *testing.T) {
		client := tests.New(t)

		client.WithoutRedirects().Get("/plans/new").AssertRedirectToRoute("login")
		client.WithoutRedirects().Get("/plans/" + planID(141)).AssertRedirectToRoute("login")
		// JSON saves answer 401 to guests; page loads redirect.
		client.PostJSON("/plans/"+planID(141)+"/save", planSavePayload(
			planBlockPayload(planID(141), "2026-01-05", "2026-01-11", planTS), []map[string]any{})).
			AssertUnauthorized()
	})

	t.Run("new and edit pages", func(t *testing.T) {
		client, _ := planEditorClient(t)
		exerciseID := planID(241)
		createMuscleExercise(t, client, exerciseID, "Bench Press", "Chest")

		client.Get("/plans/new").
			AssertOK().
			AssertInertia("PlanEditor").
			AssertProp("block", nil).
			AssertInertiaMatches(func(props *webtest.JSON) {
				props.Count("workouts", 0).Count("exercises", 1)
			})

		blockID := planID(142)
		liftID := planID(450)
		lift := planWorkoutPayload(liftID, blockID, "lift", "Push", "2026-01-05", planTS)
		lift["workout_exercises"] = []map[string]any{
			planSlotPayload(planID(650), liftID, exerciseID, 4, 0, planTS),
		}
		client.PostJSON("/plans/"+blockID+"/save",
			planSavePayload(planBlockPayload(blockID, "2026-01-05", "2026-01-11", planTS), []map[string]any{lift})).
			AssertOK()

		client.Get("/plans/"+blockID).
			AssertOK().
			AssertInertia("PlanEditor").
			AssertProp("block.id", blockID).
			AssertProp("block.name", "Hybrid Base").
			AssertInertiaMatches(func(props *webtest.JSON) {
				props.Count("workouts", 1)
				props.First("workouts", func(workout *webtest.JSON) {
					workout.Equals("title", "Push").Etc()
				})
			})

		client.Get("/plans").
			AssertOK().
			AssertInertia("Plans").
			AssertInertiaMatches(func(props *webtest.JSON) {
				props.Count("blocks", 1)
				props.First("blocks", func(block *webtest.JSON) {
					block.Equals("name", "Hybrid Base").Equals("workout_count", 1).Etc()
				})
			})

		client.Get("/plans/" + planID(999)).AssertNotFound()
	})
}
