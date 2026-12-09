package feature_test

import (
	"strings"
	"testing"
	"time"
	"uuid"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

type workoutBody struct {
	ID               string         `json:"id"`
	BlockID          *string        `json:"block_id"`
	Discipline       string         `json:"discipline"`
	Title            string         `json:"title"`
	ScheduledDate    *string        `json:"scheduled_date"`
	Status           string         `json:"status"`
	StartedAt        *string        `json:"started_at"`
	EndedAt          *string        `json:"ended_at"`
	DurationSec      *int64         `json:"duration_sec"`
	RPE              *float64       `json:"rpe"`
	Notes            *string        `json:"notes"`
	ExternalSource   *string        `json:"external_source"`
	ExternalID       *string        `json:"external_id"`
	ShoeID           *string        `json:"shoe_id"`
	WorkoutExercises []exerciseBody `json:"workout_exercises"`
	EnduranceSteps   []stepBody     `json:"endurance_steps"`
	CreatedAt        string         `json:"created_at"`
	UpdatedAt        string         `json:"updated_at"`
	DeletedAt        *string        `json:"deleted_at"`
	ClientUpdatedAt  string         `json:"client_updated_at"`
}

type exerciseBody struct {
	ID              string    `json:"id"`
	WorkoutID       string    `json:"workout_id"`
	ExerciseID      string    `json:"exercise_id"`
	OrderIndex      int64     `json:"order_index"`
	SupersetGroup   *string   `json:"superset_group"`
	TargetSets      *int64    `json:"target_sets"`
	TargetRepMin    *int64    `json:"target_rep_min"`
	TargetRepMax    *int64    `json:"target_rep_max"`
	TargetRIR       *float64  `json:"target_rir"`
	RestSec         *int64    `json:"rest_sec"`
	WorkoutSets     []setBody `json:"workout_sets"`
	CreatedAt       string    `json:"created_at"`
	UpdatedAt       string    `json:"updated_at"`
	DeletedAt       *string   `json:"deleted_at"`
	ClientUpdatedAt string    `json:"client_updated_at"`
}

type setBody struct {
	ID                string   `json:"id"`
	WorkoutExerciseID string   `json:"workout_exercise_id"`
	SetIndex          int64    `json:"set_index"`
	SetType           string   `json:"set_type"`
	WeightKg          *float64 `json:"weight_kg"`
	Reps              *int64   `json:"reps"`
	RIR               *float64 `json:"rir"`
	CompletedAt       *string  `json:"completed_at"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
	DeletedAt         *string  `json:"deleted_at"`
	ClientUpdatedAt   string   `json:"client_updated_at"`
}

type stepBody struct {
	ID              string  `json:"id"`
	WorkoutID       string  `json:"workout_id"`
	StepIndex       int64   `json:"step_index"`
	StepType        string  `json:"step_type"`
	TargetType      string  `json:"target_type"`
	TargetValue     float64 `json:"target_value"`
	PaceMinSecKm    *int64  `json:"pace_min_sec_km"`
	PaceMaxSecKm    *int64  `json:"pace_max_sec_km"`
	HRZone          *string `json:"hr_zone"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	DeletedAt       *string `json:"deleted_at"`
	ClientUpdatedAt string  `json:"client_updated_at"`
}

type workoutsErrorBody struct {
	Error struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Fields  map[string][]string `json:"fields"`
	} `json:"error"`
}

// Ids follow the openapi.yaml workout examples.
const (
	workoutID1   = "33333333-3333-4333-8333-333333333333"
	workoutID2   = "55555555-5555-4555-8555-555555555555"
	workoutID3   = "66666666-6666-4666-8666-666666666666"
	libraryExID1 = "44444444-4444-4444-8444-444444444444"
	libraryExID2 = "66666666-6666-4666-8666-666666666667"
	slotID1      = "a1111111-1111-4111-8111-111111111111"
	slotID2      = "a2222222-2222-4222-8222-222222222222"
	setID1       = "b1111111-1111-4111-8111-111111111111"
	setID2       = "b2222222-2222-4222-8222-222222222222"
	setID3       = "b3333333-3333-4333-8333-333333333333"
	stepID1      = "c1111111-1111-4111-8111-111111111111"
	stepID2      = "c2222222-2222-4222-8222-222222222222"
	danglingID   = "99999999-9999-4999-8999-999999999999"
)

func workoutsClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

// createLibraryExercise inserts an exercise-library row directly,
// as the exercises API (#23) does not exist yet; the workout
// foreign keys require the row to be present.
func createLibraryExercise(t *testing.T, client *laraveltest.Client, id, name string) {
	t.Helper()

	parsed, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("parse exercise id: %v", err)
	}
	row := models.Exercise{
		ID:              parsed,
		Name:            name,
		PrimaryMuscle:   "Chest",
		ClientUpdatedAt: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC),
	}
	if err := model.Create(client.Context(), &row); err != nil {
		t.Fatalf("create library exercise: %v", err)
	}
}

func setPayload(id, exerciseID, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                  id,
		"workout_exercise_id": exerciseID,
		"set_index":           0,
		"set_type":            "working",
		"weight_kg":           60.0,
		"reps":                8,
		"rir":                 2.0,
		"completed_at":        "2026-12-09T08:15:00Z",
		"client_updated_at":   clientUpdatedAt,
	}
}

