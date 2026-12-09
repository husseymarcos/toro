package feature_test

import (
	"math"
	"testing"
	"time"
	"uuid"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
)

type summaryBody struct {
	WorkoutID         string                `json:"workout_id"`
	Discipline        string                `json:"discipline"`
	Title             string                `json:"title"`
	TotalVolumeKg     *float64              `json:"total_volume_kg"`
	MuscleGroupVolume []summaryMuscleVolume `json:"muscle_group_volume"`
	MuscleSets        map[string]float64    `json:"muscle_sets"`
	PersonalRecords   []summaryPR           `json:"personal_records"`
	EstimatedOneRM    []summaryEstimate     `json:"estimated_one_rm"`
	E1RM              map[string]float64    `json:"e1rm"`
	WeekMuscleSets    map[string]float64    `json:"week_muscle_sets"`
	TotalDistanceM    *float64              `json:"total_distance_m"`
	AvgPaceSecKm      *float64              `json:"avg_pace_sec_km"`
}

type summaryMuscleVolume struct {
	PrimaryMuscle string  `json:"primary_muscle"`
	VolumeKg      float64 `json:"volume_kg"`
	Sets          int64   `json:"sets"`
}

type summaryPR struct {
	ExerciseID   string   `json:"exercise_id"`
	ExerciseName string   `json:"exercise_name"`
	Metric       string   `json:"metric"`
	Value        float64  `json:"value"`
	WeightKg     *float64 `json:"weight_kg"`
}

type summaryEstimate struct {
	ExerciseID     string  `json:"exercise_id"`
	ExerciseName   string  `json:"exercise_name"`
	Estimated1RMKg float64 `json:"estimated_1rm_kg"`
}

func summaryClose(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

func summaryMuscleSetsEqual(t *testing.T, label string, got, want map[string]float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v, want %v", label, got, want)
		return
	}
	for muscle, value := range want {
		summaryClose(t, label+"["+muscle+"]", got[muscle], value)
	}
}

func createSummaryExercise(t *testing.T, client *laraveltest.Client, id, name, primary string, secondaries []string) {
	t.Helper()

	parsed, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("parse exercise id: %v", err)
	}
	row := models.Exercise{
		ID:              parsed,
		Name:            name,
		PrimaryMuscle:   primary,
		ClientUpdatedAt: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC),
	}
	if secondaries != nil {
		row.SecondaryMuscles = &db.JSON[[]string]{V: secondaries}
	}
	if err := model.Create(client.Context(), &row); err != nil {
		t.Fatalf("create library exercise: %v", err)
	}
}

type summarySetSpec struct {
	setType string
	weight  float64
	reps    int64
	planned bool // completed_at stays null: prescribed but unperformed
}

// summaryLiftPayload builds one completed lift workout PUT body on
// scheduledDate with one slot per exercise spec, sets in spec order.
func summaryLiftPayload(workoutID, scheduledDate, clientUpdatedAt string, slots []summarySlotSpec) map[string]any {
	exercises := []map[string]any{}
	for _, slot := range slots {
		sets := []map[string]any{}
		for i, set := range slot.sets {
			var completedAt any
			if !set.planned {
				completedAt = scheduledDate + "T09:00:00Z"
			}
			sets = append(sets, map[string]any{
				"id":                  uuid.New().String(),
				"workout_exercise_id": slot.slotID,
				"set_index":           i,
				"set_type":            set.setType,
				"weight_kg":           set.weight,
				"reps":                set.reps,
				"rir":                 nil,
				"completed_at":        completedAt,
				"client_updated_at":   clientUpdatedAt,
			})
		}
		exercises = append(exercises, map[string]any{
			"id":                slot.slotID,
			"workout_id":        workoutID,
			"exercise_id":       slot.exerciseID,
			"order_index":       slot.order,
			"superset_group":    nil,
			"target_sets":       nil,
			"target_rep_min":    nil,
			"target_rep_max":    nil,
			"target_rir":        nil,
			"rest_sec":          nil,
			"workout_sets":      sets,
			"client_updated_at": clientUpdatedAt,
		})
	}

	return map[string]any{
		"id":                workoutID,
		"block_id":          nil,
		"discipline":        "lift",
		"title":             "Summary Lift",
		"scheduled_date":    scheduledDate,
		"status":            "completed",
		"started_at":        scheduledDate + "T08:00:00Z",
		"ended_at":          scheduledDate + "T09:00:00Z",
		"duration_sec":      3600,
		"rpe":               nil,
		"notes":             nil,
		"external_source":   nil,
		"external_id":       nil,
		"shoe_id":           nil,
		"workout_exercises": exercises,
		"endurance_steps":   []map[string]any{},
		"client_updated_at": clientUpdatedAt,
	}
}

