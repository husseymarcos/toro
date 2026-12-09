package feature_test

import (
	"math"
	"strings"
	"testing"
	"time"
	"uuid"

	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

type telemetryBody struct {
	ID              string      `json:"id"`
	WorkoutID       string      `json:"workout_id"`
	DistanceM       *float64    `json:"distance_m"`
	AvgPaceSecKm    *float64    `json:"avg_pace_sec_km"`
	ElevationGainM  *float64    `json:"elevation_gain_m"`
	AvgHR           *float64    `json:"avg_hr"`
	Splits          []splitBody `json:"splits"`
	RoutePolyline   *string     `json:"route_polyline"`
	CreatedAt       string      `json:"created_at"`
	UpdatedAt       string      `json:"updated_at"`
	DeletedAt       *string     `json:"deleted_at"`
	ClientUpdatedAt string      `json:"client_updated_at"`
}

type splitBody struct {
	Index        int64    `json:"index"`
	DistanceM    *float64 `json:"distance_m"`
	DurationSec  *float64 `json:"duration_sec"`
	AvgPaceSecKm *float64 `json:"avg_pace_sec_km"`
	AvgHR        *float64 `json:"avg_hr"`
}

const (
	telemetryID1 = "e1111111-1111-4111-8111-111111111111"
	telemetryID2 = "e2222222-2222-4222-8222-222222222222"
	plannedRunID = "88888888-8888-4888-8888-888888888888"
)

func telemetryClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func seedTelemetryWorkout(t *testing.T, client *laraveltest.Client, id string) {
	t.Helper()

	client.Create(factories.Workout, func(w *models.Workout) {
		w.ID = uuid.MustParse(id)
		w.Discipline = models.DisciplineRun
		w.Title = "Telemetry Run"
		w.Status = models.WorkoutStatusCompleted
	})
}

func telemetryPayload(id, workoutID, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":               id,
		"workout_id":       workoutID,
		"distance_m":       10042.0,
		"avg_pace_sec_km":  312.0,
		"elevation_gain_m": 85.0,
		"avg_hr":           152.0,
		"splits": []map[string]any{
			{"index": 0, "distance_m": 1000.0, "duration_sec": 250.0, "avg_pace_sec_km": 250.0, "avg_hr": 158.0},
			{"index": 1, "distance_m": 1000.0, "duration_sec": 253.0, "avg_pace_sec_km": 253.0, "avg_hr": 161.0},
		},
		"route_polyline":    "_p~iF~ps|U_ulLnnqC_mqNvxq`X",
		"client_updated_at": clientUpdatedAt,
	}
}