func exercisePayload(id, workoutID, exerciseID, clientUpdatedAt string, sets []map[string]any) map[string]any {
	return map[string]any{
		"id":                id,
		"workout_id":        workoutID,
		"exercise_id":       exerciseID,
		"order_index":       0,
		"superset_group":    nil,
		"target_sets":       4,
		"target_rep_min":    6,
		"target_rep_max":    8,
		"target_rir":        1.0,
		"rest_sec":          180,
		"workout_sets":      sets,
		"client_updated_at": clientUpdatedAt,
	}
}

func stepPayload(id, workoutID, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"workout_id":        workoutID,
		"step_index":        0,
		"step_type":         "warmup",
		"target_type":       "time",
		"target_value":      600.0,
		"pace_min_sec_km":   330,
		"pace_max_sec_km":   360,
		"hr_zone":           "Z2",
		"client_updated_at": clientUpdatedAt,
	}
}

func liftWorkoutPayload(clientUpdatedAt string) map[string]any {
	sets := []map[string]any{
		setPayload(setID1, slotID1, clientUpdatedAt),
		setPayload(setID2, slotID1, clientUpdatedAt),
	}
	sets[1]["set_index"] = 1
	sets[1]["weight_kg"] = 62.5
	sets[1]["reps"] = 6
	sets[1]["rir"] = 0.0

	return map[string]any{
		"id":                workoutID1,
		"block_id":          nil,
		"discipline":        "lift",
		"title":             "Upper Body Strength",
		"scheduled_date":    "2026-12-09",
		"status":            "completed",
		"started_at":        "2026-12-09T08:05:00Z",
		"ended_at":          "2026-12-09T09:05:00Z",
		"duration_sec":      3600,
		"rpe":               8.0,
		"notes":             "Felt strong.",
		"external_source":   nil,
		"external_id":       nil,
		"shoe_id":           nil,
		"workout_exercises": []map[string]any{exercisePayload(slotID1, workoutID1, libraryExID1, clientUpdatedAt, sets)},
		"endurance_steps":   []map[string]any{},
		"client_updated_at": clientUpdatedAt,
	}
}

func runWorkoutPayload(clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                workoutID2,
		"block_id":          nil,
		"discipline":        "run",
		"title":             "5 x 1000m Intervals",
		"scheduled_date":    "2026-12-10",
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
		"endurance_steps":   []map[string]any{stepPayload(stepID1, workoutID2, clientUpdatedAt)},
		"client_updated_at": clientUpdatedAt,
	}
}

func hasFieldContaining(fields map[string][]string, needle string) bool {
	for key := range fields {
		if strings.Contains(key, needle) {
			return true
		}
	}

	return false
}

func TestWorkoutNestedRoundTrip(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	res := client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, liftWorkoutPayload("2026-12-09T09:30:00Z"))
	res.AssertCreated()
	body := res.JSON[workoutBody]()
	if body.Discipline != "lift" || body.Title != "Upper Body Strength" {
		t.Errorf("created workout = %+v", body)
	}
	if body.RPE == nil || *body.RPE != 8 {
		t.Errorf("rpe = %v, want 8", body.RPE)
	}
	if len(body.WorkoutExercises) != 1 {
		t.Fatalf("workout_exercises = %d entries, want 1", len(body.WorkoutExercises))
	}
	slot := body.WorkoutExercises[0]
	if slot.ExerciseID != libraryExID1 || slot.WorkoutID != workoutID1 {
		t.Errorf("slot parents = workout %q exercise %q", slot.WorkoutID, slot.ExerciseID)
	}
	if len(slot.WorkoutSets) != 2 {
		t.Fatalf("workout_sets = %d entries, want 2", len(slot.WorkoutSets))
	}
	second := slot.WorkoutSets[1]
	if second.SetIndex != 1 || second.WeightKg == nil || *second.WeightKg != 62.5 {
		t.Errorf("second set = %+v, want index 1 at 62.5kg", second)
	}
	if len(body.EnduranceSteps) != 0 {
		t.Errorf("endurance_steps = %v entries, want empty for a lift", body.EnduranceSteps)
	}

	// GET returns the same aggregate, and the raw contract shape
	// always carries both nested arrays, never relationship
	// objects the contract does not define.
	raw := client.WithToken(token).GetJSON("/api/workouts/" + workoutID1).
		AssertOK().JSON[map[string]any]()
	for _, key := range []string{"id", "discipline", "title", "status", "workout_exercises", "endurance_steps", "created_at", "updated_at", "deleted_at", "client_updated_at"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("GET workout missing required key %q", key)
		}
	}
	for _, key := range []string{"block", "shoe", "endurance_telemetry"} {
		if _, present := raw[key]; present {
			t.Errorf("GET workout leaks non-contract key %q", key)
		}
	}
	rawSlot := raw["workout_exercises"].([]any)[0].(map[string]any)
	if _, ok := rawSlot["workout_sets"]; !ok {
		t.Error("exercise payload missing workout_sets key")
	}

	// A run workout mirrors it: steps present, exercises empty.
	res = client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, runWorkoutPayload("2026-12-09T09:30:00Z"))
	res.AssertCreated()
	body = res.JSON[workoutBody]()
	if len(body.EnduranceSteps) != 1 || body.EnduranceSteps[0].StepType != "warmup" {
		t.Errorf("run steps = %+v, want one warmup step", body.EnduranceSteps)
	}
	if body.EnduranceSteps[0].TargetValue != 600 {
		t.Errorf("target_value = %v, want 600", body.EnduranceSteps[0].TargetValue)
	}
	raw = client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[map[string]any]()
	if exercises, ok := raw["workout_exercises"].([]any); !ok || len(exercises) != 0 {
		t.Errorf("run workout_exercises = %v, want an empty array", raw["workout_exercises"])
	}
}

