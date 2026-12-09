package feature_test

import (
	"net/http"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services/guardrails"
	"app/tests"
)

// REST proof for the coaching guardrails (#49): the pure rule
// tables live in services/guardrails; these tests prove the shared
// service blocks and overrides writes through the plan endpoints.
// Mondays used below: 2026-01-05, 01-12, 01-19, 01-26.

const (
	guardBlockID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	guardRunID1  = "e1111111-1111-4111-8111-111111111111"
	guardRunID2  = "e2222222-2222-4222-8222-222222222222"
	guardRunID3  = "e3333333-3333-4333-8333-333333333333"
	guardRunID4  = "e4444444-4444-4444-8444-444444444444"
	guardRunID5  = "e5555555-5555-4555-8555-555555555555"
	guardStepID1 = "f1111111-1111-4111-8111-111111111111"
	guardStepID2 = "f2222222-2222-4222-8222-222222222222"
	guardStepID3 = "f3333333-3333-4333-8333-333333333333"
	guardStepID4 = "f4444444-4444-4444-8444-444444444444"
	guardStepID5 = "f5555555-5555-4555-8555-555555555555"
	guardLiftID  = "a9999999-9999-4999-8999-999999999999"
	guardSlotID  = "b9999999-9999-4999-8999-999999999999"
	guardSetID   = "c9999999-9999-4999-8999-999999999999"
	guardSquatID = "d9999999-9999-4999-8999-999999999999"
	guardTS      = "2026-01-01T09:00:00Z"
	guardTS2     = "2026-01-02T09:00:00Z"
	guardTS3     = "2026-01-03T09:00:00Z"
	guardTS4     = "2026-01-04T09:00:00Z"
)

type guardrailErrorBody struct {
	Error struct {
		Code       string                 `json:"code"`
		Message    string                 `json:"message"`
		Violations []guardrails.Violation `json:"violations"`
	} `json:"error"`
}

func createMuscleExercise(t *testing.T, client *laraveltest.Client, id, name, primaryMuscle string) {
	t.Helper()

	parsed, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("parse exercise id: %v", err)
	}
	row := models.Exercise{
		ID:              parsed,
		Name:            name,
		PrimaryMuscle:   primaryMuscle,
		ClientUpdatedAt: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC),
	}
	if err := model.Create(client.Context(), &row); err != nil {
		t.Fatalf("create exercise: %v", err)
	}
}

// guardRunPayload is a planned run on scheduled with one step.
// blockID may be nil (sent as null) or a block UUID string.
func guardRunPayload(workoutID, stepID string, blockID any, scheduled string, step map[string]any, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                workoutID,
		"block_id":          blockID,
		"discipline":        "run",
		"title":             "Guardrail Run",
		"scheduled_date":    scheduled,
		"status":            "planned",
		"started_at":        nil,
		"ended_at":          nil,
		"duration_sec":      nil,
		"rpe":               nil,
		"notes":             nil,
		"external_source":   nil,
		"external_id":       nil,
		"shoe_id":           nil,
		"workout_exercises": []map[string]any{},
		"endurance_steps":   []map[string]any{step},
		"client_updated_at": clientUpdatedAt,
	}
}

func guardDistanceStep(stepID, workoutID string, km float64, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                stepID,
		"workout_id":        workoutID,
		"step_index":        0,
		"step_type":         "steady",
		"target_type":       "distance",
		"target_value":      km * 1000,
		"pace_min_sec_km":   400,
		"pace_max_sec_km":   420,
		"hr_zone":           nil,
		"client_updated_at": clientUpdatedAt,
	}
}

func guardIntervalStep(stepID, workoutID string, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                stepID,
		"workout_id":        workoutID,
		"step_index":        0,
		"step_type":         "interval",
		"target_type":       "time",
		"target_value":      60.0,
		"pace_min_sec_km":   nil,
		"pace_max_sec_km":   nil,
		"hr_zone":           nil,
		"client_updated_at": clientUpdatedAt,
	}
}

func guardLiftPayload(workoutID, slotID, setID, exerciseID, scheduled, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":              workoutID,
		"block_id":        nil,
		"discipline":      "lift",
		"title":           "Leg Day",
		"scheduled_date":  scheduled,
		"status":          "planned",
		"started_at":      nil,
		"ended_at":        nil,
		"duration_sec":    nil,
		"rpe":             nil,
		"notes":           nil,
		"external_source": nil,
		"external_id":     nil,
		"shoe_id":         nil,
		"workout_exercises": []map[string]any{exercisePayload(slotID, workoutID, exerciseID, clientUpdatedAt,
			[]map[string]any{setPayload(setID, slotID, clientUpdatedAt)})},
		"endurance_steps":   []map[string]any{},
		"client_updated_at": clientUpdatedAt,
	}
}