type summarySlotSpec struct {
	slotID     string
	exerciseID string
	order      int
	sets       []summarySetSpec
}

func summaryPutRaw(t *testing.T, client *laraveltest.Client, token, workoutID string, payload map[string]any) {
	t.Helper()
	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	res := client.WithToken(token).PutJSON("/api/workouts/"+workoutID, payload)
	if res.Status != 200 && res.Status != 201 {
		t.Fatalf("PUT workout %s = status %d body %s, want 200 or 201", workoutID, res.Status, res.Body)
	}
}

func summaryPutLift(t *testing.T, client *laraveltest.Client, token, workoutID, scheduledDate string, slots []summarySlotSpec) {
	t.Helper()
	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	res := client.WithToken(token).PutJSON("/api/workouts/"+workoutID,
		summaryLiftPayload(workoutID, scheduledDate, "2026-12-09T09:30:00Z", slots))
	if res.Status != 200 && res.Status != 201 {
		t.Fatalf("PUT workout %s = status %d body %s, want 200 or 201", workoutID, res.Status, res.Body)
	}
}

func summaryGet(t *testing.T, client *laraveltest.Client, token, workoutID string) summaryBody {
	t.Helper()
	return client.WithToken(token).GetJSON("/api/workouts/" + workoutID + "/summary").
		AssertOK().JSON[summaryBody]()
}

func summaryFindPR(body summaryBody, exerciseID, metric string) *summaryPR {
	for i := range body.PersonalRecords {
		if body.PersonalRecords[i].ExerciseID == exerciseID && body.PersonalRecords[i].Metric == metric {
			return &body.PersonalRecords[i]
		}
	}

	return nil
}

const (
	summaryBenchID = "d1111111-1111-4111-8111-111111111111"
	summarySquatID = "d2222222-2222-4222-8222-222222222222"
	summaryWPrev   = "e3333333-3333-4333-8333-333333333333"
	summaryWMon    = "e1111111-1111-4111-8111-111111111111"
	summaryWWed    = "e2222222-2222-4222-8222-222222222222"
)

func TestWorkoutSummaryVolumeWarmupAndSecondaryWeighting(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", []string{"Triceps", "Anterior Deltoid"})
	slotID := uuid.New().String()

	summaryPutLift(t, client, token, summaryWWed, "2026-12-09", []summarySlotSpec{{
		slotID: slotID, exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{
			{"warmup", 40, 8, false},
			{"working", 60, 8, false},
			{"working", 62.5, 6, false},
		},
	}})

	body := summaryGet(t, client, token, summaryWWed)
	if body.WorkoutID != summaryWWed || body.Discipline != "lift" {
		t.Errorf("summary identity = %q/%q, want %s/lift", body.WorkoutID, body.Discipline, summaryWWed)
	}
	if body.TotalVolumeKg == nil {
		t.Fatal("total_volume_kg = nil, want 855 for a lift")
	}
	summaryClose(t, "total_volume_kg (warm-up 40x8 excluded)", *body.TotalVolumeKg, 855)

	if len(body.MuscleGroupVolume) != 1 {
		t.Fatalf("muscle_group_volume = %+v, want one Chest entry", body.MuscleGroupVolume)
	}
	chest := body.MuscleGroupVolume[0]
	if chest.PrimaryMuscle != "Chest" || chest.Sets != 2 {
		t.Errorf("muscle_group_volume[0] = %+v, want Chest with 2 working sets", chest)
	}
	summaryClose(t, "Chest volume_kg", chest.VolumeKg, 855)

	summaryMuscleSetsEqual(t, "muscle_sets", body.MuscleSets, map[string]float64{
		"Chest": 2, "Triceps": 1, "Anterior Deltoid": 1,
	})
	summaryMuscleSetsEqual(t, "week_muscle_sets (only workout this week)", body.WeekMuscleSets, map[string]float64{
		"Chest": 2, "Triceps": 1, "Anterior Deltoid": 1,
	})

	summaryClose(t, "e1rm[bench] (60x8 Epley)", body.E1RM[summaryBenchID], 76)
	if len(body.EstimatedOneRM) != 1 {
		t.Fatalf("estimated_one_rm = %+v, want one Bench Press entry", body.EstimatedOneRM)
	}
	summaryClose(t, "estimated_one_rm[0]", body.EstimatedOneRM[0].Estimated1RMKg, 76)

	// First-ever workout: every metric is a record, none from the
	// warm-up.
	if pr := summaryFindPR(body, summaryBenchID, "max_weight_kg"); pr == nil {
		t.Error("missing max_weight_kg PR on first workout")
	} else {
		summaryClose(t, "max_weight_kg PR (warm-up 40 excluded)", pr.Value, 62.5)
	}
	if pr := summaryFindPR(body, summaryBenchID, "estimated_one_rm_kg"); pr == nil {
		t.Error("missing estimated_one_rm_kg PR on first workout")
	} else {
		summaryClose(t, "estimated_one_rm_kg PR", pr.Value, 76)
	}
	if pr := summaryFindPR(body, summaryBenchID, "total_volume_kg"); pr == nil {
		t.Error("missing total_volume_kg PR on first workout")
	} else {
		summaryClose(t, "total_volume_kg PR", pr.Value, 855)
	}
	for _, weight := range []float64{60, 62.5} {
		found := false
		for _, pr := range body.PersonalRecords {
			if pr.Metric == "max_reps_at_weight" && pr.WeightKg != nil && *pr.WeightKg == weight {
				found = true
			}
		}
		if !found {
			t.Errorf("missing max_reps_at_weight PR at %vkg (records: %+v)", weight, body.PersonalRecords)
		}
	}
}