func TestWorkoutReplayIsNoOp(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")
	path := "/api/workouts/" + workoutID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	before := client.WithToken(token).PutJSON(path, liftWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertCreated().JSON[workoutBody]()

	// Replay the identical PUT at a later server time: nothing is
	// strictly newer anywhere, so no updated_at may move.
	client.TravelTo(time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC))
	after := client.WithToken(token).PutJSON(path, liftWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertOK().JSON[workoutBody]()

	if after.UpdatedAt != before.UpdatedAt {
		t.Errorf("workout updated_at moved on replay: %q -> %q", before.UpdatedAt, after.UpdatedAt)
	}
	if after.WorkoutExercises[0].UpdatedAt != before.WorkoutExercises[0].UpdatedAt {
		t.Errorf("exercise updated_at moved on replay: %q -> %q",
			before.WorkoutExercises[0].UpdatedAt, after.WorkoutExercises[0].UpdatedAt)
	}
	if after.WorkoutExercises[0].WorkoutSets[0].UpdatedAt != before.WorkoutExercises[0].WorkoutSets[0].UpdatedAt {
		t.Errorf("set updated_at moved on replay")
	}
}

func TestStaleWorkoutParentDoesNotBlockNewerChild(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")
	path := "/api/workouts/" + workoutID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	before := client.WithToken(token).PutJSON(path, liftWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertCreated().JSON[workoutBody]()

	// The parent write is stale (09:00 < 09:30) and must not win,
	// but the set inside it is newer (10:30) and must apply.
	payload := liftWorkoutPayload("2026-12-09T09:00:00Z")
	payload["title"] = "Stale title."
	exercises := payload["workout_exercises"].([]map[string]any)
	exercises[0]["client_updated_at"] = "2026-12-09T09:00:00Z"
	sets := exercises[0]["workout_sets"].([]map[string]any)
	sets[0]["client_updated_at"] = "2026-12-09T10:30:00Z"
	sets[0]["reps"] = 12

	client.TravelTo(time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC))
	body := client.WithToken(token).PutJSON(path, payload).AssertOK().JSON[workoutBody]()
	if body.Title != "Upper Body Strength" {
		t.Errorf("title = %q after stale parent write, want stored title", body.Title)
	}
	if body.ClientUpdatedAt != before.ClientUpdatedAt {
		t.Errorf("parent client_updated_at = %q, want unchanged %q", body.ClientUpdatedAt, before.ClientUpdatedAt)
	}
	gotSet := body.WorkoutExercises[0].WorkoutSets[0]
	if gotSet.Reps == nil || *gotSet.Reps != 12 {
		t.Errorf("first set reps = %v, want the winning child write (12)", gotSet.Reps)
	}
	// A child-only change advances the parent's server updated_at.
	if body.UpdatedAt == before.UpdatedAt {
		t.Errorf("parent updated_at = %q, want it advanced by the child change", body.UpdatedAt)
	}
}

func TestWorkoutOmittedChildrenSoftDeletedOnlyWhenNewer(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")
	createLibraryExercise(t, client, libraryExID2, "Row")
	path := "/api/workouts/" + workoutID1

	// Start: one slot with two sets.
	slot := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T09:30:00Z", []map[string]any{
		setPayload(setID1, slotID1, "2026-12-09T09:30:00Z"),
		setPayload(setID2, slotID1, "2026-12-09T09:30:00Z"),
	})
	payload := liftWorkoutPayload("2026-12-09T09:30:00Z")
	payload["workout_exercises"] = []map[string]any{slot}
	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path, payload).AssertCreated()

	// Omit setID2 with an exercise write older than the set: the
	// set survives the omission.
	slotStale := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T09:00:00Z", []map[string]any{
		setPayload(setID1, slotID1, "2026-12-09T09:00:00Z"),
	})
	payloadStale := liftWorkoutPayload("2026-12-09T09:00:00Z")
	payloadStale["workout_exercises"] = []map[string]any{slotStale}
	body := client.WithToken(token).PutJSON(path, payloadStale).AssertOK().JSON[workoutBody]()
	if len(body.WorkoutExercises[0].WorkoutSets) != 2 {
		t.Fatalf("sets after stale omission = %d, want 2 (set kept)", len(body.WorkoutExercises[0].WorkoutSets))
	}

	// Omit setID2 with a newer exercise write: the set is
	// soft-deleted and disappears from reads.
	slotNew := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T10:30:00Z", []map[string]any{
		setPayload(setID1, slotID1, "2026-12-09T10:30:00Z"),
	})
	payloadNew := liftWorkoutPayload("2026-12-09T10:30:00Z")
	payloadNew["workout_exercises"] = []map[string]any{slotNew}
	body = client.WithToken(token).PutJSON(path, payloadNew).AssertOK().JSON[workoutBody]()
	if len(body.WorkoutExercises[0].WorkoutSets) != 1 || body.WorkoutExercises[0].WorkoutSets[0].ID != setID1 {
		t.Errorf("sets after winning omission = %+v, want only %s", body.WorkoutExercises[0].WorkoutSets, setID1)
	}
	// The tombstoned set still delta-pulls under its own endpoint.
	setRows := client.WithToken(token).GetJSON("/api/workout-sets?updated_since=2026-12-09T00:00:00Z").
		AssertOK().JSON[[]setBody]()
	foundTombstone := false
	for _, row := range setRows {
		if row.ID == setID2 && row.DeletedAt != nil {
			foundTombstone = true
		}
	}
	if !foundTombstone {
		t.Errorf("set delta pull = %+v, want the %s tombstone", setRows, setID2)
	}

	// Omit the whole slot with a stale workout write: the slot
	// survives. With a newer workout write: it is soft-deleted
	// (with its sets) and the workout reads back childless.
	omitStale := liftWorkoutPayload("2026-12-09T10:00:00Z")
	omitStale["workout_exercises"] = []map[string]any{}
	body = client.WithToken(token).PutJSON(path, omitStale).AssertOK().JSON[workoutBody]()
	if len(body.WorkoutExercises) != 1 {
		t.Fatalf("slots after stale whole omission = %d, want 1 (slot kept)", len(body.WorkoutExercises))
	}
	omitNew := liftWorkoutPayload("2026-12-09T11:30:00Z")
	omitNew["workout_exercises"] = []map[string]any{}
	body = client.WithToken(token).PutJSON(path, omitNew).AssertOK().JSON[workoutBody]()
	if len(body.WorkoutExercises) != 0 {
		t.Errorf("slots after winning whole omission = %d, want 0", len(body.WorkoutExercises))
	}
	setRows = client.WithToken(token).GetJSON("/api/workout-sets?updated_since=2026-12-09T00:00:00Z").
		AssertOK().JSON[[]setBody]()
	for _, row := range setRows {
		if row.ID == setID1 && row.DeletedAt == nil {
			t.Errorf("set %s still live after its slot was omitted, want cascade tombstone", setID1)
		}
	}
}

