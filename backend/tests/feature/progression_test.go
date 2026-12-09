package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/tests"
)

type progressionBody struct {
	ExerciseID        string   `json:"exercise_id"`
	ExerciseName      string   `json:"exercise_name"`
	CurrentWeightKg   *float64 `json:"current_weight_kg"`
	CurrentReps       *int64   `json:"current_reps"`
	SuggestedWeightKg *float64 `json:"suggested_weight_kg"`
	SuggestedRepMin   *int64   `json:"suggested_rep_min"`
	SuggestedRepMax   *int64   `json:"suggested_rep_max"`
	SuggestedRIR      *float64 `json:"suggested_rir"`
	Rationale         string   `json:"rationale"`
}

const (
	progExerciseID = "d1111111-1111-4111-8111-111111111111"
	progWorkoutID1 = "d2222222-2222-4222-8222-222222222222"
	progWorkoutID2 = "d3333333-3333-4333-8333-333333333333"
	progWorkoutID3 = "d4444444-4444-4444-8444-444444444444"
	progSlotID1    = "d5555555-5555-4555-8555-555555555555"
	progSlotID2    = "d6666666-6666-4666-8666-666666666666"
	progSlotID3    = "d7777777-7777-4777-8777-777777777777"
	progMissingID  = "d9999999-9999-4999-8999-999999999999"
)

var progClientTime = time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC)

type progSet struct {
	weight float64
	reps   int64
	rir    float64
}

func progPtrFloat(value float64) *float64 { return &value }
func progPtrInt(value int64) *int64       { return &value }

func createProgExercise(t *testing.T, client *laraveltest.Client, id, name, equipment string) {
	t.Helper()

	parsed, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("parse progression exercise id: %v", err)
	}
	row := models.Exercise{
		ID:              parsed,
		Name:            name,
		PrimaryMuscle:   "Chest",
		Equipment:       &equipment,
		ClientUpdatedAt: progClientTime,
	}
	if err := model.Create(client.Context(), &row); err != nil {
		t.Fatalf("create progression exercise: %v", err)
	}
}

// createProgSession stores one workout with a single slot for
// the progression exercise and its working sets, directly via
// the models (the derived read only reads stored history).
func createProgSession(
	t *testing.T,
	client *laraveltest.Client,
	workoutID, slotID, exerciseID, scheduledDate, status string,
	startedAt *time.Time,
	repMin, repMax int64,
	targetRIR float64,
	sets []progSet,
) {
	t.Helper()

	ctx := client.Context()

	workoutParsed, err := uuid.Parse(workoutID)
	if err != nil {
		t.Fatalf("parse workout id: %v", err)
	}
	slotParsed, err := uuid.Parse(slotID)
	if err != nil {
		t.Fatalf("parse slot id: %v", err)
	}
	exerciseParsed, err := uuid.Parse(exerciseID)
	if err != nil {
		t.Fatalf("parse exercise id: %v", err)
	}
	var scheduled *date.Date
	if scheduledDate != "" {
		day, err := date.Parse(scheduledDate)
		if err != nil {
			t.Fatalf("parse scheduled date: %v", err)
		}
		scheduled = &day
	}

	workout := models.Workout{
		ID:              workoutParsed,
		Discipline:      models.DisciplineLift,
		Title:           "Progression Session",
		ScheduledDate:   scheduled,
		Status:          status,
		StartedAt:       startedAt,
		ClientUpdatedAt: progClientTime,
	}
	if err := model.Create(ctx, &workout); err != nil {
		t.Fatalf("create progression workout: %v", err)
	}

	slot := models.WorkoutExercise{
		ID:              slotParsed,
		WorkoutID:       workoutParsed,
		ExerciseID:      exerciseParsed,
		OrderIndex:      0,
		TargetSets:      progPtrInt(int64(len(sets))),
		TargetRepMin:    progPtrInt(repMin),
		TargetRepMax:    progPtrInt(repMax),
		TargetRIR:       progPtrFloat(targetRIR),
		ClientUpdatedAt: progClientTime,
	}
	if err := model.Create(ctx, &slot); err != nil {
		t.Fatalf("create progression slot: %v", err)
	}

	for i, set := range sets {
		completedAt := time.Date(2026, 12, 9, 8, 15, 0, 0, time.UTC)
		row := models.WorkoutSet{
			ID:                uuid.New(),
			WorkoutExerciseID: slotParsed,
			SetIndex:          int64(i),
			SetType:           models.SetTypeWorking,
			WeightKg:          progPtrFloat(set.weight),
			Reps:              progPtrInt(set.reps),
			RIR:               progPtrFloat(set.rir),
			CompletedAt:       &completedAt,
			ClientUpdatedAt:   progClientTime,
		}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatalf("create progression set %d: %v", i, err)
		}
	}
}