func TestWorkoutSummaryPRVersusPriorHistory(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", []string{"Triceps"})

	// Prior week: 60x8 (e1RM 76, volume 480).
	summaryPutLift(t, client, token, summaryWPrev, "2026-12-02", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 8, false}},
	}})
	// Current: 60x9 (e1RM 78) beats e1RM, reps at 60kg, and volume
	// (1020 > 480), but ties the heaviest weight.
	summaryPutLift(t, client, token, summaryWWed, "2026-12-09", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 9, false}, {"working", 60, 8, false}},
	}})

	body := summaryGet(t, client, token, summaryWWed)
	if pr := summaryFindPR(body, summaryBenchID, "max_weight_kg"); pr != nil {
		t.Errorf("max_weight_kg PR = %+v, want none (60kg ties prior best)", *pr)
	}
	if pr := summaryFindPR(body, summaryBenchID, "estimated_one_rm_kg"); pr == nil {
		t.Error("missing estimated_one_rm_kg PR (78 beats prior 76)")
	} else {
		summaryClose(t, "estimated_one_rm_kg PR", pr.Value, 78)
	}
	if pr := summaryFindPR(body, summaryBenchID, "total_volume_kg"); pr == nil {
		t.Error("missing total_volume_kg PR (1020 beats prior 480)")
	} else {
		summaryClose(t, "total_volume_kg PR", pr.Value, 1020)
	}
	repsPR := summaryFindPR(body, summaryBenchID, "max_reps_at_weight")
	if repsPR == nil {
		t.Error("missing max_reps_at_weight PR (9 reps beats prior 8 at 60kg)")
	} else {
		summaryClose(t, "max_reps_at_weight PR value", repsPR.Value, 9)
		if repsPR.WeightKg == nil {
			t.Error("max_reps_at_weight PR weight_kg = nil, want 60")
		} else {
			summaryClose(t, "max_reps_at_weight PR weight", *repsPR.WeightKg, 60)
		}
	}
}

func TestWorkoutSummaryWarmupExcludedFromPRs(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", nil)

	summaryPutLift(t, client, token, summaryWWed, "2026-12-09", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{
			{"warmup", 100, 1, false},
			{"working", 50, 5, false},
			{"working", 90, 10, true},
		},
	}})

	body := summaryGet(t, client, token, summaryWWed)
	if body.TotalVolumeKg == nil {
		t.Fatal("total_volume_kg = nil, want 250")
	}
	summaryClose(t, "total_volume_kg (warm-up 100x1 excluded)", *body.TotalVolumeKg, 250)
	summaryClose(t, "e1rm[bench] (50x5 only)", body.E1RM[summaryBenchID], 50*(1+5.0/30))
	for _, pr := range body.PersonalRecords {
		if math.Abs(pr.Value-100) < 1e-9 || math.Abs(pr.Value-90) < 1e-9 {
			t.Errorf("record %+v came from the warm-up or unperformed set, want performed working sets only", pr)
		}
	}
	if pr := summaryFindPR(body, summaryBenchID, "max_weight_kg"); pr == nil {
		t.Error("missing max_weight_kg PR")
	} else {
		summaryClose(t, "max_weight_kg PR", pr.Value, 50)
	}
}