func TestWorkoutDeltaPullAndFilters(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, liftWorkoutPayload("2026-12-09T09:30:00Z")).AssertCreated()
	client.TravelTo(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
	run := client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, runWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertCreated().JSON[workoutBody]()

	rows := client.WithToken(token).GetJSON("/api/workouts").AssertOK().JSON[[]workoutBody]()
	if len(rows) != 2 {
		t.Fatalf("full pull = %d rows, want 2", len(rows))
	}

	// Boundary rows repeat on delta pulls (inclusive cursor).
	rows = client.WithToken(token).GetJSON("/api/workouts?updated_since=" + run.UpdatedAt).
		AssertOK().JSON[[]workoutBody]()
	if len(rows) != 1 || rows[0].ID != workoutID2 {
		t.Errorf("delta at boundary = %+v, want only the run", rows)
	}

	// Soft-deleted workouts delta-pull as tombstones; filtered
	// calendar listings without updated_since exclude them.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	client.WithToken(token).DeleteJSON("/api/workouts/" + workoutID1 + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK()
	rows = client.WithToken(token).GetJSON("/api/workouts?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]workoutBody]()
	if len(rows) != 1 || rows[0].ID != workoutID1 || rows[0].DeletedAt == nil {
		t.Errorf("delta after delete = %+v, want the lift tombstone", rows)
	}
	rows = client.WithToken(token).GetJSON("/api/workouts?discipline=lift").
		AssertOK().JSON[[]workoutBody]()
	if len(rows) != 0 {
		t.Errorf("discipline=lift after delete = %d rows, want 0 live rows", len(rows))
	}

	// Date range filters on scheduled_date, inclusive.
	rows = client.WithToken(token).GetJSON("/api/workouts?from=2026-12-10&to=2026-12-10").
		AssertOK().JSON[[]workoutBody]()
	if len(rows) != 1 || rows[0].ID != workoutID2 {
		t.Errorf("from/to pull = %+v, want only the run", rows)
	}
	rows = client.WithToken(token).GetJSON("/api/workouts?from_date=2026-12-09&to_date=2026-12-09&discipline=run").
		AssertOK().JSON[[]workoutBody]()
	if len(rows) != 0 {
		t.Errorf("aliased range + discipline = %d rows, want 0", len(rows))
	}
	rows = client.WithToken(token).GetJSON("/api/workouts?discipline=run").
		AssertOK().JSON[[]workoutBody]()
	if len(rows) != 1 || rows[0].ID != workoutID2 {
		t.Errorf("discipline=run pull = %+v, want only the run", rows)
	}

	for _, query := range []string{"updated_since=banana", "from=banana", "to=2026-02-30", "discipline=yoga"} {
		res := client.WithToken(token).GetJSON("/api/workouts?" + query)
		res.AssertBadRequest()
		if body := res.JSON[workoutsErrorBody](); body.Error.Code != "validation_failed" {
			t.Errorf("%s: code = %q, want validation_failed", query, body.Error.Code)
		}
	}
}

func TestWorkoutSoftDeleteLifecycle(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")
	path := "/api/workouts/" + workoutID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[workoutsErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}
	client.WithToken(token).DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").AssertNotFound()

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path, liftWorkoutPayload("2026-12-09T09:30:00Z")).AssertCreated()

	// Stale delete: no-op. Winning delete: tombstone, still
	// readable with its children for client reconciliation.
	body := client.WithToken(token).DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[workoutBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[workoutBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	if len(body.WorkoutExercises) != 1 {
		t.Errorf("tombstoned workout exercises = %d, want children still readable", len(body.WorkoutExercises))
	}
	tombstone := *body.DeletedAt

	// An equal-time PUT does not restore; a strictly newer one does.
	body = client.WithToken(token).PutJSON(path, liftWorkoutPayload("2026-12-09T10:00:00Z")).
		AssertOK().JSON[workoutBody]()
	if body.DeletedAt == nil {
		t.Error("equal-time write restored the tombstone")
	}
	body = client.WithToken(token).PutJSON(path, liftWorkoutPayload("2026-12-09T10:30:00Z")).
		AssertOK().JSON[workoutBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}

	// Delete without client_updated_at uses server receipt time.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	body = client.WithToken(token).DeleteJSON(path).AssertOK().JSON[workoutBody]()
	if body.DeletedAt == nil || *body.DeletedAt == tombstone {
		t.Errorf("deleted_at after receipt-time delete = %v, want a fresh tombstone", body.DeletedAt)
	}
	res = client.WithToken(token).DeleteJSON(path + "?client_updated_at=banana")
	res.AssertBadRequest()
}

func TestWorkoutValidationErrorsUseContractShape(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	liftSets := func(p map[string]any) []map[string]any {
		return p["workout_exercises"].([]map[string]any)[0]["workout_sets"].([]map[string]any)
	}
	liftSlot := func(p map[string]any) map[string]any {
		return p["workout_exercises"].([]map[string]any)[0]
	}

	cases := []struct {
		name    string
		payload func() map[string]any
		field   string
		exact   bool
	}{
		{"invalid discipline", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["discipline"] = "yoga"

			return p
		}, "discipline", true},
		{"invalid status", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["status"] = "done"

			return p
		}, "status", true},
		{"rpe above range", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["rpe"] = 11.0

			return p
		}, "rpe", true},
		{"rpe below range", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["rpe"] = 0.0

			return p
		}, "rpe", true},
		{"negative duration", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["duration_sec"] = -1

			return p
		}, "duration_sec", true},
		{"missing title", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			delete(p, "title")

			return p
		}, "title", true},
		{"invalid scheduled_date", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["scheduled_date"] = "2026-02-30"

			return p
		}, "scheduled_date", true},
		{"missing client_updated_at", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			delete(p, "client_updated_at")

			return p
		}, "client_updated_at", true},
		{"dangling block_id", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["block_id"] = danglingID

			return p
		}, "block_id", true},
		{"dangling shoe_id", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["shoe_id"] = danglingID

			return p
		}, "shoe_id", true},
		{"dangling exercise_id", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSlot(p)["exercise_id"] = danglingID

			return p
		}, "exercise_id", false},
		{"missing workout_exercises", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			delete(p, "workout_exercises")

			return p
		}, "workout_exercises", true},
		{"missing endurance_steps", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			delete(p, "endurance_steps")

			return p
		}, "endurance_steps", true},
		{"invalid nested set_type", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSets(p)[0]["set_type"] = "max"

			return p
		}, "set_type", false},
		{"negative nested weight", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSets(p)[0]["weight_kg"] = -1.0

			return p
		}, "weight_kg", false},
		{"inverted rep range", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSlot(p)["target_rep_min"] = 10
			liftSlot(p)["target_rep_max"] = 5

			return p
		}, "target_rep_max", false},
		{"inverted pace range", func() map[string]any {
			p := runWorkoutPayload("2026-12-09T09:30:00Z")
			step := p["endurance_steps"].([]map[string]any)[0]
			step["pace_min_sec_km"] = 400
			step["pace_max_sec_km"] = 300

			return p
		}, "pace_max_sec_km", false},
		{"duplicate set id", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSets(p)[1]["id"] = setID1

			return p
		}, "workout_sets.1.id", false},
		{"slot workout_id mismatch", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSlot(p)["workout_id"] = workoutID2

			return p
		}, "workout_exercises.0.workout_id", false},
		{"set parent mismatch", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSets(p)[0]["workout_exercise_id"] = slotID2

			return p
		}, "workout_exercise_id", false},
		{"step workout_id mismatch", func() map[string]any {
			p := runWorkoutPayload("2026-12-09T09:30:00Z")
			p["endurance_steps"].([]map[string]any)[0]["workout_id"] = workoutID1

			return p
		}, "endurance_steps.0.workout_id", false},
		{"nested server-managed created_at", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			liftSets(p)[0]["created_at"] = "2026-12-09T08:05:00Z"

			return p
		}, "workout_sets.0.created_at", false},
		{"top-level server-managed updated_at", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			p["updated_at"] = "2026-12-09T08:05:00Z"

			return p
		}, "updated_at", true},
		{"missing nested client_updated_at", func() map[string]any {
			p := liftWorkoutPayload("2026-12-09T09:30:00Z")
			delete(liftSets(p)[0], "client_updated_at")

			return p
		}, "client_updated_at", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := tc.payload()
			pathID, _ := payload["id"].(string)
			res := client.WithToken(token).PutJSON("/api/workouts/"+pathID, payload)
			res.AssertBadRequest()
			errBody := res.JSON[workoutsErrorBody]()
			if errBody.Error.Code != "validation_failed" {
				t.Errorf("error code = %q, want validation_failed", errBody.Error.Code)
			}
			if tc.exact {
				if len(errBody.Error.Fields[tc.field]) == 0 {
					t.Errorf("fields = %v, want an error for %q", errBody.Error.Fields, tc.field)
				}
			} else if !hasFieldContaining(errBody.Error.Fields, tc.field) {
				t.Errorf("fields = %v, want an error containing %q", errBody.Error.Fields, tc.field)
			}
		})
	}

	// The path id must match the body's id.
	res := client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, liftWorkoutPayload("2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[workoutsErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestWorkoutBoundaryValuesPass(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	payload := liftWorkoutPayload("2026-12-09T09:30:00Z")
	payload["rpe"] = 1.0
	payload["duration_sec"] = 0
	sets := payload["workout_exercises"].([]map[string]any)[0]["workout_sets"].([]map[string]any)
	sets[0]["weight_kg"] = 0.0
	sets[0]["reps"] = 0
	sets[0]["rir"] = 0.0
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, payload).AssertCreated()

	payload["rpe"] = 10.0
	payload["client_updated_at"] = "2026-12-09T10:30:00Z"
	body := client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, payload).
		AssertOK().JSON[workoutBody]()
	if body.RPE == nil || *body.RPE != 10 {
		t.Errorf("rpe = %v, want boundary 10", body.RPE)
	}
}