func progSuggestionPath(exerciseID string) string {
	return "/api/exercises/" + exerciseID + "/progression-suggestion"
}

func getProgression(t *testing.T, client *laraveltest.Client, token, exerciseID string) progressionBody {
	t.Helper()

	return client.WithToken(token).GetJSON(progSuggestionPath(exerciseID)).
		AssertOK().JSON[progressionBody]()
}

func checkProgressionShape(t *testing.T, body progressionBody, exerciseID string) {
	t.Helper()

	if body.ExerciseID != exerciseID {
		t.Errorf("exercise_id = %q, want %q", body.ExerciseID, exerciseID)
	}
	if body.SuggestedRepMin == nil || body.SuggestedRepMax == nil {
		t.Errorf("suggested rep range = %v-%v, want both present", body.SuggestedRepMin, body.SuggestedRepMax)
	}
	if body.SuggestedRIR == nil {
		t.Error("suggested_rir = nil, want a target RIR")
	}
	if body.Rationale == "" {
		t.Error("rationale is empty, want one explanatory sentence")
	}
	if strings.Contains(strings.TrimSuffix(body.Rationale, "."), ". ") {
		t.Errorf("rationale = %q, want exactly one sentence", body.Rationale)
	}
}

func TestProgressionRequiresAuth(t *testing.T) {
	client := tests.New(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")

	client.GetJSON(progSuggestionPath(progExerciseID)).
		AssertStatus(http.StatusUnauthorized)
	client.GetJSON("/api/exercises/" + progExerciseID + "/progression").
		AssertStatus(http.StatusUnauthorized)
}

func TestProgressionNotFound(t *testing.T) {
	client, token := workoutsClient(t)

	body := client.WithToken(token).GetJSON(progSuggestionPath(progMissingID)).
		AssertNotFound().JSON[workoutsErrorBody]()
	if body.Error.Code != "not_found" {
		t.Errorf("error code = %q, want not_found", body.Error.Code)
	}
}

func TestProgressionNoHistory(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")

	body := getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.ExerciseName != "Bench Press" {
		t.Errorf("exercise_name = %q, want Bench Press", body.ExerciseName)
	}
	if body.CurrentWeightKg != nil || body.CurrentReps != nil {
		t.Errorf("current = %v/%v, want nulls with no history", body.CurrentWeightKg, body.CurrentReps)
	}
	if body.SuggestedWeightKg != nil {
		t.Errorf("suggested_weight_kg = %v, want null with no history", *body.SuggestedWeightKg)
	}
	if *body.SuggestedRepMin != 8 || *body.SuggestedRepMax != 12 {
		t.Errorf("suggested range = %d-%d, want the 8-12 defaults", *body.SuggestedRepMin, *body.SuggestedRepMax)
	}
	if *body.SuggestedRIR != 2 {
		t.Errorf("suggested_rir = %v, want the default 2", *body.SuggestedRIR)
	}
	if !strings.Contains(body.Rationale, "No working sets logged yet") {
		t.Errorf("rationale = %q, want the no-history explanation", body.Rationale)
	}
}

func TestProgressionPlannedSlotSuppliesPrescriptionWithoutHistory(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")
	createProgSession(t, client, progWorkoutID3, progSlotID3, progExerciseID,
		"2026-12-12", models.WorkoutStatusPlanned, nil, 6, 8, 1, nil)

	body := getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.SuggestedWeightKg != nil {
		t.Errorf("suggested_weight_kg = %v, want null with no performed sets", *body.SuggestedWeightKg)
	}
	if *body.SuggestedRepMin != 6 || *body.SuggestedRepMax != 8 {
		t.Errorf("suggested range = %d-%d, want the planned 6-8", *body.SuggestedRepMin, *body.SuggestedRepMax)
	}
	if *body.SuggestedRIR != 1 {
		t.Errorf("suggested_rir = %v, want the planned target 1", *body.SuggestedRIR)
	}
}

func TestProgressionUnderRangeThenTopUsesLatestSession(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")

	createProgSession(t, client, progWorkoutID1, progSlotID1, progExerciseID,
		"2026-12-08", models.WorkoutStatusCompleted, nil, 6, 8, 1,
		[]progSet{{weight: 60, reps: 6, rir: 1}, {weight: 60, reps: 7, rir: 1}})

	body := getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.SuggestedWeightKg == nil || *body.SuggestedWeightKg != 60 {
		t.Errorf("under-range suggested_weight_kg = %v, want held 60", body.SuggestedWeightKg)
	}
	if body.CurrentWeightKg == nil || *body.CurrentWeightKg != 60 {
		t.Errorf("current_weight_kg = %v, want 60", body.CurrentWeightKg)
	}
	if body.CurrentReps == nil || *body.CurrentReps != 7 {
		t.Errorf("current_reps = %v, want last-set 7", body.CurrentReps)
	}
	if *body.SuggestedRepMin != 8 || *body.SuggestedRepMax != 8 {
		t.Errorf("suggested reps = %d-%d, want the one-more-rep aim 8-8", *body.SuggestedRepMin, *body.SuggestedRepMax)
	}
	if !strings.Contains(body.Rationale, "hold load and add reps") {
		t.Errorf("rationale = %q, want the build-reps explanation", body.Rationale)
	}

	// A newer session at the top of the range takes over: the
	// suggestion adds the barbell increment.
	createProgSession(t, client, progWorkoutID2, progSlotID2, progExerciseID,
		"2026-12-09", models.WorkoutStatusCompleted, nil, 6, 8, 1,
		[]progSet{{weight: 60, reps: 8, rir: 1}, {weight: 60, reps: 8, rir: 1}})

	body = getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.SuggestedWeightKg == nil || *body.SuggestedWeightKg != 62.5 {
		t.Errorf("at-top suggested_weight_kg = %v, want 62.5", body.SuggestedWeightKg)
	}
	if *body.SuggestedRepMin != 6 || *body.SuggestedRepMax != 6 {
		t.Errorf("suggested reps = %d-%d, want the reset bottom target 6-6", *body.SuggestedRepMin, *body.SuggestedRepMax)
	}
	if !strings.Contains(body.Rationale, "add 2.5 kg and reset") {
		t.Errorf("rationale = %q, want the load-up explanation", body.Rationale)
	}
}

func TestProgressionRIRTooHardReducesLoad(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")
	createProgSession(t, client, progWorkoutID1, progSlotID1, progExerciseID,
		"2026-12-08", models.WorkoutStatusCompleted, nil, 6, 8, 2,
		[]progSet{{weight: 60, reps: 6, rir: 0}, {weight: 60, reps: 6, rir: 0}})

	body := getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.SuggestedWeightKg == nil || *body.SuggestedWeightKg != 57.5 {
		t.Errorf("suggested_weight_kg = %v, want reduced 57.5", body.SuggestedWeightKg)
	}
	if !strings.Contains(body.Rationale, "at least 2 below the target of 2") {
		t.Errorf("rationale = %q, want the RIR-too-hard explanation", body.Rationale)
	}
}

func TestProgressionAliasMatchesCanonicalPath(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")

	canonical := getProgression(t, client, token, progExerciseID)
	alias := client.WithToken(token).GetJSON("/api/exercises/" + progExerciseID + "/progression").
		AssertOK().JSON[progressionBody]()

	if alias.ExerciseID != canonical.ExerciseID || alias.ExerciseName != canonical.ExerciseName ||
		alias.SuggestedWeightKg != nil || canonical.SuggestedWeightKg != nil ||
		alias.Rationale != canonical.Rationale ||
		*alias.SuggestedRepMin != *canonical.SuggestedRepMin ||
		*alias.SuggestedRepMax != *canonical.SuggestedRepMax ||
		*alias.SuggestedRIR != *canonical.SuggestedRIR {
		t.Errorf("alias = %+v, want same decision as canonical %+v", alias, canonical)
	}
}

func TestProgressionStartedSessionBeatsScheduledSession(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")

	// Dated but never started: under range, so it would hold load.
	createProgSession(t, client, progWorkoutID1, progSlotID1, progExerciseID,
		"2026-12-08", models.WorkoutStatusCompleted, nil, 6, 8, 1,
		[]progSet{{weight: 60, reps: 6, rir: 1}, {weight: 60, reps: 7, rir: 1}})

	// Undated but actually performed later: at the top, so it
	// loads up. Actual performance time must win over any
	// scheduled date.
	startedAt := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	createProgSession(t, client, progWorkoutID2, progSlotID2, progExerciseID,
		"", models.WorkoutStatusCompleted, &startedAt, 6, 8, 1,
		[]progSet{{weight: 60, reps: 8, rir: 1}, {weight: 60, reps: 8, rir: 1}})

	body := getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.SuggestedWeightKg == nil || *body.SuggestedWeightKg != 62.5 {
		t.Errorf("suggested_weight_kg = %v, want the started session's load-up 62.5", body.SuggestedWeightKg)
	}
}

func TestProgressionCombinesSlotsInLatestWorkout(t *testing.T) {
	client, token := workoutsClient(t)
	createProgExercise(t, client, progExerciseID, "Bench Press", "barbell")

	// One workout holding the same exercise in two slots: the
	// first slot tops out, the second falls short, and the
	// second carries different targets. Session history must
	// combine both slots, judged against the first slot's
	// prescription (slot order, first logged value per field).
	createProgSession(t, client, progWorkoutID1, progSlotID1, progExerciseID,
		"2026-12-08", models.WorkoutStatusCompleted, nil, 6, 8, 1,
		[]progSet{{weight: 60, reps: 8, rir: 1}, {weight: 60, reps: 8, rir: 1}})

	ctx := client.Context()
	workoutParsed, err := uuid.Parse(progWorkoutID1)
	if err != nil {
		t.Fatalf("parse workout id: %v", err)
	}
	exerciseParsed, err := uuid.Parse(progExerciseID)
	if err != nil {
		t.Fatalf("parse exercise id: %v", err)
	}
	slot2Parsed, err := uuid.Parse(progSlotID2)
	if err != nil {
		t.Fatalf("parse second slot id: %v", err)
	}
	second := models.WorkoutExercise{
		ID:              slot2Parsed,
		WorkoutID:       workoutParsed,
		ExerciseID:      exerciseParsed,
		OrderIndex:      1,
		TargetSets:      progPtrInt(1),
		TargetRepMin:    progPtrInt(6),
		TargetRepMax:    progPtrInt(10),
		TargetRIR:       progPtrFloat(2),
		ClientUpdatedAt: progClientTime,
	}
	if err := model.Create(ctx, &second); err != nil {
		t.Fatalf("create second slot: %v", err)
	}
	completedAt := time.Date(2026, 12, 9, 8, 15, 0, 0, time.UTC)
	shortSet := models.WorkoutSet{
		ID:                uuid.New(),
		WorkoutExerciseID: slot2Parsed,
		SetIndex:          0,
		SetType:           models.SetTypeWorking,
		WeightKg:          progPtrFloat(60),
		Reps:              progPtrInt(6),
		RIR:               progPtrFloat(1),
		CompletedAt:       &completedAt,
		ClientUpdatedAt:   progClientTime,
	}
	if err := model.Create(ctx, &shortSet); err != nil {
		t.Fatalf("create second slot set: %v", err)
	}

	body := getProgression(t, client, token, progExerciseID)
	checkProgressionShape(t, body, progExerciseID)
	if body.SuggestedWeightKg == nil || *body.SuggestedWeightKg != 60 {
		t.Errorf("suggested_weight_kg = %v, want held 60 (combined slots missed the ceiling)", body.SuggestedWeightKg)
	}
	if *body.SuggestedRepMin != 7 || *body.SuggestedRepMax != 7 {
		t.Errorf("suggested reps = %d-%d, want the combined last-reps aim 7-7", *body.SuggestedRepMin, *body.SuggestedRepMax)
	}
	if *body.SuggestedRIR != 1 {
		t.Errorf("suggested_rir = %v, want the first slot's target 1", *body.SuggestedRIR)
	}
}