func TestWorkoutSummaryWeekMuscleSets(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", []string{"Triceps"})
	createSummaryExercise(t, client, summarySquatID, "Back Squat", "Quadriceps", []string{"Glutes", "Calves"})

	// Sunday 2026-12-06 closes ISO week 49: must not count toward
	// the week-50 summary.
	summaryPutLift(t, client, token, summaryWPrev, "2026-12-06", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 8, false}, {"working", 60, 8, false}, {"working", 60, 8, false}},
	}})
	// Monday 2026-12-07 opens week 50: two bench sets count.
	summaryPutLift(t, client, token, summaryWMon, "2026-12-07", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 8, false}, {"working", 60, 8, false}},
	}})
	// Wednesday 2026-12-09: one bench set plus one squat set.
	summaryPutLift(t, client, token, summaryWWed, "2026-12-09", []summarySlotSpec{
		{
			slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
			sets: []summarySetSpec{{"working", 60, 8, false}},
		},
		{
			slotID: uuid.New().String(), exerciseID: summarySquatID, order: 1,
			sets: []summarySetSpec{{"working", 80, 5, false}},
		},
	})

	body := summaryGet(t, client, token, summaryWWed)
	summaryMuscleSetsEqual(t, "muscle_sets (Wednesday only)", body.MuscleSets, map[string]float64{
		"Chest": 1, "Triceps": 0.5, "Quadriceps": 1, "Glutes": 0.5, "Calves": 0.5,
	})
	summaryMuscleSetsEqual(t, "week_muscle_sets (Mon+Wed, not Sun)", body.WeekMuscleSets, map[string]float64{
		"Chest": 3, "Triceps": 1.5, "Quadriceps": 1, "Glutes": 0.5, "Calves": 0.5,
	})
}

func TestWorkoutSummaryNotFoundAndUnauthorized(t *testing.T) {
	client, token := workoutsClient(t)

	res := client.WithToken(token).GetJSON("/api/workouts/" + uuid.New().String() + "/summary")
	res.AssertNotFound()
	errBody := res.JSON[workoutsErrorBody]()
	if errBody.Error.Code != "not_found" {
		t.Errorf("404 body = %+v, want code not_found", errBody.Error)
	}

	client.GetJSON("/api/workouts/" + summaryWWed + "/summary").AssertUnauthorized()
	client.WithToken("toro_invalid").GetJSON("/api/workouts/" + summaryWWed + "/summary").AssertUnauthorized()
}

func TestWorkoutSummaryRunWorkoutHasNoStrengthData(t *testing.T) {
	client, token := workoutsClient(t)

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, runWorkoutPayload("2026-12-09T09:30:00Z")).AssertCreated()

	raw := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2 + "/summary").
		AssertOK().JSON[map[string]any]()
	if raw["discipline"] != "run" {
		t.Errorf("summary discipline = %v, want run", raw["discipline"])
	}
	if raw["total_volume_kg"] != nil {
		t.Errorf("total_volume_kg = %v, want null for a run", raw["total_volume_kg"])
	}
	for _, key := range []string{"muscle_group_volume", "personal_records", "estimated_one_rm"} {
		items, ok := raw[key].([]any)
		if !ok {
			t.Errorf("%s = %v (%T), want an empty array", key, raw[key], raw[key])
			continue
		}
		if len(items) != 0 {
			t.Errorf("%s = %v entries, want empty for a run", key, len(items))
		}
	}
	for _, key := range []string{"muscle_sets", "e1rm", "week_muscle_sets"} {
		items, ok := raw[key].(map[string]any)
		if !ok {
			t.Errorf("%s = %v (%T), want an empty object", key, raw[key], raw[key])
			continue
		}
		if len(items) != 0 {
			t.Errorf("%s = %v, want empty for a run", key, items)
		}
	}
	if raw["total_distance_m"] != nil || raw["avg_pace_sec_km"] != nil {
		t.Errorf("distance/pace = %v/%v, want null without telemetry", raw["total_distance_m"], raw["avg_pace_sec_km"])
	}
}