func TestWorkoutStandaloneChildEndpoints(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, runWorkoutPayload("2026-12-09T09:30:00Z")).AssertCreated()
	parentBefore := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[workoutBody]()

	// A standalone step create advances the parent updated_at.
	client.TravelTo(time.Date(2026, 12, 9, 8, 30, 0, 0, time.UTC))
	step := stepPayload(stepID2, workoutID2, "2026-12-09T09:30:00Z")
	client.WithToken(token).PutJSON("/api/endurance-steps/"+stepID2, step).AssertCreated()
	parentAfter := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[workoutBody]()
	if parentAfter.UpdatedAt == parentBefore.UpdatedAt {
		t.Errorf("parent updated_at = %q after standalone step create, want advanced", parentAfter.UpdatedAt)
	}
	if len(parentAfter.EnduranceSteps) != 2 {
		t.Fatalf("parent steps = %d, want 2", len(parentAfter.EnduranceSteps))
	}

	// A stale standalone write is a no-op.
	staleStep := stepPayload(stepID2, workoutID2, "2026-12-09T09:00:00Z")
	staleStep["target_value"] = 999.0
	row := client.WithToken(token).PutJSON("/api/endurance-steps/"+stepID2, staleStep).
		AssertOK().JSON[stepBody]()
	if row.TargetValue != 600 {
		t.Errorf("target_value = %v after stale step write, want stored 600", row.TargetValue)
	}

	// A winning delete tombstones the step; delta pulls carry it
	// and the parent no longer nests it.
	stepPath := "/api/endurance-steps/" + stepID2
	row = client.WithToken(token).DeleteJSON(stepPath + "?client_updated_at=2026-12-09T10:30:00Z").
		AssertOK().JSON[stepBody]()
	if row.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning step delete, want a tombstone")
	}
	steps := client.WithToken(token).GetJSON("/api/endurance-steps?updated_since=2026-12-09T00:00:00Z").
		AssertOK().JSON[[]stepBody]()
	found := false
	for _, s := range steps {
		if s.ID == stepID2 && s.DeletedAt != nil {
			found = true
		}
	}
	if !found {
		t.Errorf("step delta pull = %+v, want the %s tombstone", steps, stepID2)
	}
	parentNow := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[workoutBody]()
	if len(parentNow.EnduranceSteps) != 1 {
		t.Errorf("parent steps after delete = %d, want 1 live step", len(parentNow.EnduranceSteps))
	}

	// A set against a missing workout exercise is a 400 naming the
	// parent field, never a foreign-key 500.
	orphan := setPayload(setID3, danglingID, "2026-12-09T09:30:00Z")
	res := client.WithToken(token).PutJSON("/api/workout-sets/"+setID3, orphan)
	res.AssertBadRequest()
	if errBody := res.JSON[workoutsErrorBody](); len(errBody.Error.Fields["workout_exercise_id"]) == 0 {
		t.Errorf("orphan set fields = %v, want a workout_exercise_id error", errBody.Error.Fields)
	}

	// Standalone exercise upsert reconciles its embedded sets.
	client.TravelTo(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
	liftEmpty := liftWorkoutPayload("2026-12-09T09:30:00Z")
	liftEmpty["workout_exercises"] = []map[string]any{}
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, liftEmpty).AssertCreated()

	slot := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T09:30:00Z", []map[string]any{
		setPayload(setID1, slotID1, "2026-12-09T09:30:00Z"),
	})
	exerciseRow := client.WithToken(token).PutJSON("/api/workout-exercises/"+slotID1, slot).
		AssertCreated().JSON[exerciseBody]()
	if len(exerciseRow.WorkoutSets) != 1 || exerciseRow.WorkoutSets[0].ID != setID1 {
		t.Errorf("standalone exercise sets = %+v, want [%s]", exerciseRow.WorkoutSets, setID1)
	}

	// Replacing the slot's sets standalone tombstones the omitted
	// set at the slot write's time.
	slotNext := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T10:30:00Z", []map[string]any{
		setPayload(setID2, slotID1, "2026-12-09T10:30:00Z"),
	})
	exerciseRow = client.WithToken(token).PutJSON("/api/workout-exercises/"+slotID1, slotNext).
		AssertOK().JSON[exerciseBody]()
	if len(exerciseRow.WorkoutSets) != 1 || exerciseRow.WorkoutSets[0].ID != setID2 {
		t.Errorf("reconciled sets = %+v, want only [%s]", exerciseRow.WorkoutSets, setID2)
	}

	// A standalone set create against the slot lands nested.
	client.WithToken(token).PutJSON("/api/workout-sets/"+setID3,
		setPayload(setID3, slotID1, "2026-12-09T10:30:00Z")).AssertCreated()
	parentLift := client.WithToken(token).GetJSON("/api/workouts/" + workoutID1).
		AssertOK().JSON[workoutBody]()
	if len(parentLift.WorkoutExercises) != 1 || len(parentLift.WorkoutExercises[0].WorkoutSets) != 2 {
		t.Errorf("lift after standalone set create = %+v, want slot with 2 live sets", parentLift.WorkoutExercises)
	}
}