func assertGuardrailBlock(t *testing.T, body guardrailErrorBody, rule string) guardrailErrorBody {
	t.Helper()

	if body.Error.Code != "guardrail_violation" {
		t.Fatalf("error code = %q, want guardrail_violation (body %+v)", body.Error.Code, body.Error)
	}
	found := false
	for _, v := range body.Error.Violations {
		if v.Rule == rule && v.Severity == guardrails.SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatalf("violations %v lack a %s error", body.Error.Violations, rule)
	}

	return body
}

func TestGuardrailsRampBlocksUnlessOverridden(t *testing.T) {
	client, token := workoutsClient(t)

	week1 := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, week1).AssertCreated()

	// +20% over the prior week blocks, and nothing is stored.
	week2 := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-12",
		guardDistanceStep(guardStepID2, guardRunID2, 12, guardTS2), guardTS2)
	blocked := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week2)
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	body := assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)
	if len(body.Error.Violations) != 1 || len(body.Error.Violations[0].WorkoutIDs) != 1 ||
		body.Error.Violations[0].WorkoutIDs[0].String() != guardRunID2 {
		t.Fatalf("violations = %+v, want one ramp error naming %s", body.Error.Violations, guardRunID2)
	}
	client.WithToken(token).GetJSON("/api/workouts/" + guardRunID2).AssertNotFound()

	// The same write with an explicit override_reason lands.
	week2["override_reason"] = "planned peak week"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week2).AssertCreated()

	// Exactly +10% over the overridden week (12 -> 13.2 km) passes.
	week3 := guardRunPayload(guardRunID3, guardStepID3, nil, "2026-01-19",
		guardDistanceStep(guardStepID3, guardRunID3, 13.2, guardTS3), guardTS3)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, week3).AssertCreated()
}

func TestGuardrailsRampCapConfigurableToFifteen(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"GUARDRAILS_MAX_RAMP_PERCENT": "15",
	}))
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	week1 := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, week1).AssertCreated()

	// +14% passes at the configured 15% cap (it would fail at 10%).
	week2 := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-12",
		guardDistanceStep(guardStepID2, guardRunID2, 11.4, guardTS2), guardTS2)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week2).AssertCreated()

	// +16.7% still fails: 15% is the ceiling of the configurable cap.
	week3 := guardRunPayload(guardRunID3, guardStepID3, nil, "2026-01-19",
		guardDistanceStep(guardStepID3, guardRunID3, 13.3, guardTS3), guardTS3)
	blocked := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, week3)
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)

	// Exactly +15% (11.4 -> 13.11 km) passes.
	week3 = guardRunPayload(guardRunID3, guardStepID3, nil, "2026-01-19",
		guardDistanceStep(guardStepID3, guardRunID3, 13.11, guardTS3), guardTS3)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, week3).AssertCreated()
}

type guardWarnBody struct {
	GuardrailWarnings []guardrails.Violation `json:"guardrail_warnings"`
}

func TestGuardrailsLowerBodyHardRunWarningPasses(t *testing.T) {
	client, token := workoutsClient(t)
	createMuscleExercise(t, client, guardSquatID, "Barbell Squat", "Quadriceps")

	// Heavy lower-body lift on Monday, interval run on Tuesday:
	// a warning, so both writes land, and the run write surfaces
	// the warning in its response.
	lift := guardLiftPayload(guardLiftID, guardSlotID, guardSetID, guardSquatID, "2026-01-05", guardTS)
	liftRes := client.WithToken(token).PutJSON("/api/workouts/"+guardLiftID, lift)
	liftRes.AssertCreated()
	if got := liftRes.JSON[guardWarnBody]().GuardrailWarnings; len(got) != 0 {
		t.Fatalf("lift write warnings = %v, want none before the run exists", got)
	}

	run := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-06",
		guardIntervalStep(guardStepID1, guardRunID1, guardTS2), guardTS2)
	runRes := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, run)
	runRes.AssertCreated()

	warnings := runRes.JSON[guardWarnBody]().GuardrailWarnings
	if len(warnings) != 1 {
		t.Fatalf("run write warnings = %v, want one lower-body/hard-run warning", warnings)
	}
	w := warnings[0]
	if w.Rule != guardrails.RuleLowerBodyHardRun || w.Severity != guardrails.SeverityWarning {
		t.Errorf("warning = %+v, want %s/%s", w, guardrails.RuleLowerBodyHardRun, guardrails.SeverityWarning)
	}
	ids := map[string]bool{}
	for _, id := range w.WorkoutIDs {
		ids[id.String()] = true
	}
	if !ids[guardLiftID] || !ids[guardRunID1] {
		t.Errorf("warning workout_ids = %v, want lift %s and run %s", w.WorkoutIDs, guardLiftID, guardRunID1)
	}
}

