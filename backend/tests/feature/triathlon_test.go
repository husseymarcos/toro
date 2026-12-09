package feature_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"uuid"

	"app/bootstrap"
	"app/database/factories"
	"app/models"
	"app/tests"
)

// Triathlon response shapes (issue #61): the workout row carries
// fueling_notes plus the swim/bike fields, and brick workouts embed
// ordered brick_legs.
type triWorkoutBody struct {
	ID                   string    `json:"id"`
	Discipline           string    `json:"discipline"`
	Title                string    `json:"title"`
	FuelingNotes         *string   `json:"fueling_notes"`
	SwimPoolLengthM      *float64  `json:"swim_pool_length_m"`
	SwimEnvironment      *string   `json:"swim_environment"`
	SwimPaceSecPer100m   *float64  `json:"swim_pace_sec_per_100m"`
	BikeAvgPowerW        *float64  `json:"bike_avg_power_w"`
	BikeNormalizedPowerW *float64  `json:"bike_normalized_power_w"`
	BikeAvgCadenceRpm    *float64  `json:"bike_avg_cadence_rpm"`
	BikeEnvironment      *string   `json:"bike_environment"`
	BikeTSS              *float64  `json:"bike_tss"`
	BrickLegs            []legBody `json:"brick_legs"`
	CreatedAt            string    `json:"created_at"`
	UpdatedAt            string    `json:"updated_at"`
	DeletedAt            *string   `json:"deleted_at"`
	ClientUpdatedAt      string    `json:"client_updated_at"`
}