func TestWorkoutsRequireAuth(t *testing.T) {
	client, _ := workoutsClient(t)

	for _, path := range []string{
		"/api/workouts",
		"/api/workouts/" + workoutID1,
		"/api/workout-exercises",
		"/api/workout-sets",
		"/api/endurance-steps",
	} {
		client.GetJSON(path).AssertUnauthorized()
	}
	client.PutJSON("/api/workouts/"+workoutID1, liftWorkoutPayload("2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.PutJSON("/api/workout-exercises/"+slotID1, exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T09:30:00Z", []map[string]any{})).AssertUnauthorized()
	client.DeleteJSON("/api/workouts/" + workoutID1).AssertUnauthorized()
	client.DeleteJSON("/api/endurance-steps/" + stepID1).AssertUnauthorized()
	client.WithToken("toro_invalid").GetJSON("/api/workouts").AssertUnauthorized()

	res := client.GetJSON("/api/workouts")
	body := res.JSON[workoutsErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}

func TestWorkoutMoveBetweenParentsBumpsSourceWorkout(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	// Workout A holds the slot; workout B starts empty.
	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	source := client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, liftWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertCreated().JSON[workoutBody]()
	emptyB := liftWorkoutPayload("2026-12-09T09:30:00Z")
	emptyB["id"] = workoutID3
	emptyB["workout_exercises"] = []map[string]any{}
	emptyB["title"] = "Destination"
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, emptyB).AssertCreated()

	// A nested PUT on B moves the slot (with its sets) from A to
	// B. B creates fresh; the slot write is strictly newer.
	moved := liftWorkoutPayload("2026-12-09T10:30:00Z")
	moved["id"] = workoutID3
	moved["title"] = "Destination"
	moved["workout_exercises"].([]map[string]any)[0]["workout_id"] = workoutID3

	client.TravelTo(time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC))
	dest := client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, moved).
		AssertOK().JSON[workoutBody]()
	if len(dest.WorkoutExercises) != 1 || dest.WorkoutExercises[0].ID != slotID1 {
		t.Fatalf("destination exercises = %+v, want the moved slot", dest.WorkoutExercises)
	}

	// The source workout lost the slot and its updated_at
	// advanced, so a delta pull from before the move surfaces it.
	sourceAfter := client.WithToken(token).GetJSON("/api/workouts/" + workoutID1).
		AssertOK().JSON[workoutBody]()
	if len(sourceAfter.WorkoutExercises) != 0 {
		t.Errorf("source exercises after move = %d, want 0", len(sourceAfter.WorkoutExercises))
	}
	if sourceAfter.UpdatedAt == source.UpdatedAt {
		t.Errorf("source updated_at = %q after move, want advanced from %q", sourceAfter.UpdatedAt, source.UpdatedAt)
	}
	rows := client.WithToken(token).GetJSON("/api/workouts?updated_since=" + source.UpdatedAt).
		AssertOK().JSON[[]workoutBody]()
	foundSource := false
	for _, row := range rows {
		if row.ID == workoutID1 {
			foundSource = true
		}
	}
	if !foundSource {
		t.Errorf("delta pull since %q = %+v, want the source workout included", source.UpdatedAt, rows)
	}
}