func TestGuardrailsChecksReconciledState(t *testing.T) {
	client, token := workoutsClient(t)

	week1 := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, week1).AssertCreated()

	// Week 2 stores two steps totalling 11 km (+10%, passes): a
	// 2 km step written at 12:00 and a 9 km step at 09:30.
	stepA := guardDistanceStep(guardStepID2, guardRunID2, 2, "2026-01-01T12:00:00Z")
	stepB := guardDistanceStep(guardStepID3, guardRunID2, 9, "2026-01-01T09:30:00Z")
	stepB["step_index"] = 1
	week2 := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-12", stepA, "2026-01-01T10:00:00Z")
	week2["endurance_steps"] = []map[string]any{stepA, stepB}
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week2).AssertCreated()

	// A payload at 11:00 rewrites step B to 11 km and omits step A.
	// As proposed it totals 11 km (+10%, pass), but step A (12:00)
	// is newer than the payload and survives omission, so the
	// reconciled total is 13 km (+30%) and the write must block
	// and roll back.
	rewrite := guardRunPayload(guardRunID2, guardStepID3, nil, "2026-01-12",
		guardDistanceStep(guardStepID3, guardRunID2, 11, "2026-01-01T10:30:00Z"), "2026-01-01T11:00:00Z")
	blocked := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, rewrite)
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID2).JSON[workoutBody]()
	if len(stored.EnduranceSteps) != 2 {
		t.Fatalf("stored steps = %d, want 2 after rollback", len(stored.EnduranceSteps))
	}
	for _, step := range stored.EnduranceSteps {
		want := 9000.0
		if step.ID == guardStepID2 {
			want = 2000
		}
		if step.TargetValue != want {
			t.Errorf("step %s target_value = %v, want %v after rollback", step.ID, step.TargetValue, want)
		}
	}
}

func TestGuardrailsDeloadBlocksWorkoutAndBlockWrites(t *testing.T) {
	client, token := workoutsClient(t)

	// An empty block always passes, whatever its dates span.
	block := trainingBlockPayload(guardBlockID, guardTS)
	client.WithToken(token).PutJSON("/api/training-blocks/"+guardBlockID, block).AssertCreated()

	weeks := []struct {
		workoutID, stepID, scheduled, ts string
	}{
		{guardRunID1, guardStepID1, "2026-01-05", guardTS},
		{guardRunID2, guardStepID2, "2026-01-12", guardTS2},
		{guardRunID3, guardStepID3, "2026-01-19", guardTS3},
	}
	for _, w := range weeks {
		payload := guardRunPayload(w.workoutID, w.stepID, guardBlockID, w.scheduled,
			guardDistanceStep(w.stepID, w.workoutID, 10, w.ts), w.ts)
		client.WithToken(token).PutJSON("/api/workouts/"+w.workoutID, payload).AssertCreated()
	}

	// A fourth week at full volume completes a 4-week span with no
	// deload: the workout write blocks.
	week4 := guardRunPayload(guardRunID4, guardStepID4, guardBlockID, "2026-01-26",
		guardDistanceStep(guardStepID4, guardRunID4, 10, guardTS4), guardTS4)
	blockedWeek4 := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID4, week4)
	blockedWeek4.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blockedWeek4.JSON[guardrailErrorBody](), guardrails.RuleDeloadCadence)
	client.WithToken(token).GetJSON("/api/workouts/" + guardRunID4).AssertNotFound()

	// With an override it lands; a later deload-shaped week (5 km,
	// half of the prior week) then satisfies the cadence only for
	// future checks, so block writes still block until overridden.
	week4["override_reason"] = "planned 4-week overload, deload next block"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID4, week4).AssertCreated()

	rename := trainingBlockPayload(guardBlockID, guardTS4)
	rename["name"] = "Renamed Block"
	blockedRename := client.WithToken(token).PutJSON("/api/training-blocks/"+guardBlockID, rename)
	blockedRename.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blockedRename.JSON[guardrailErrorBody](), guardrails.RuleDeloadCadence)

	rename["override_reason"] = "deload handled in the following block"
	client.WithToken(token).PutJSON("/api/training-blocks/"+guardBlockID, rename).AssertOK()
}

