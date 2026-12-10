package feature_test

import (
	"math"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/tests"
)

type shoeBody struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	RetiredAt       *string `json:"retired_at"`
	StartKM         float64 `json:"start_km"`
	TotalKM         float64 `json:"total_km"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	DeletedAt       *string `json:"deleted_at"`
	ClientUpdatedAt string  `json:"client_updated_at"`
}

const (
	shoeID1 = "77777777-7777-4777-8777-777777777777"
	shoeID2 = "77777777-7777-4777-8777-777777777788"
)

func shoeClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func shoePayload(id, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"name":              "Nike Pegasus 41",
		"retired_at":        nil,
		"start_km":          120.5,
		"client_updated_at": clientUpdatedAt,
	}
}

func TestShoeLifecycleLastWriteWins(t *testing.T) {
	client, token := shoeClient(t)
	path := "/api/shoes/" + shoeID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[contractErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path,
		shoePayload(shoeID1, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[shoeBody]()
	if body.ID != shoeID1 || body.Name != "Nike Pegasus 41" {
		t.Errorf("created shoe = %+v", body)
	}
	if body.StartKM != 120.5 {
		t.Errorf("start_km = %v, want 120.5", body.StartKM)
	}
	// With no runs recorded yet, the computed total is start_km.
	if math.Abs(body.TotalKM-120.5) > 1e-9 {
		t.Errorf("total_km = %v, want 120.5 (start_km only)", body.TotalKM)
	}
	if body.RetiredAt != nil {
		t.Errorf("retired_at = %v, want null while in use", *body.RetiredAt)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live shoe", *body.DeletedAt)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same write at a later server time is a no-op:
	// updated_at does not move.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		shoePayload(shoeID1, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[shoeBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := shoePayload(shoeID1, "2026-12-09T09:00:00Z")
	stale["name"] = "Stale Shoe"
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[shoeBody]()
	if body.Name != "Nike Pegasus 41" {
		t.Errorf("name after stale write = %q, want stored name", body.Name)
	}

	// A newer write replaces the row in full.
	newer := shoePayload(shoeID1, "2026-12-09T10:30:00Z")
	newer["retired_at"] = "2026-12-01T00:00:00Z"
	delete(newer, "start_km")
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[shoeBody]()
	if body.RetiredAt == nil {
		t.Errorf("retired_at = null after newer write, want the retirement time")
	}
	if body.StartKM != 0 {
		t.Errorf("start_km = %v after omitted replacement, want the 0 default", body.StartKM)
	}
}

// TestShoeMileageIsStartKMPlusCompletedRunDistances is the issue
// acceptance test: total_km = start_km + the summed distances of
// linked completed run workouts, computed on read.
func TestShoeMileageIsStartKMPlusCompletedRunDistances(t *testing.T) {
	client, token := shoeClient(t)

	main := shoePayload(shoeID1, "2026-12-09T09:30:00Z")
	main["start_km"] = 100.0
	client.WithToken(token).PutJSON("/api/shoes/"+shoeID1, main).AssertCreated()

	other := shoePayload(shoeID2, "2026-12-09T09:30:00Z")
	other["name"] = "Adidas Adizero Boston 12"
	other["start_km"] = 10.0
	client.WithToken(token).PutJSON("/api/shoes/"+shoeID2, other).AssertCreated()

	mainUUID := uuid.MustParse(shoeID1)
	otherUUID := uuid.MustParse(shoeID2)

	runSeq := 0
	addRun := func(shoeID uuid.UUID, discipline, status string, distanceM *float64) {
		t.Helper()
		runSeq++
		workoutID := uuid.MustParse("55555555-5555-4555-8555-55555555555" + string(rune('0'+runSeq)))
		client.Create(factories.Workout, func(w *models.Workout) {
			w.ID = workoutID
			w.Discipline = discipline
			w.Title = "Run " + string(rune('0'+runSeq))
			w.Status = status
			w.ShoeID = &shoeID
		})
		client.Create(factories.EnduranceTelemetry, func(rec *models.EnduranceTelemetry) {
			rec.ID = uuid.MustParse("e1111111-1111-4111-8111-11111111111" + string(rune('0'+runSeq)))
			rec.WorkoutID = workoutID
			rec.DistanceM = distanceM
		})
	}

	// Two completed runs in the main shoe count: 10 km and 5.5 km.
	addRun(mainUUID, models.DisciplineRun, models.WorkoutStatusCompleted, ptrTo(10000.0))
	addRun(mainUUID, models.DisciplineRun, models.WorkoutStatusCompleted, ptrTo(5500.0))
	// None of these count toward the main shoe: planned, a lift,
	// a run in the other shoe, and a completed run whose telemetry
	// has no distance.
	addRun(mainUUID, models.DisciplineRun, models.WorkoutStatusPlanned, ptrTo(7000.0))
	addRun(mainUUID, models.DisciplineLift, models.WorkoutStatusCompleted, ptrTo(3000.0))
	addRun(otherUUID, models.DisciplineRun, models.WorkoutStatusCompleted, ptrTo(9000.0))
	addRun(mainUUID, models.DisciplineRun, models.WorkoutStatusCompleted, nil)

	// 100 + 10 + 5.5 = 115.5, on both the single fetch and the list.
	body := client.WithToken(token).GetJSON("/api/shoes/" + shoeID1).
		AssertOK().JSON[shoeBody]()
	if math.Abs(body.TotalKM-115.5) > 1e-9 {
		t.Errorf("total_km = %v, want 115.5 (100 start + 10 + 5.5 completed runs)", body.TotalKM)
	}

	rows := client.WithToken(token).GetJSON("/api/shoes").AssertOK().JSON[[]shoeBody]()
	totals := map[string]float64{}
	for _, row := range rows {
		totals[row.ID] = row.TotalKM
	}
	if math.Abs(totals[shoeID1]-115.5) > 1e-9 {
		t.Errorf("list total_km for main shoe = %v, want 115.5", totals[shoeID1])
	}
	if math.Abs(totals[shoeID2]-19) > 1e-9 {
		t.Errorf("list total_km for other shoe = %v, want 19 (10 start + 9)", totals[shoeID2])
	}

	// Mileage is computed on read, never stored: recording one
	// more completed run moves the total without any shoe write.
	addRun(mainUUID, models.DisciplineRun, models.WorkoutStatusCompleted, ptrTo(4500.0))
	body = client.WithToken(token).GetJSON("/api/shoes/" + shoeID1).
		AssertOK().JSON[shoeBody]()
	if math.Abs(body.TotalKM-120) > 1e-9 {
		t.Errorf("total_km after another run = %v, want 120", body.TotalKM)
	}
	if body.UpdatedAt != body.CreatedAt {
		t.Errorf("shoe updated_at = %q, want unchanged %q (mileage is not a write)", body.UpdatedAt, body.CreatedAt)
	}
}

func TestShoeSoftDeleteAndDeltaPull(t *testing.T) {
	client, token := shoeClient(t)
	path := "/api/shoes/" + shoeID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path,
		shoePayload(shoeID1, "2026-12-09T09:30:00Z")).AssertCreated()

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[shoeBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row; GET still returns it,
	// mileage included.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[shoeBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	tombstone := *body.DeletedAt

	// Delta pulls include the tombstone.
	rows := client.WithToken(token).
		GetJSON("/api/shoes?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]shoeBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull = %+v, want the single tombstone", rows)
	}

	// A winning repeat delete keeps the original deleted_at but
	// advances client_updated_at, blocking an intervening restore.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[shoeBody]()
	if body.DeletedAt == nil || *body.DeletedAt != tombstone {
		t.Errorf("deleted_at after repeat delete = %v, want original %q", body.DeletedAt, tombstone)
	}
	intervening := shoePayload(shoeID1, "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[shoeBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// A strictly newer write restores the row.
	restore := shoePayload(shoeID1, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[shoeBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}
}

func TestShoeValidationErrorsUseContractShape(t *testing.T) {
	client, token := shoeClient(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"missing name", func(p map[string]any) { delete(p, "name") }, "name"},
		{"negative start_km", func(p map[string]any) { p["start_km"] = -1.0 }, "start_km"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"invalid client_updated_at", func(p map[string]any) { p["client_updated_at"] = "tomorrow" }, "client_updated_at"},
		{"missing id", func(p map[string]any) { delete(p, "id") }, "id"},
		{"invalid id", func(p map[string]any) { p["id"] = "not-a-uuid" }, "id"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
		{"computed total_km not accepted", func(p map[string]any) { p["total_km"] = 42.0 }, "total_km"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := shoePayload(shoeID1, "2026-12-09T09:30:00Z")
			tc.mutate(payload)
			pathID := shoeID1
			if id, ok := payload["id"].(string); ok {
				if _, err := uuid.Parse(id); err == nil {
					pathID = id
				}
			}

			res := client.WithToken(token).PutJSON("/api/shoes/"+pathID, payload)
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
	res := client.WithToken(token).PutJSON("/api/shoes/"+shoeID2,
		shoePayload(shoeID1, "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestShoesRequireAuth(t *testing.T) {
	client, _ := shoeClient(t)
	path := "/api/shoes/" + shoeID1

	client.GetJSON("/api/shoes").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, shoePayload(shoeID1, "2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()

	res := client.GetJSON("/api/shoes")
	body := res.JSON[contractErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}