// S5 regression: a nested PUT on B whose exercise move loses to
// A's newer slot timestamp can still win a set edit under that
// slot. The set changes under A, so A must bump even though the
// slot never leaves A and B's response shows no slot.
func TestWorkoutSetWinUnderLosingExerciseMoveBumpsTrueOwner(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	source := client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, liftWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertCreated().JSON[workoutBody]()
	emptyB := liftWorkoutPayload("2026-12-09T09:30:00Z")
	emptyB["id"] = workoutID3
	emptyB["workout_exercises"] = []map[string]any{}
	emptyB["title"] = "Destination"
	destBefore := client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, emptyB).
		AssertCreated().JSON[workoutBody]()

	moved := liftWorkoutPayload("2026-12-09T09:00:00Z")
	moved["id"] = workoutID3
	moved["title"] = "Destination"
	slot := moved["workout_exercises"].([]map[string]any)[0]
	slot["workout_id"] = workoutID3
	sets := slot["workout_sets"].([]map[string]any)
	sets[0]["client_updated_at"] = "2026-12-09T10:30:00Z"
	sets[0]["reps"] = 12

	client.TravelTo(time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC))
	dest := client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, moved).
		AssertOK().JSON[workoutBody]()
	if len(dest.WorkoutExercises) != 0 {
		t.Errorf("destination exercises = %d, want 0 (slot stayed in source)", len(dest.WorkoutExercises))
	}
	if dest.UpdatedAt != destBefore.UpdatedAt {
		t.Errorf("destination updated_at moved %q -> %q, want unchanged", destBefore.UpdatedAt, dest.UpdatedAt)
	}

	sourceAfter := client.WithToken(token).GetJSON("/api/workouts/" + workoutID1).
		AssertOK().JSON[workoutBody]()
	if len(sourceAfter.WorkoutExercises) != 1 {
		t.Fatalf("source exercises = %d, want the slot still home", len(sourceAfter.WorkoutExercises))
	}
	gotSet := sourceAfter.WorkoutExercises[0].WorkoutSets[0]
	if gotSet.Reps == nil || *gotSet.Reps != 12 {
		t.Errorf("source set reps = %v, want the winning nested edit (12)", gotSet.Reps)
	}
	if sourceAfter.UpdatedAt == source.UpdatedAt {
		t.Errorf("source updated_at = %q, want advanced by the set edit under it", sourceAfter.UpdatedAt)
	}
}