func TestGuardrailsStandaloneStepBlocks(t *testing.T) {
	client, token := workoutsClient(t)

	week1 := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, week1).AssertCreated()

	// Week 2 starts as a time-target run (no kilometres, no ramp).
	week2 := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-12",
		guardIntervalStep(guardStepID2, guardRunID2, guardTS2), guardTS2)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week2).AssertCreated()

	// Turning its step into a 12 km distance step (+20%) through
	// the standalone endpoint blocks the same way.
	step := guardDistanceStep(guardStepID2, guardRunID2, 12, guardTS3)
	blockedStep := client.WithToken(token).PutJSON("/api/endurance-steps/"+guardStepID2, step)
	blockedStep.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blockedStep.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)

	step["override_reason"] = "race-week long run"
	res := client.WithToken(token).PutJSON("/api/endurance-steps/"+guardStepID2, step)
	res.AssertOK()
	if body := res.JSON[stepBody](); body.TargetValue != 12000 {
		t.Errorf("stored step target_value = %v, want 12000", body.TargetValue)
	}
}

func TestGuardrailsStandaloneExerciseIgnoresStaleSetOwner(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	week1 := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, week1).AssertCreated()

	// Week 2 stores a +50% spike via override, plus a lift slot
	// whose set is written at 2026-01-03.
	week2 := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-12",
		guardDistanceStep(guardStepID2, guardRunID2, 15, guardTS2), guardTS2)
	week2["workout_exercises"] = []map[string]any{exercisePayload(guardSlotID, guardRunID2, libraryExID1,
		"2026-01-03T09:00:00Z",
		[]map[string]any{setPayload(guardSetID, guardSlotID, "2026-01-03T09:00:00Z")})}
	week2["override_reason"] = "peak week"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week2).AssertCreated()

	// Week 3 is an ordinary lift.
	lift := guardLiftPayload(guardLiftID, slotID2, setID3, libraryExID1, "2026-01-19", guardTS4)
	client.WithToken(token).PutJSON("/api/workouts/"+guardLiftID, lift).AssertCreated()

	// A standalone edit to week 3's slot carries a stale copy of
	// week 2's set (older than the stored set, so the move is
	// rejected). The stored spike in week 2 is untouched by this
	// write and must not block it.
	staleSet := setPayload(guardSetID, slotID2, "2026-01-01T09:00:00Z")
	ownSet := setPayload(setID3, slotID2, "2026-01-05T09:00:00Z")
	payload := exercisePayload(slotID2, guardLiftID, libraryExID1, "2026-01-05T09:00:00Z",
		[]map[string]any{ownSet, staleSet})
	client.WithToken(token).PutJSON("/api/workout-exercises/"+slotID2, payload).AssertOK()
}

func TestGuardrailsMoveRunChecksVacatedWeek(t *testing.T) {
	client, token := workoutsClient(t)

	creations := []struct {
		workoutID, stepID, scheduled, ts string
		km                               float64
	}{
		{guardRunID1, guardStepID1, "2026-01-05", guardTS, 10},
		{guardRunID2, guardStepID2, "2026-01-12", guardTS2, 5},
		{guardRunID3, guardStepID3, "2026-01-12", guardTS3, 5},
		{guardRunID4, guardStepID4, "2026-01-19", guardTS4, 11},
	}
	for _, tc := range creations {
		payload := guardRunPayload(tc.workoutID, tc.stepID, nil, tc.scheduled,
			guardDistanceStep(tc.stepID, tc.workoutID, tc.km, tc.ts), tc.ts)
		client.WithToken(token).PutJSON("/api/workouts/"+tc.workoutID, payload).AssertCreated()
	}

	// Moving one 5 km run out of the Jan 12 week leaves 5 km
	// there, so the stored Jan 19 week's 11 km is now +120%. The
	// vacated week is touched via the run's prior date, so the
	// move blocks even though the run itself lands in a fresh week.
	moved := guardRunPayload(guardRunID3, guardStepID3, nil, "2026-01-26",
		guardDistanceStep(guardStepID3, guardRunID3, 5, "2026-01-05T09:00:00Z"), "2026-01-05T09:00:00Z")
	blocked := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, moved)
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID3).JSON[workoutBody]()
	if stored.ScheduledDate == nil || *stored.ScheduledDate != "2026-01-12" {
		t.Fatalf("stored scheduled_date = %v, want 2026-01-12 after rollback", stored.ScheduledDate)
	}

	moved["override_reason"] = "planned shift to the following week"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, moved).AssertOK()
}