func TestWorkoutSummaryLaterLiftDoesNotEraseEarlierPR(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", nil)
	laterID := "e4444444-4444-4444-8444-444444444444"

	// Earlier lift (Wed): 60x8 is its own record at the time.
	summaryPutLift(t, client, token, summaryWWed, "2026-12-09", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 8, false}},
	}})
	// Later, heavier lift (Fri): must not rewrite Wednesday's
	// history, but Wednesday is prior history for Friday.
	summaryPutLift(t, client, token, laterID, "2026-12-11", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 80, 8, false}},
	}})

	earlier := summaryGet(t, client, token, summaryWWed)
	if pr := summaryFindPR(earlier, summaryBenchID, "max_weight_kg"); pr == nil {
		t.Error("Wednesday max_weight_kg PR missing: later 80kg lift erased it")
	} else {
		summaryClose(t, "Wednesday max_weight_kg PR", pr.Value, 60)
	}

	later := summaryGet(t, client, token, laterID)
	if pr := summaryFindPR(later, summaryBenchID, "max_weight_kg"); pr == nil {
		t.Error("Friday max_weight_kg PR missing: Wednesday should be its prior history")
	} else {
		summaryClose(t, "Friday max_weight_kg PR", pr.Value, 80)
	}
}

func TestWorkoutSummaryDeletedPriorWorkoutDoesNotSuppressPR(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", nil)

	// Heavier lift last week, then deleted wholesale: its sets
	// stay live under the tombstone but must not suppress PRs.
	summaryPutLift(t, client, token, summaryWPrev, "2026-12-02", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 80, 5, false}},
	}})
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	client.WithToken(token).DeleteJSON("/api/workouts/" + summaryWPrev + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK()

	summaryPutLift(t, client, token, summaryWWed, "2026-12-09", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 8, false}},
	}})

	body := summaryGet(t, client, token, summaryWWed)
	if pr := summaryFindPR(body, summaryBenchID, "max_weight_kg"); pr == nil {
		t.Error("max_weight_kg PR missing: deleted heavier workout suppressed it")
	} else {
		summaryClose(t, "max_weight_kg PR", pr.Value, 60)
	}
}

func TestWorkoutSummarySameDayOrderingUsesEndedAt(t *testing.T) {
	client, token := workoutsClient(t)
	createSummaryExercise(t, client, summaryBenchID, "Bench Press", "Chest", nil)
	afternoonID := "e5555555-5555-4555-8555-555555555555"

	// Two lifts on one scheduled day without started_at: the
	// morning lift (heavier, ended 10:00) is prior history for
	// the afternoon lift (ended 16:00), never the reverse.
	morning := summaryLiftPayload(summaryWWed, "2026-12-09", "2026-12-09T09:30:00Z", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 80, 5, false}},
	}})
	morning["started_at"] = nil
	morning["ended_at"] = "2026-12-09T10:00:00Z"
	summaryPutRaw(t, client, token, summaryWWed, morning)

	afternoon := summaryLiftPayload(afternoonID, "2026-12-09", "2026-12-09T09:30:00Z", []summarySlotSpec{{
		slotID: uuid.New().String(), exerciseID: summaryBenchID, order: 0,
		sets: []summarySetSpec{{"working", 60, 8, false}},
	}})
	afternoon["started_at"] = nil
	afternoon["ended_at"] = "2026-12-09T16:00:00Z"
	summaryPutRaw(t, client, token, afternoonID, afternoon)

	afternoonBody := summaryGet(t, client, token, afternoonID)
	if pr := summaryFindPR(afternoonBody, summaryBenchID, "max_weight_kg"); pr != nil {
		t.Errorf("afternoon max_weight_kg PR = %+v, want none (same-day morning 80kg is prior history)", *pr)
	}
	morningBody := summaryGet(t, client, token, summaryWWed)
	if pr := summaryFindPR(morningBody, summaryBenchID, "max_weight_kg"); pr == nil {
		t.Error("morning max_weight_kg PR missing: afternoon lift must not erase it")
	} else {
		summaryClose(t, "morning max_weight_kg PR", pr.Value, 80)
	}
}