// S5 regression, standalone path: moving an embedded set from
// another workout's slot through PUT /workout-exercises/{id}
// bumps the set's source workout too.
func TestStandaloneExerciseSetMoveBumpsSourceWorkout(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	slotA := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T09:30:00Z", []map[string]any{})
	payloadA := liftWorkoutPayload("2026-12-09T09:30:00Z")
	payloadA["workout_exercises"] = []map[string]any{slotA}
	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, payloadA).AssertCreated()

	slotB := exercisePayload(slotID2, workoutID3, libraryExID1, "2026-12-09T09:30:00Z", []map[string]any{
		setPayload(setID3, slotID2, "2026-12-09T09:30:00Z"),
	})
	payloadB := liftWorkoutPayload("2026-12-09T09:30:00Z")
	payloadB["id"] = workoutID3
	payloadB["workout_exercises"] = []map[string]any{slotB}
	sourceB := client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, payloadB).
		AssertCreated().JSON[workoutBody]()

	movedSlot := exercisePayload(slotID1, workoutID1, libraryExID1, "2026-12-09T10:30:00Z", []map[string]any{
		setPayload(setID3, slotID1, "2026-12-09T10:30:00Z"),
	})
	client.TravelTo(time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/workout-exercises/"+slotID1, movedSlot).AssertOK()

	sourceAfter := client.WithToken(token).GetJSON("/api/workouts/" + workoutID3).
		AssertOK().JSON[workoutBody]()
	if sourceAfter.UpdatedAt == sourceB.UpdatedAt {
		t.Errorf("source updated_at = %q after embedded set move, want advanced", sourceAfter.UpdatedAt)
	}
	if len(sourceAfter.WorkoutExercises) != 1 || len(sourceAfter.WorkoutExercises[0].WorkoutSets) != 0 {
		t.Errorf("source after set move = %+v, want slot with no sets", sourceAfter.WorkoutExercises)
	}
	destAfter := client.WithToken(token).GetJSON("/api/workouts/" + workoutID1).
		AssertOK().JSON[workoutBody]()
	if len(destAfter.WorkoutExercises) != 1 || len(destAfter.WorkoutExercises[0].WorkoutSets) != 1 {
		t.Errorf("destination after set move = %+v, want slot holding the moved set", destAfter.WorkoutExercises)
	}
}

// S3 regression: an aggregate PUT that introduces a brand-new
// exercise slot while moving an existing set into it must lock
// the set's source workout too. Before the fix the pre-lock scan
// skipped the new slot's sets, ownership validation then failed
// every retry, and the write 500'd with no concurrency involved.
func TestWorkoutNewExerciseCarryingExistingSet(t *testing.T) {
	client, token := workoutsClient(t)
	createLibraryExercise(t, client, libraryExID1, "Bench Press")

	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	source := client.WithToken(token).PutJSON("/api/workouts/"+workoutID1, liftWorkoutPayload("2026-12-09T09:30:00Z")).
		AssertCreated().JSON[workoutBody]()
	emptyB := liftWorkoutPayload("2026-12-09T09:30:00Z")
	emptyB["id"] = workoutID3
	emptyB["workout_exercises"] = []map[string]any{}
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, emptyB).AssertCreated()

	// B gains a brand-new slot (slotID2) carrying setID1, moved
	// out of A's slotID1 with a strictly newer set write.
	payload := liftWorkoutPayload("2026-12-09T10:30:00Z")
	payload["id"] = workoutID3
	payload["title"] = "Destination"
	slot := payload["workout_exercises"].([]map[string]any)[0]
	slot["id"] = slotID2
	slot["workout_id"] = workoutID3
	slot["workout_sets"] = []map[string]any{
		setPayload(setID1, slotID2, "2026-12-09T10:30:00Z"),
	}

	client.TravelTo(time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC))
	dest := client.WithToken(token).PutJSON("/api/workouts/"+workoutID3, payload).
		AssertOK().JSON[workoutBody]()
	if len(dest.WorkoutExercises) != 1 || dest.WorkoutExercises[0].ID != slotID2 {
		t.Fatalf("destination exercises = %+v, want the new slot", dest.WorkoutExercises)
	}
	if len(dest.WorkoutExercises[0].WorkoutSets) != 1 || dest.WorkoutExercises[0].WorkoutSets[0].ID != setID1 {
		t.Errorf("new slot sets = %+v, want the moved set", dest.WorkoutExercises[0].WorkoutSets)
	}

	sourceAfter := client.WithToken(token).GetJSON("/api/workouts/" + workoutID1).
		AssertOK().JSON[workoutBody]()
	if sourceAfter.UpdatedAt == source.UpdatedAt {
		t.Errorf("source updated_at = %q after set move into new slot, want advanced", sourceAfter.UpdatedAt)
	}
	if len(sourceAfter.WorkoutExercises) != 1 || len(sourceAfter.WorkoutExercises[0].WorkoutSets) != 1 {
		t.Errorf("source sets after move = %+v, want one remaining set", sourceAfter.WorkoutExercises)
	}
}