func TestGuardrailsAggregateMoveChecksSourceWorkout(t *testing.T) {
	client, token := workoutsClient(t)

	// Week 1: two 5 km steps (10 km). Week 2: 10 km. Week 3: 11 km.
	stepA1 := guardDistanceStep(guardStepID1, guardRunID1, 5, guardTS)
	stepA2 := guardDistanceStep(guardStepID2, guardRunID1, 5, guardTS)
	stepA2["step_index"] = 1
	weekA := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05", stepA1, guardTS)
	weekA["endurance_steps"] = []map[string]any{stepA1, stepA2}
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, weekA).AssertCreated()

	weekB := guardRunPayload(guardRunID2, guardStepID3, nil, "2026-01-12",
		guardDistanceStep(guardStepID3, guardRunID2, 10, guardTS2), guardTS2)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, weekB).AssertCreated()

	weekC := guardRunPayload(guardRunID3, guardStepID4, nil, "2026-01-19",
		guardDistanceStep(guardStepID4, guardRunID3, 11, guardTS3), guardTS3)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, weekC).AssertCreated()

	// Rewriting week 3's step down to 1 km and moving week 1's
	// first step into week 3 is compliant as proposed (6 km after
	// a 10 km week), but it leaves week 1 at 5 km so week 2's
	// stored 10 km is now +100%. The source workout is affected,
	// so the write must block on week 2's ramp.
	rewriteC := guardDistanceStep(guardStepID4, guardRunID3, 1, "2026-01-05T08:30:00Z")
	movedA1 := guardDistanceStep(guardStepID1, guardRunID3, 5, "2026-01-05T08:00:00Z")
	movedA1["step_index"] = 1
	payloadC := guardRunPayload(guardRunID3, guardStepID4, nil, "2026-01-19", rewriteC, "2026-01-05T09:00:00Z")
	payloadC["endurance_steps"] = []map[string]any{rewriteC, movedA1}
	blocked := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID3, payloadC)
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)

	storedA := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID1).JSON[workoutBody]()
	if len(storedA.EnduranceSteps) != 2 {
		t.Fatalf("week 1 steps = %d, want 2 after rollback", len(storedA.EnduranceSteps))
	}
	storedC := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID3).JSON[workoutBody]()
	if len(storedC.EnduranceSteps) != 1 || storedC.EnduranceSteps[0].TargetValue != 11000 {
		t.Fatalf("week 3 steps = %+v, want the original 11 km step after rollback", storedC.EnduranceSteps)
	}
}

func TestGuardrailsMoveOutOfBlockChecksOldBlock(t *testing.T) {
	client, token := workoutsClient(t)
	client.WithToken(token).PutJSON("/api/training-blocks/"+guardBlockID,
		trainingBlockPayload(guardBlockID, guardTS)).AssertCreated()

	weeks := []struct {
		workoutID, stepID, scheduled, ts string
		km                               float64
		override                         bool
	}{
		{guardRunID1, guardStepID1, "2026-01-05", guardTS, 10, false},
		{guardRunID2, guardStepID2, "2026-01-12", guardTS2, 10, false},
		{guardRunID3, guardStepID3, "2026-01-19", guardTS3, 10, false},
		// Completing a 4-week span at full volume needs an override.
		{guardRunID4, guardStepID4, "2026-01-26", guardTS4, 10, true},
		// Week 5 at half volume is the deload.
		{guardRunID5, guardStepID5, "2026-02-02", "2026-01-05T09:00:00Z", 5, false},
	}
	for _, tc := range weeks {
		payload := guardRunPayload(tc.workoutID, tc.stepID, guardBlockID, tc.scheduled,
			guardDistanceStep(tc.stepID, tc.workoutID, tc.km, tc.ts), tc.ts)
		if tc.override {
			payload["override_reason"] = "build week before the deload"
		}
		client.WithToken(token).PutJSON("/api/workouts/"+tc.workoutID, payload).AssertCreated()
	}

	// Moving the deload workout out of the block leaves a 4-week
	// block with no deload: the move blocks on the old block.
	moved := guardRunPayload(guardRunID5, guardStepID5, nil, "2026-02-02",
		guardDistanceStep(guardStepID5, guardRunID5, 5, "2026-01-06T09:00:00Z"), "2026-01-06T09:00:00Z")
	blocked := client.WithToken(token).PutJSON("/api/workouts/"+guardRunID5, moved)
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleDeloadCadence)

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID5).JSON[workoutBody]()
	if stored.BlockID == nil || *stored.BlockID != guardBlockID {
		t.Fatalf("stored block_id = %v, want %s after rollback", stored.BlockID, guardBlockID)
	}

	moved["override_reason"] = "moving the deload to its own block"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID5, moved).AssertOK()
}