type legBody struct {
	ID                string  `json:"id"`
	WorkoutID         string  `json:"workout_id"`
	LegIndex          int64   `json:"leg_index"`
	Discipline        string  `json:"discipline"`
	TransitionTimeSec *int64  `json:"transition_time_sec"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
	DeletedAt         *string `json:"deleted_at"`
	ClientUpdatedAt   string  `json:"client_updated_at"`
}

const (
	brickWorkoutID = "66666666-6666-4666-8666-666666666666"
	swimWorkoutID  = "88888888-8888-4888-8888-888888888888"
	bikeWorkoutID  = "77777777-7777-4777-8777-777777777777"
	brickLegID1    = "d1111111-1111-4111-8111-111111111111"
	brickLegID2    = "d2222222-2222-4222-8222-222222222222"
)

func legPayload(id, workoutID string, legIndex int64, discipline string, transitionSec *int64, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                  id,
		"workout_id":          workoutID,
		"leg_index":           legIndex,
		"discipline":          discipline,
		"transition_time_sec": transitionSec,
		"client_updated_at":   clientUpdatedAt,
	}
}

func brickWorkoutPayload(clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                brickWorkoutID,
		"block_id":          nil,
		"discipline":        "brick",
		"title":             "Sunday Brick: 90k Ride + 10k Run",
		"scheduled_date":    "2026-12-13",
		"status":            "completed",
		"started_at":        "2026-12-13T07:00:00Z",
		"ended_at":          "2026-12-13T10:32:00Z",
		"duration_sec":      12720,
		"rpe":               7.0,
		"notes":             nil,
		"fueling_notes":     "2x750ml bottles + 3 gels at 45/90/135 min; 500ml electrolyte on the run.",
		"external_source":   nil,
		"external_id":       nil,
		"shoe_id":           nil,
		"workout_exercises": []map[string]any{},
		"endurance_steps":   []map[string]any{},
		"brick_legs": []map[string]any{
			legPayload(brickLegID1, brickWorkoutID, 0, "bike", nil, clientUpdatedAt),
			legPayload(brickLegID2, brickWorkoutID, 1, "run", i64(120), clientUpdatedAt),
		},
		"client_updated_at": clientUpdatedAt,
	}
}

func swimWorkoutPayload(clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                     swimWorkoutID,
		"block_id":               nil,
		"discipline":             "swim",
		"title":                  "Easy Pool Aerobic",
		"scheduled_date":         "2026-12-10",
		"status":                 "completed",
		"duration_sec":           2700,
		"rpe":                    4.0,
		"fueling_notes":          nil,
		"swim_pool_length_m":     25.0,
		"swim_environment":       "pool",
		"swim_pace_sec_per_100m": 135.0,
		"workout_exercises":      []map[string]any{},
		"endurance_steps":        []map[string]any{},
		"brick_legs":             []map[string]any{},
		"client_updated_at":      clientUpdatedAt,
	}
}

func bikeWorkoutPayload(clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                      bikeWorkoutID,
		"block_id":                nil,
		"discipline":              "bike",
		"title":                   "Sweet-Spot 3x20",
		"scheduled_date":          "2026-12-11",
		"status":                  "completed",
		"duration_sec":            5400,
		"rpe":                     8.0,
		"fueling_notes":           "1 bidon/h; gel at 60 min.",
		"swim_pool_length_m":      nil,
		"bike_avg_power_w":        210.0,
		"bike_normalized_power_w": 225.0,
		"bike_avg_cadence_rpm":    88.0,
		"bike_environment":        "indoor",
		"bike_tss":                142.5,
		"workout_exercises":       []map[string]any{},
		"endurance_steps":         []map[string]any{},
		"brick_legs":              []map[string]any{},
		"client_updated_at":       clientUpdatedAt,
	}
}

func TestBrickWorkoutRoundTripsBothLegs(t *testing.T) {
	client, token := workoutsClient(t)

	client.TravelTo(time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC))
	body := client.WithToken(token).PutJSON("/api/workouts/"+brickWorkoutID, brickWorkoutPayload("2026-12-13T09:30:00Z")).
		AssertCreated().JSON[triWorkoutBody]()
	if body.Discipline != "brick" {
		t.Errorf("discipline = %q, want brick", body.Discipline)
	}
	if body.FuelingNotes == nil || *body.FuelingNotes == "" {
		t.Errorf("fueling_notes = %v, want the recorded notes", body.FuelingNotes)
	}
	if len(body.BrickLegs) != 2 {
		t.Fatalf("brick_legs = %d entries, want both legs", len(body.BrickLegs))
	}
	bikeLeg, runLeg := body.BrickLegs[0], body.BrickLegs[1]
	if bikeLeg.LegIndex != 0 || bikeLeg.Discipline != "bike" || bikeLeg.TransitionTimeSec != nil {
		t.Errorf("first leg = %+v, want leg 0 bike with no transition", bikeLeg)
	}
	if runLeg.LegIndex != 1 || runLeg.Discipline != "run" || runLeg.TransitionTimeSec == nil || *runLeg.TransitionTimeSec != 120 {
		t.Errorf("second leg = %+v, want leg 1 run with a 120s transition", runLeg)
	}
	if bikeLeg.WorkoutID != brickWorkoutID || runLeg.WorkoutID != brickWorkoutID {
		t.Errorf("leg parents = %q/%q, want the brick workout", bikeLeg.WorkoutID, runLeg.WorkoutID)
	}

	// GET returns the same aggregate in leg order, and the raw
	// contract shape always carries brick_legs.
	raw := client.WithToken(token).GetJSON("/api/workouts/" + brickWorkoutID).
		AssertOK().JSON[map[string]any]()
	if _, ok := raw["brick_legs"]; !ok {
		t.Error("GET brick missing required brick_legs key")
	}
	legs := raw["brick_legs"].([]any)
	if len(legs) != 2 {
		t.Fatalf("GET brick_legs = %d entries, want 2", len(legs))
	}
	if legs[0].(map[string]any)["discipline"] != "bike" || legs[1].(map[string]any)["discipline"] != "run" {
		t.Errorf("GET leg order = %v, want bike then run", legs)
	}

	// A filtered calendar pull sees the brick workout too.
	rows := client.WithToken(token).GetJSON("/api/workouts?discipline=brick").
		AssertOK().JSON[[]triWorkoutBody]()
	if len(rows) != 1 || len(rows[0].BrickLegs) != 2 {
		t.Errorf("discipline=brick pull = %+v, want one brick with both legs", rows)
	}
}

func TestSwimAndBikeFieldsRoundTrip(t *testing.T) {
	client, token := workoutsClient(t)

	swim := client.WithToken(token).PutJSON("/api/workouts/"+swimWorkoutID, swimWorkoutPayload("2026-12-10T09:30:00Z")).
		AssertCreated().JSON[triWorkoutBody]()
	if swim.SwimPoolLengthM == nil || *swim.SwimPoolLengthM != 25 {
		t.Errorf("swim_pool_length_m = %v, want 25", swim.SwimPoolLengthM)
	}
	if swim.SwimEnvironment == nil || *swim.SwimEnvironment != "pool" {
		t.Errorf("swim_environment = %v, want pool", swim.SwimEnvironment)
	}
	if swim.SwimPaceSecPer100m == nil || *swim.SwimPaceSecPer100m != 135 {
		t.Errorf("swim_pace_sec_per_100m = %v, want 135", swim.SwimPaceSecPer100m)
	}
	if len(swim.BrickLegs) != 0 {
		t.Errorf("swim brick_legs = %v, want empty", swim.BrickLegs)
	}

	bike := client.WithToken(token).PutJSON("/api/workouts/"+bikeWorkoutID, bikeWorkoutPayload("2026-12-11T09:30:00Z")).
		AssertCreated().JSON[triWorkoutBody]()
	if bike.BikeAvgPowerW == nil || *bike.BikeAvgPowerW != 210 {
		t.Errorf("bike_avg_power_w = %v, want 210", bike.BikeAvgPowerW)
	}
	if bike.BikeNormalizedPowerW == nil || *bike.BikeNormalizedPowerW != 225 {
		t.Errorf("bike_normalized_power_w = %v, want 225", bike.BikeNormalizedPowerW)
	}
	if bike.BikeAvgCadenceRpm == nil || *bike.BikeAvgCadenceRpm != 88 {
		t.Errorf("bike_avg_cadence_rpm = %v, want 88", bike.BikeAvgCadenceRpm)
	}
	if bike.BikeEnvironment == nil || *bike.BikeEnvironment != "indoor" {
		t.Errorf("bike_environment = %v, want indoor", bike.BikeEnvironment)
	}
	if bike.BikeTSS == nil || *bike.BikeTSS != 142.5 {
		t.Errorf("bike_tss = %v, want 142.5", bike.BikeTSS)
	}
	if bike.FuelingNotes == nil || *bike.FuelingNotes != "1 bidon/h; gel at 60 min." {
		t.Errorf("bike fueling_notes = %v, want the recorded notes", bike.FuelingNotes)
	}

	// Open-water swim: no pool length, environment records it.
	openWater := swimWorkoutPayload("2026-12-10T10:30:00Z")
	openWater["swim_pool_length_m"] = nil
	openWater["swim_environment"] = "open_water"
	body := client.WithToken(token).PutJSON("/api/workouts/"+swimWorkoutID, openWater).
		AssertOK().JSON[triWorkoutBody]()
	if body.SwimPoolLengthM != nil {
		t.Errorf("open-water pool length = %v, want null", body.SwimPoolLengthM)
	}
	if body.SwimEnvironment == nil || *body.SwimEnvironment != "open_water" {
		t.Errorf("open-water environment = %v, want open_water", body.SwimEnvironment)
	}
}

func TestBrickLegsAbsentLeavesStoredLegsAndEmptyTombstones(t *testing.T) {
	client, token := workoutsClient(t)
	path := "/api/workouts/" + brickWorkoutID

	client.TravelTo(time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path, brickWorkoutPayload("2026-12-13T09:30:00Z")).AssertCreated()

	// A newer write that omits brick_legs (a pre-triathlon client)
	// leaves the stored legs untouched.
	withoutLegs := brickWorkoutPayload("2026-12-13T10:30:00Z")
	delete(withoutLegs, "brick_legs")
	body := client.WithToken(token).PutJSON(path, withoutLegs).AssertOK().JSON[triWorkoutBody]()
	if len(body.BrickLegs) != 2 {
		t.Fatalf("legs after absent brick_legs = %d, want 2 (untouched)", len(body.BrickLegs))
	}

	// A present empty array with a newer write tombstones both
	// legs; the tombstones delta-pull under the legs endpoint.
	emptied := brickWorkoutPayload("2026-12-13T11:30:00Z")
	emptied["brick_legs"] = []map[string]any{}
	body = client.WithToken(token).PutJSON(path, emptied).AssertOK().JSON[triWorkoutBody]()
	if len(body.BrickLegs) != 0 {
		t.Errorf("legs after winning empty brick_legs = %d, want 0", len(body.BrickLegs))
	}
	legs := client.WithToken(token).GetJSON("/api/brick-legs?updated_since=2026-12-13T00:00:00Z").
		AssertOK().JSON[[]legBody]()
	found := map[string]bool{}
	for _, leg := range legs {
		if leg.DeletedAt != nil {
			found[leg.ID] = true
		}
	}
	if !found[brickLegID1] || !found[brickLegID2] {
		t.Errorf("brick-leg delta pull = %+v, want tombstones for both legs", legs)
	}
}

func TestBrickLegStandaloneEndpoints(t *testing.T) {
	client, token := workoutsClient(t)

	// The parent brick workout exists (legs start empty).
	parent := brickWorkoutPayload("2026-12-13T09:30:00Z")
	parent["brick_legs"] = []map[string]any{}
	client.WithToken(token).PutJSON("/api/workouts/"+brickWorkoutID, parent).AssertCreated()

	legPath := "/api/brick-legs/" + brickLegID1
	body := client.WithToken(token).PutJSON(legPath, legPayload(brickLegID1, brickWorkoutID, 0, "bike", nil, "2026-12-13T09:45:00Z")).
		AssertCreated().JSON[legBody]()
	if body.Discipline != "bike" || body.LegIndex != 0 {
		t.Errorf("created leg = %+v, want leg 0 bike", body)
	}

	// A newer standalone write replaces the leg in full.
	body = client.WithToken(token).PutJSON(legPath, legPayload(brickLegID1, brickWorkoutID, 0, "bike", i64(30), "2026-12-13T10:00:00Z")).
		AssertOK().JSON[legBody]()
	if body.TransitionTimeSec == nil || *body.TransitionTimeSec != 30 {
		t.Errorf("replaced leg transition = %v, want 30", body.TransitionTimeSec)
	}

	// The leg shows up nested on the parent workout.
	workout := client.WithToken(token).GetJSON("/api/workouts/" + brickWorkoutID).
		AssertOK().JSON[triWorkoutBody]()
	if len(workout.BrickLegs) != 1 || workout.BrickLegs[0].ID != brickLegID1 {
		t.Errorf("parent legs = %+v, want the standalone leg nested", workout.BrickLegs)
	}

	// Winning delete tombstones; GET still returns the row.
	body = client.WithToken(token).DeleteJSON(legPath + "?client_updated_at=2026-12-13T10:15:00Z").
		AssertOK().JSON[legBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted leg deleted_at = null, want a tombstone")
	}
	body = client.WithToken(token).GetJSON(legPath).AssertOK().JSON[legBody]()
	if body.DeletedAt == nil {
		t.Error("GET deleted leg deleted_at = null, want the tombstone")
	}
}

func TestTriathlonValidationErrorsUseContractShape(t *testing.T) {
	client, token := workoutsClient(t)

	cases := []struct {
		name    string
		payload func() map[string]any
		path    string
		field   string
	}{
		{"invalid swim environment", func() map[string]any {
			p := swimWorkoutPayload("2026-12-10T09:30:00Z")
			p["swim_environment"] = "lake"

			return p
		}, "/api/workouts/" + swimWorkoutID, "swim_environment"},
		{"zero pool length", func() map[string]any {
			p := swimWorkoutPayload("2026-12-10T09:30:00Z")
			p["swim_pool_length_m"] = 0.0

			return p
		}, "/api/workouts/" + swimWorkoutID, "swim_pool_length_m"},
		{"zero swim pace", func() map[string]any {
			p := swimWorkoutPayload("2026-12-10T09:30:00Z")
			p["swim_pace_sec_per_100m"] = 0.0

			return p
		}, "/api/workouts/" + swimWorkoutID, "swim_pace_sec_per_100m"},
		{"invalid bike environment", func() map[string]any {
			p := bikeWorkoutPayload("2026-12-11T09:30:00Z")
			p["bike_environment"] = "garage"

			return p
		}, "/api/workouts/" + bikeWorkoutID, "bike_environment"},
		{"negative bike power", func() map[string]any {
			p := bikeWorkoutPayload("2026-12-11T09:30:00Z")
			p["bike_avg_power_w"] = -5.0

			return p
		}, "/api/workouts/" + bikeWorkoutID, "bike_avg_power_w"},
		{"negative bike tss", func() map[string]any {
			p := bikeWorkoutPayload("2026-12-11T09:30:00Z")
			p["bike_tss"] = -1.0

			return p
		}, "/api/workouts/" + bikeWorkoutID, "bike_tss"},
		{"swim leg on a brick", func() map[string]any {
			p := brickWorkoutPayload("2026-12-13T09:30:00Z")
			legs := p["brick_legs"].([]map[string]any)
			legs[0]["discipline"] = "swim"

			return p
		}, "/api/workouts/" + brickWorkoutID, "brick_legs.0.discipline"},
		{"negative leg transition", func() map[string]any {
			p := brickWorkoutPayload("2026-12-13T09:30:00Z")
			legs := p["brick_legs"].([]map[string]any)
			legs[1]["transition_time_sec"] = -10

			return p
		}, "/api/workouts/" + brickWorkoutID, "brick_legs.1.transition_time_sec"},
		{"unknown triathlon key", func() map[string]any {
			p := swimWorkoutPayload("2026-12-10T09:30:00Z")
			p["wetsuit"] = "full"

			return p
		}, "/api/workouts/" + swimWorkoutID, "wetsuit"},
	}
	for _, tc := range cases {
		res := client.WithToken(token).PutJSON(tc.path, tc.payload())
		res.AssertBadRequest()
		body := res.JSON[workoutsErrorBody]()
		if body.Error.Code != "validation_failed" {
			t.Errorf("%s: code = %q, want validation_failed", tc.name, body.Error.Code)
		}
		if !hasFieldContaining(body.Error.Fields, tc.field) {
			t.Errorf("%s: fields = %v, want one containing %q", tc.name, body.Error.Fields, tc.field)
		}
	}
}

func TestTriathlonSchemaColumnsAndChecks(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	for _, column := range []string{
		"fueling_notes", "swim_pool_length_m", "swim_environment",
		"swim_pace_sec_per_100m", "bike_avg_power_w", "bike_normalized_power_w",
		"bike_avg_cadence_rpm", "bike_environment", "bike_tss",
	} {
		has, err := schema.HasColumn(ctx, "workouts", column)
		if err != nil {
			t.Fatalf("HasColumn(workouts.%s): %v", column, err)
		}
		if !has {
			t.Errorf("workouts missing column %s", column)
		}
	}
	exists, err := schema.HasTable(ctx, "brick_legs")
	if err != nil {
		t.Fatalf("HasTable(brick_legs): %v", err)
	}
	if !exists {
		t.Fatal("table brick_legs missing after migrate")
	}
	for _, column := range []string{"id", "workout_id", "leg_index", "discipline", "transition_time_sec", "created_at", "updated_at", "deleted_at", "client_updated_at"} {
		has, err := schema.HasColumn(ctx, "brick_legs", column)
		if err != nil {
			t.Fatalf("HasColumn(brick_legs.%s): %v", column, err)
		}
		if !has {
			t.Errorf("brick_legs missing column %s", column)
		}
	}

	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineBrick
	})

	leg := client.Make(factories.BrickLeg, func(l *models.BrickLeg) {
		l.WorkoutID = workout.ID
		l.Discipline = "swim"
	})
	if err := model.Create(ctx, &leg); err == nil {
		t.Error("brick_legs accepted discipline=swim")
	}

	leg = client.Make(factories.BrickLeg, func(l *models.BrickLeg) {
		l.WorkoutID = workout.ID
		l.TransitionTimeSec = i64(-5)
	})
	if err := model.Create(ctx, &leg); err == nil {
		t.Error("brick_legs accepted transition_time_sec=-5")
	}

	leg = client.Make(factories.BrickLeg, func(l *models.BrickLeg) {
		l.ID = uuid.New()
		l.WorkoutID = uuid.New()
	})
	if err := model.Create(ctx, &leg); err == nil {
		t.Error("brick_legs accepted an unknown workout_id")
	}

	bad := client.Make(factories.Workout, func(w *models.Workout) {
		w.SwimPoolLengthM = f64(0)
	})
	if err := model.Create(ctx, &bad); err == nil {
		t.Error("workouts accepted swim_pool_length_m=0")
	}

	bad = client.Make(factories.Workout, func(w *models.Workout) {
		w.BikeAvgPowerW = f64(-1)
	})
	if err := model.Create(ctx, &bad); err == nil {
		t.Error("workouts accepted bike_avg_power_w=-1")
	}

	// Caller-set leg UUIDs survive, and legs read back in order.
	legA := client.Create(factories.BrickLeg, func(l *models.BrickLeg) {
		l.WorkoutID = workout.ID
		l.LegIndex = 1
		l.Discipline = models.DisciplineRun
		l.ID = uuid.New()
	})
	client.Create(factories.BrickLeg, func(l *models.BrickLeg) {
		l.WorkoutID = workout.ID
		l.LegIndex = 0
		l.Discipline = models.DisciplineBike
	})

	found, err := model.Query[models.Workout]().With("brick_legs").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout with legs: %v", err)
	}
	if len(found.BrickLegs) != 2 || found.BrickLegs[0].Discipline != models.DisciplineBike || found.BrickLegs[1].ID != legA.ID {
		t.Errorf("workout.BrickLegs = %+v, want bike leg then run leg %v", found.BrickLegs, legA.ID)
	}

	// Deleting the workout cascades to its legs.
	if err := model.Delete(ctx, &workout); err != nil {
		t.Fatalf("Delete(Workout): %v", err)
	}
	legs, err := model.Query[models.BrickLeg]().WhereEq("workout_id", workout.ID).Get(ctx)
	if err != nil {
		t.Fatalf("query legs after workout delete: %v", err)
	}
	if len(legs) != 0 {
		t.Errorf("brick_legs after workout delete = %d rows, want 0 (cascade)", len(legs))
	}
}

func TestBrickLegSequenceValidation(t *testing.T) {
	client, token := workoutsClient(t)
	path := "/api/workouts/" + brickWorkoutID

	cases := []struct {
		name  string
		legs  []map[string]any
		field string
	}{
		{"reversed legs", []map[string]any{
			legPayload(brickLegID1, brickWorkoutID, 0, "run", nil, "2026-12-13T09:30:00Z"),
			legPayload(brickLegID2, brickWorkoutID, 1, "bike", i64(120), "2026-12-13T09:30:00Z"),
		}, "brick_legs.0.discipline"},
		{"duplicate leg index", []map[string]any{
			legPayload(brickLegID1, brickWorkoutID, 0, "bike", nil, "2026-12-13T09:30:00Z"),
			legPayload(brickLegID2, brickWorkoutID, 0, "bike", i64(60), "2026-12-13T09:30:00Z"),
		}, "brick_legs"},
		{"leg index beyond the run", []map[string]any{
			legPayload(brickLegID1, brickWorkoutID, 0, "bike", nil, "2026-12-13T09:30:00Z"),
			legPayload(brickLegID2, brickWorkoutID, 2, "run", i64(120), "2026-12-13T09:30:00Z"),
		}, "brick_legs.1.leg_index"},
	}
	for _, tc := range cases {
		payload := brickWorkoutPayload("2026-12-13T09:30:00Z")
		payload["brick_legs"] = tc.legs
		res := client.WithToken(token).PutJSON(path, payload)
		res.AssertBadRequest()
		body := res.JSON[workoutsErrorBody]()
		if body.Error.Code != "validation_failed" {
			t.Errorf("%s: code = %q, want validation_failed", tc.name, body.Error.Code)
		}
		if !hasFieldContaining(body.Error.Fields, tc.field) {
			t.Errorf("%s: fields = %v, want one containing %q", tc.name, body.Error.Fields, tc.field)
		}
	}
	// Rejected writes roll back: no workout was created.
	client.WithToken(token).GetJSON(path).AssertNotFound()

	// A partial brick (bike leg only) is valid for incremental sync.
	payload := brickWorkoutPayload("2026-12-13T09:30:00Z")
	payload["brick_legs"] = []map[string]any{
		legPayload(brickLegID1, brickWorkoutID, 0, "bike", nil, "2026-12-13T09:30:00Z"),
	}
	body := client.WithToken(token).PutJSON(path, payload).AssertCreated().JSON[triWorkoutBody]()
	if len(body.BrickLegs) != 1 || body.BrickLegs[0].Discipline != "bike" {
		t.Errorf("partial brick legs = %+v, want the single bike leg", body.BrickLegs)
	}

	// Replacing the bike leg at the same index (new id, old leg
	// omitted and tombstoned) is valid: the final live set has
	// one bike leg, not a duplicate.
	replacementID := "d4444444-4444-4444-8444-444444444444"
	payload = brickWorkoutPayload("2026-12-13T10:30:00Z")
	payload["brick_legs"] = []map[string]any{
		legPayload(replacementID, brickWorkoutID, 0, "bike", nil, "2026-12-13T10:30:00Z"),
	}
	body = client.WithToken(token).PutJSON(path, payload).AssertOK().JSON[triWorkoutBody]()
	if len(body.BrickLegs) != 1 || body.BrickLegs[0].ID != replacementID {
		t.Errorf("legs after same-index replacement = %+v, want only %s", body.BrickLegs, replacementID)
	}
}

func TestBrickLegsRequireBrickDiscipline(t *testing.T) {
	client, token := workoutsClient(t)

	// Nested legs on a swim workout are rejected.
	swim := swimWorkoutPayload("2026-12-10T09:30:00Z")
	swim["brick_legs"] = []map[string]any{
		legPayload(brickLegID1, swimWorkoutID, 0, "bike", nil, "2026-12-10T09:30:00Z"),
	}
	res := client.WithToken(token).PutJSON("/api/workouts/"+swimWorkoutID, swim)
	res.AssertBadRequest()
	if body := res.JSON[workoutsErrorBody](); !hasFieldContaining(body.Error.Fields, "brick_legs") {
		t.Errorf("swim with legs: fields = %v, want brick_legs", body.Error.Fields)
	}
	client.WithToken(token).GetJSON("/api/workouts/" + swimWorkoutID).AssertNotFound()

	// A winning write that changes a brick with live legs to
	// another discipline (legs omitted) is rejected and the
	// stored brick survives untouched.
	client.WithToken(token).PutJSON("/api/workouts/"+brickWorkoutID, brickWorkoutPayload("2026-12-13T09:30:00Z")).
		AssertCreated()
	changed := brickWorkoutPayload("2026-12-13T10:30:00Z")
	changed["discipline"] = "lift"
	delete(changed, "brick_legs")
	res = client.WithToken(token).PutJSON("/api/workouts/"+brickWorkoutID, changed)
	res.AssertBadRequest()
	if body := res.JSON[workoutsErrorBody](); !hasFieldContaining(body.Error.Fields, "brick_legs") {
		t.Errorf("brick-to-lift with legs: fields = %v, want brick_legs", body.Error.Fields)
	}
	body := client.WithToken(token).GetJSON("/api/workouts/" + brickWorkoutID).
		AssertOK().JSON[triWorkoutBody]()
	if body.Discipline != "brick" || len(body.BrickLegs) != 2 {
		t.Errorf("workout after rejected discipline change = %+v, want brick with both legs", body)
	}

	// The same discipline change succeeds when the payload
	// explicitly clears the legs (brick_legs: []): the final live
	// set is empty.
	cleared := brickWorkoutPayload("2026-12-13T11:30:00Z")
	cleared["discipline"] = "lift"
	cleared["brick_legs"] = []map[string]any{}
	body = client.WithToken(token).PutJSON("/api/workouts/"+brickWorkoutID, cleared).
		AssertOK().JSON[triWorkoutBody]()
	if body.Discipline != "lift" || len(body.BrickLegs) != 0 {
		t.Errorf("workout after clearing legs + discipline change = %+v, want lift with no legs", body)
	}

	// Standalone leg writes enforce the parent discipline and the
	// slot mapping too.
	client.WithToken(token).PutJSON("/api/workouts/"+swimWorkoutID, swimWorkoutPayload("2026-12-10T09:30:00Z")).
		AssertCreated()
	// A fresh leg id (not the brick's existing leg, whose newer
	// client_updated_at would win and make this a stale no-op).
	freshLegID := "d3333333-3333-4333-8333-333333333333"
	res = client.WithToken(token).PutJSON("/api/brick-legs/"+freshLegID,
		legPayload(freshLegID, swimWorkoutID, 0, "bike", nil, "2026-12-10T10:00:00Z"))
	res.AssertBadRequest()
	if body := res.JSON[workoutsErrorBody](); !hasFieldContaining(body.Error.Fields, "workout_id") {
		t.Errorf("standalone leg on swim: fields = %v, want workout_id", body.Error.Fields)
	}

	// On an empty brick (isolated from the duplicate-index case),
	// a run leg at index 0 is a discipline mismatch.
	emptyBrick := brickWorkoutPayload("2026-12-13T09:30:00Z")
	emptyBrick["id"] = workoutID2
	emptyBrick["brick_legs"] = []map[string]any{}
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, emptyBrick).AssertCreated()
	runAtZeroID := "d5555555-5555-4555-8555-555555555555"
	res = client.WithToken(token).PutJSON("/api/brick-legs/"+runAtZeroID,
		legPayload(runAtZeroID, workoutID2, 0, "run", nil, "2026-12-13T11:00:00Z"))
	res.AssertBadRequest()
	if body := res.JSON[workoutsErrorBody](); !hasFieldContaining(body.Error.Fields, "discipline") {
		t.Errorf("standalone run leg at index 0: fields = %v, want discipline", body.Error.Fields)
	}
}

// TestTriathlonMigrationDownOnSQLite proves the #61 migrations
// reverse cleanly on SQLite through the schema builder (the
// framework's down path: Laravel Go migrations are forward-only,
// so reversal is repeated DDL — drops — run the way migrations
// run, outside a test transaction with foreign-key checks off).
// The Postgres reversal is the documented procedure in
// docs/laravel-go/migrations.md (Toro note).
func TestTriathlonMigrationDownOnSQLite(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "down.sqlite")
	client := laraveltest.New(t, bootstrap.Options(),
		laraveltest.Env(map[string]string{
			"APP_ENV":              "testing",
			"DATABASE_URL":         "sqlite:" + databasePath,
			"APP_DEBUG":            "true",
			"BCRYPT_ROUNDS":        "4",
			"BROADCAST_CONNECTION": "discard",
			"CACHE_STORE":          "memory",
			"FEATURE_STORE":        "memory",
			"INERTIA_SSR":          "false",
			"MAIL_MAILER":          "log",
			"OTEL_SDK_DISABLED":    "true",
			"QUEUE_CONNECTION":     "sync",
			"SEARCH_ENGINE":        "database",
			"SESSION_DRIVER":       "memory",
			"WORKFLOW_STORE":       "memory",
		}))
	client.Command("migrate --force")

	ctx := client.Context()
	if exists, err := schema.HasTable(ctx, "brick_legs"); err != nil || !exists {
		t.Fatalf("after migrate: brick_legs exists=%v err=%v, want present", exists, err)
	}
	if has, err := schema.HasColumn(ctx, "workouts", "swim_pace_sec_per_100m"); err != nil || !has {
		t.Fatalf("after migrate: swim_pace_sec_per_100m has=%v err=%v, want present", has, err)
	}

	err := schema.WithoutForeignKeyConstraints(ctx, func(ctx context.Context) error {
		if err := schema.Drop(ctx, "brick_legs"); err != nil {
			return err
		}

		return schema.Alter(ctx, "workouts", func(table *schema.Blueprint) {
			table.DropCheck("workouts_swim_pool_length_m_check")
			table.DropCheck("workouts_swim_pace_sec_per_100m_check")
			table.DropCheck("workouts_bike_avg_power_w_check")
			table.DropCheck("workouts_bike_normalized_power_w_check")
			table.DropCheck("workouts_bike_avg_cadence_rpm_check")
			table.DropCheck("workouts_bike_tss_check")
			table.DropColumn(
				"fueling_notes", "swim_pool_length_m", "swim_environment",
				"swim_pace_sec_per_100m", "bike_avg_power_w", "bike_normalized_power_w",
				"bike_avg_cadence_rpm", "bike_environment", "bike_tss",
			)
		})
	})
	if err != nil {
		t.Fatalf("down: %v", err)
	}

	if exists, err := schema.HasTable(ctx, "brick_legs"); err != nil || exists {
		t.Errorf("after down: brick_legs exists=%v err=%v, want dropped", exists, err)
	}
	for _, column := range []string{"fueling_notes", "swim_pool_length_m", "swim_pace_sec_per_100m", "bike_tss"} {
		has, err := schema.HasColumn(ctx, "workouts", column)
		if err != nil {
			t.Fatalf("after down HasColumn(workouts.%s): %v", column, err)
		}
		if has {
			t.Errorf("after down: workouts still has column %s", column)
		}
	}
	if has, err := schema.HasColumn(ctx, "workouts", "title"); err != nil || !has {
		t.Errorf("after down: core column title has=%v err=%v, want present", has, err)
	}
}