func TestTelemetryLifecycleLastWriteWins(t *testing.T) {
	client, token := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)
	path := "/api/endurance-telemetry/" + telemetryID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[contractErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	payload := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")
	// A recorder key beyond the Split shape rides along verbatim.
	payload["splits"].([]map[string]any)[0]["cadence_rpm"] = 90.0
	created := client.WithToken(token).PutJSON(path, payload)
	created.AssertCreated()

	raw := created.JSON[map[string]any]()
	assertExactKeys(t, "telemetry create", raw, []string{
		"id", "workout_id", "distance_m", "avg_pace_sec_km", "elevation_gain_m",
		"avg_hr", "splits", "route_polyline",
		"created_at", "updated_at", "deleted_at", "client_updated_at",
	})
	assertLiveTombstoneKey(t, "telemetry create", raw)
	if splits, ok := raw["splits"].([]any); !ok || len(splits) != 2 {
		t.Fatalf("splits = %v, want a 2-entry array", raw["splits"])
	} else if first, ok := splits[0].(map[string]any); !ok || first["cadence_rpm"] != 90.0 {
		t.Errorf("first split = %v, want the verbatim cadence_rpm key preserved", splits[0])
	}

	body := created.JSON[telemetryBody]()
	if body.WorkoutID != workoutID2 || body.DistanceM == nil || *body.DistanceM != 10042 {
		t.Errorf("created telemetry = %+v", body)
	}
	if len(body.Splits) != 2 || body.Splits[1].AvgHR == nil || *body.Splits[1].AvgHR != 161 {
		t.Errorf("splits = %+v, want 2 splits with the second at 161 bpm", body.Splits)
	}
	if body.RoutePolyline == nil || *body.RoutePolyline != "_p~iF~ps|U_ulLnnqC_mqNvxq`X" {
		t.Errorf("route_polyline = %v, want the uploaded polyline", body.RoutePolyline)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same upload at a later server time is a
	// no-op: updated_at does not move. This is the idempotent
	// re-upload the offline recorder relies on.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[telemetryBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:00:00Z")
	stale["distance_m"] = 1.0
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[telemetryBody]()
	if body.DistanceM == nil || *body.DistanceM != 10042 {
		t.Errorf("distance_m after stale write = %v, want stored 10042", body.DistanceM)
	}

	// A newer write replaces the row in full: omitted fields
	// (splits, polyline, avg_hr) go back to null / empty.
	newer := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T10:30:00Z")
	newer["distance_m"] = 5000.0
	delete(newer, "splits")
	delete(newer, "route_polyline")
	delete(newer, "avg_hr")
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[telemetryBody]()
	if body.DistanceM == nil || *body.DistanceM != 5000 {
		t.Errorf("distance_m after newer write = %v, want 5000", body.DistanceM)
	}
	if len(body.Splits) != 0 || body.RoutePolyline != nil || body.AvgHR != nil {
		t.Errorf("omitted fields after newer write = splits %v polyline %v avg_hr %v, want empty/null",
			body.Splits, body.RoutePolyline, body.AvgHR)
	}

	got := client.WithToken(token).GetJSON(path).AssertOK().JSON[telemetryBody]()
	if got.DistanceM == nil || *got.DistanceM != 5000 {
		t.Errorf("GET distance_m = %v, want 5000", got.DistanceM)
	}
}

func TestTelemetrySoftDeleteAndDeltaPull(t *testing.T) {
	client, token := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)
	path := "/api/endurance-telemetry/" + telemetryID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path,
		telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")).AssertCreated()

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[telemetryBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row; GET still returns it.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[telemetryBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	tombstone := *body.DeletedAt

	// Delta pulls include the tombstone.
	rows := client.WithToken(token).
		GetJSON("/api/endurance-telemetry?updated_since=" + body.UpdatedAt).
		AssertOK().JSON[[]telemetryBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull = %+v, want the single tombstone", rows)
	}

	// A winning repeat delete keeps the original deleted_at but
	// advances client_updated_at, blocking an intervening restore.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[telemetryBody]()
	if body.DeletedAt == nil || *body.DeletedAt != tombstone {
		t.Errorf("deleted_at after repeat delete = %v, want original %q", body.DeletedAt, tombstone)
	}
	intervening := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[telemetryBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// A strictly newer write restores the row.
	restore := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[telemetryBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}
}

func TestWorkoutTelemetryNestedUpload(t *testing.T) {
	client, token := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)
	nested := "/api/workouts/" + workoutID2 + "/telemetry"

	// No telemetry yet: the standalone read is a 404.
	client.WithToken(token).GetJSON("/api/endurance-telemetry/" + telemetryID1).AssertNotFound()

	// The recorder posts without workout_id (the path carries
	// it) and gets the created record back.
	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	payload := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")
	delete(payload, "workout_id")
	created := client.WithToken(token).PutJSON(nested, payload)
	created.AssertCreated()
	body := created.JSON[telemetryBody]()
	if body.WorkoutID != workoutID2 || body.DistanceM == nil || *body.DistanceM != 10042 {
		t.Errorf("nested create = %+v, want the workout's 10042m record", body)
	}
	createdUpdatedAt := body.UpdatedAt

	got := client.WithToken(token).GetJSON("/api/endurance-telemetry/" + telemetryID1).AssertOK().JSON[telemetryBody]()
	if got.ID != telemetryID1 {
		t.Errorf("nested GET id = %q, want %q", got.ID, telemetryID1)
	}

	// Re-uploading the same payload changes nothing.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(nested, payload)
	replay.AssertOK()
	if got := replay.JSON[telemetryBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after nested replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// A present workout_id must match the path.
	mismatch := telemetryPayload(telemetryID1, workoutID1, "2026-12-09T13:00:00Z")
	res := client.WithToken(token).PutJSON(nested, mismatch)
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["workout_id"]) == 0 {
		t.Errorf("mismatch fields = %v, want a workout_id error", errBody.Error.Fields)
	}

	// A different record id for a workout that already has one
	// is rejected on either path.
	other := telemetryPayload(telemetryID2, workoutID2, "2026-12-09T14:00:00Z")
	res = client.WithToken(token).PutJSON("/api/endurance-telemetry/"+telemetryID2, other)
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["workout_id"]) == 0 {
		t.Errorf("second-record fields = %v, want a workout_id error", errBody.Error.Fields)
	}

	// Deleting through the standalone resource tombstones the
	// record the nested upload created.
	body = client.WithToken(token).
		DeleteJSON("/api/endurance-telemetry/" + telemetryID1 + "?client_updated_at=2026-12-09T15:00:00Z").
		AssertOK().JSON[telemetryBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after delete, want a tombstone")
	}
	standalone := client.WithToken(token).
		GetJSON("/api/endurance-telemetry/" + telemetryID1).
		AssertOK().JSON[telemetryBody]()
	if standalone.DeletedAt == nil {
		t.Error("GET after delete = live, want the tombstone")
	}
}

func TestTelemetryValidationErrorsUseContractShape(t *testing.T) {
	client, token := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"missing id", func(p map[string]any) { delete(p, "id") }, "id"},
		{"invalid id", func(p map[string]any) { p["id"] = "not-a-uuid" }, "id"},
		{"missing workout_id", func(p map[string]any) { delete(p, "workout_id") }, "workout_id"},
		{"unknown workout_id", func(p map[string]any) { p["workout_id"] = danglingID }, "workout_id"},
		{"negative distance_m", func(p map[string]any) { p["distance_m"] = -1.0 }, "distance_m"},
		{"negative avg_pace_sec_km", func(p map[string]any) { p["avg_pace_sec_km"] = -1.0 }, "avg_pace_sec_km"},
		{"negative avg_hr", func(p map[string]any) { p["avg_hr"] = -1.0 }, "avg_hr"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"invalid client_updated_at", func(p map[string]any) { p["client_updated_at"] = "tomorrow" }, "client_updated_at"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
		{"unknown key", func(p map[string]any) { p["bogus"] = true }, "bogus"},
		{"polyline bad character", func(p map[string]any) { p["route_polyline"] = "abc def" }, "route_polyline"},
		{"polyline dangling chunk", func(p map[string]any) { p["route_polyline"] = "~" }, "route_polyline"},
		{"polyline odd values", func(p map[string]any) { p["route_polyline"] = "?" }, "route_polyline"},
		{"polyline oversize", func(p map[string]any) {
			p["route_polyline"] = strings.Repeat("?", 200001)
		}, "route_polyline"},
		{"splits not an array", func(p map[string]any) { p["splits"] = map[string]any{"index": 0} }, "splits"},
		{"split missing index", func(p map[string]any) {
			p["splits"] = []map[string]any{{"distance_m": 1000.0}}
		}, "splits.0.index"},
		{"split negative index", func(p map[string]any) {
			p["splits"] = []map[string]any{{"index": -1}}
		}, "splits.0.index"},
		{"split fractional index", func(p map[string]any) {
			p["splits"] = []map[string]any{{"index": 1.5}}
		}, "splits.0.index"},
		{"split negative distance", func(p map[string]any) {
			p["splits"] = []map[string]any{{"index": 0, "distance_m": -5.0}}
		}, "splits.0.distance_m"},
		{"split string duration", func(p map[string]any) {
			p["splits"] = []map[string]any{{"index": 0, "duration_sec": "fast"}}
		}, "splits.0.duration_sec"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")
			tc.mutate(payload)
			pathID := telemetryID1
			if id, ok := payload["id"].(string); ok {
				if _, err := uuid.Parse(id); err == nil {
					pathID = id
				}
			}

			res := client.WithToken(token).PutJSON("/api/endurance-telemetry/"+pathID, payload)
			res.AssertBadRequest()
			errBody := res.JSON[contractErrorBody]()
			if errBody.Error.Code != "validation_failed" {
				t.Errorf("error code = %q, want validation_failed", errBody.Error.Code)
			}
			if len(errBody.Error.Fields[tc.field]) == 0 {
				t.Errorf("fields = %v, want an error for %q", errBody.Error.Fields, tc.field)
			}
		})
	}

	// The path id must match the body's id.
	res := client.WithToken(token).PutJSON("/api/endurance-telemetry/"+telemetryID2,
		telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestTelemetryRequireAuth(t *testing.T) {
	client, _ := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)
	path := "/api/endurance-telemetry/" + telemetryID1
	nested := "/api/workouts/" + workoutID2 + "/telemetry"

	client.GetJSON("/api/endurance-telemetry").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()
	client.PutJSON(nested, telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")).AssertUnauthorized()

	res := client.GetJSON("/api/endurance-telemetry")
	body := res.JSON[contractErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}

func TestTelemetryUploadBumpsWorkoutUpdatedAt(t *testing.T) {
	client, token := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)

	before := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[workoutBody]()

	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	payload := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")
	delete(payload, "workout_id")
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID2+"/telemetry", payload).AssertCreated()

	after := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[workoutBody]()
	if after.UpdatedAt == before.UpdatedAt {
		t.Errorf("workout updated_at = %q after telemetry upload, want it advanced past %q",
			after.UpdatedAt, before.UpdatedAt)
	}

	// A no-op replay does not bump again.
	client.TravelTo(time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID2+"/telemetry", payload).AssertOK()
	again := client.WithToken(token).GetJSON("/api/workouts/" + workoutID2).
		AssertOK().JSON[workoutBody]()
	if again.UpdatedAt != after.UpdatedAt {
		t.Errorf("workout updated_at after replay = %q, want unchanged %q", again.UpdatedAt, after.UpdatedAt)
	}
}

// TestShoeMileageReflectsTelemetryUpload is the issue acceptance
// test, end to end over the API: shoe + completed run with
// shoe_id, telemetry upload, and the shoe's computed total_km
// follows the recorded distance — once, however often re-uploaded.
func TestShoeMileageReflectsTelemetryUpload(t *testing.T) {
	client, token := telemetryClient(t)

	shoe := shoePayload(shoeID1, "2026-12-09T08:00:00Z")
	shoe["start_km"] = 100.0
	client.WithToken(token).PutJSON("/api/shoes/"+shoeID1, shoe).AssertCreated()

	totalKM := func() float64 {
		t.Helper()
		body := client.WithToken(token).GetJSON("/api/shoes/" + shoeID1).
			AssertOK().JSON[shoeBody]()

		return body.TotalKM
	}
	if got := totalKM(); math.Abs(got-100) > 1e-9 {
		t.Fatalf("total_km before any run = %v, want 100 (start_km only)", got)
	}

	run := runWorkoutPayload("2026-12-09T09:30:00Z")
	run["status"] = "completed"
	run["shoe_id"] = shoeID1
	client.WithToken(token).PutJSON("/api/workouts/"+workoutID2, run).AssertCreated()
	if got := totalKM(); math.Abs(got-100) > 1e-9 {
		t.Fatalf("total_km after completed run without telemetry = %v, want 100", got)
	}

	// Uploading the recorded telemetry moves the shoe: the run
	// counts 10.042 km on top of the 100 km start.
	nested := "/api/workouts/" + workoutID2 + "/telemetry"
	payload := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")
	delete(payload, "workout_id")
	client.WithToken(token).PutJSON(nested, payload).AssertCreated()
	if got := totalKM(); math.Abs(got-110.042) > 1e-9 {
		t.Fatalf("total_km after telemetry upload = %v, want 110.042", got)
	}

	// Idempotent re-upload never double-counts.
	client.WithToken(token).PutJSON(nested, payload).AssertOK()
	if got := totalKM(); math.Abs(got-110.042) > 1e-9 {
		t.Fatalf("total_km after re-upload = %v, want 110.042", got)
	}

	// A newer upload through the standalone resource replaces
	// the distance (both paths feed the same derivation).
	newer := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T10:30:00Z")
	newer["distance_m"] = 5000.0
	client.WithToken(token).PutJSON("/api/endurance-telemetry/"+telemetryID1, newer).AssertOK()
	if got := totalKM(); math.Abs(got-105) > 1e-9 {
		t.Fatalf("total_km after newer distance = %v, want 105", got)
	}

	// A planned run's telemetry never counts.
	client.Create(factories.Workout, func(w *models.Workout) {
		w.ID = uuid.MustParse(plannedRunID)
		w.Discipline = models.DisciplineRun
		w.Title = "Planned Run"
		w.Status = models.WorkoutStatusPlanned
		shoeUUID := uuid.MustParse(shoeID1)
		w.ShoeID = &shoeUUID
	})
	planned := telemetryPayload(telemetryID2, plannedRunID, "2026-12-09T09:30:00Z")
	planned["distance_m"] = 3000.0
	delete(planned, "workout_id")
	client.WithToken(token).PutJSON("/api/workouts/"+plannedRunID+"/telemetry", planned).AssertCreated()
	if got := totalKM(); math.Abs(got-105) > 1e-9 {
		t.Fatalf("total_km after planned run telemetry = %v, want 105", got)
	}

	// Deleting the telemetry takes the distance back out.
	client.WithToken(token).
		DeleteJSON("/api/endurance-telemetry/" + telemetryID1 + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK()
	if got := totalKM(); math.Abs(got-100) > 1e-9 {
		t.Fatalf("total_km after telemetry delete = %v, want 100", got)
	}
}

// TestTelemetryStaleReplayAfterMoveReturnsStoredRow is the
// sol-loop S3 case: a record moves from workout A to B, A gains a
// new record, and replaying the original (now stale) write to A
// returns the stored row on B instead of failing on A's occupant.
func TestTelemetryStaleReplayAfterMoveReturnsStoredRow(t *testing.T) {
	client, token := telemetryClient(t)
	seedTelemetryWorkout(t, client, workoutID2)
	seedTelemetryWorkout(t, client, workoutID3)
	path := "/api/endurance-telemetry/" + telemetryID1

	original := telemetryPayload(telemetryID1, workoutID2, "2026-12-09T09:30:00Z")
	client.WithToken(token).PutJSON(path, original).AssertCreated()

	// Move the record to the other workout with a newer write.
	moved := telemetryPayload(telemetryID1, workoutID3, "2026-12-09T10:30:00Z")
	moved["distance_m"] = 7000.0
	body := client.WithToken(token).PutJSON(path, moved).AssertOK().JSON[telemetryBody]()
	if body.WorkoutID != workoutID3 {
		t.Fatalf("moved record workout_id = %q, want %q", body.WorkoutID, workoutID3)
	}

	// The first workout gains a different record.
	second := telemetryPayload(telemetryID2, workoutID2, "2026-12-09T09:45:00Z")
	client.WithToken(token).PutJSON("/api/endurance-telemetry/"+telemetryID2, second).AssertCreated()

	// Replaying the original stale write to the first workout is
	// accepted but superseded: 200 with the stored row on B.
	body = client.WithToken(token).PutJSON(path, original).AssertOK().JSON[telemetryBody]()
	if body.WorkoutID != workoutID3 || body.DistanceM == nil || *body.DistanceM != 7000 {
		t.Errorf("stale replay after move = %+v, want the stored record on %q at 7000m", body, workoutID3)
	}
}
