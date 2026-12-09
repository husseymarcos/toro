package feature_test

import (
	"testing"
	"time"
	"uuid"

	"go.laravel.com/laraveltest"

	"app/tests"
)

type trainingBlockBody struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Goal            *string `json:"goal"`
	DisciplineFocus *string `json:"discipline_focus"`
	StartDate       *string `json:"start_date"`
	EndDate         *string `json:"end_date"`
	Status          string  `json:"status"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	DeletedAt       *string `json:"deleted_at"`
	ClientUpdatedAt string  `json:"client_updated_at"`
}

type trainingBlockErrorBody struct {
	Error struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Fields  map[string][]string `json:"fields"`
	} `json:"error"`
}

const (
	trainingBlockID1 = "22222222-2222-4222-8222-222222222222"
	trainingBlockID2 = "22222222-2222-4222-8222-222222223333"
)

func trainingBlockClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func trainingBlockPayload(id, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"name":              "Base Building — Hybrid",
		"goal":              "Aerobic base + strength maintenance into race season",
		"discipline_focus":  nil,
		"start_date":        "2026-12-07",
		"end_date":          "2027-02-01",
		"status":            "active",
		"client_updated_at": clientUpdatedAt,
	}
}

func TestTrainingBlockLifecycleLastWriteWins(t *testing.T) {
	client, token := trainingBlockClient(t)
	path := "/api/training-blocks/" + trainingBlockID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[trainingBlockErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path,
		trainingBlockPayload(trainingBlockID1, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[trainingBlockBody]()
	if body.ID != trainingBlockID1 || body.Name != "Base Building — Hybrid" || body.Status != "active" {
		t.Errorf("created block = %+v", body)
	}
	if body.StartDate == nil || *body.StartDate != "2026-12-07" {
		t.Errorf("start_date = %v, want 2026-12-07", body.StartDate)
	}
	if body.DisciplineFocus != nil {
		t.Errorf("discipline_focus = %v, want null for a hybrid block", *body.DisciplineFocus)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live block", *body.DeletedAt)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same write at a later server time is a no-op:
	// updated_at does not move.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		trainingBlockPayload(trainingBlockID1, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[trainingBlockBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := trainingBlockPayload(trainingBlockID1, "2026-12-09T09:00:00Z")
	stale["name"] = "Stale name."
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[trainingBlockBody]()
	if body.Name != "Base Building — Hybrid" {
		t.Errorf("name after stale write = %q, want stored name", body.Name)
	}

	// A newer write replaces the row in full.
	newer := trainingBlockPayload(trainingBlockID1, "2026-12-09T10:30:00Z")
	newer["goal"] = nil
	newer["discipline_focus"] = "run"
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[trainingBlockBody]()
	if body.Goal != nil {
		t.Errorf("goal = %v after null replacement, want null", *body.Goal)
	}
	if body.DisciplineFocus == nil || *body.DisciplineFocus != "run" {
		t.Errorf("discipline_focus = %v, want run", body.DisciplineFocus)
	}
}

func TestTrainingBlockSoftDeleteAndDeltaPull(t *testing.T) {
	client, token := trainingBlockClient(t)
	path := "/api/training-blocks/" + trainingBlockID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path,
		trainingBlockPayload(trainingBlockID1, "2026-12-09T09:30:00Z")).AssertCreated()

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[trainingBlockBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row; GET still returns it.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[trainingBlockBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	tombstone := *body.DeletedAt

	// Delta pulls include the tombstone.
	rows := client.WithToken(token).
		GetJSON("/api/training-blocks?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]trainingBlockBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull = %+v, want the single tombstone", rows)
	}

	// A winning repeat delete keeps the original deleted_at but
	// advances client_updated_at, blocking an intervening restore.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[trainingBlockBody]()
	if body.DeletedAt == nil || *body.DeletedAt != tombstone {
		t.Errorf("deleted_at after repeat delete = %v, want original %q", body.DeletedAt, tombstone)
	}
	intervening := trainingBlockPayload(trainingBlockID1, "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[trainingBlockBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// A strictly newer write restores the row.
	restore := trainingBlockPayload(trainingBlockID1, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[trainingBlockBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}
}

func TestTrainingBlockValidationErrorsUseContractShape(t *testing.T) {
	client, token := trainingBlockClient(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"missing name", func(p map[string]any) { delete(p, "name") }, "name"},
		{"invalid status", func(p map[string]any) { p["status"] = "paused" }, "status"},
		{"missing status", func(p map[string]any) { delete(p, "status") }, "status"},
		{"invalid discipline_focus", func(p map[string]any) { p["discipline_focus"] = "rowing" }, "discipline_focus"},
		{"invalid start_date", func(p map[string]any) { p["start_date"] = "2026-02-30" }, "start_date"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"invalid client_updated_at", func(p map[string]any) { p["client_updated_at"] = "tomorrow" }, "client_updated_at"},
		{"missing id", func(p map[string]any) { delete(p, "id") }, "id"},
		{"invalid id", func(p map[string]any) { p["id"] = "not-a-uuid" }, "id"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := trainingBlockPayload(trainingBlockID1, "2026-12-09T09:30:00Z")
			tc.mutate(payload)
			pathID := trainingBlockID1
			if id, ok := payload["id"].(string); ok {
				if _, err := uuid.Parse(id); err == nil {
					pathID = id
				}
			}

			res := client.WithToken(token).PutJSON("/api/training-blocks/"+pathID, payload)
			res.AssertBadRequest()
			errBody := res.JSON[trainingBlockErrorBody]()
			if errBody.Error.Code != "validation_failed" {
				t.Errorf("error code = %q, want validation_failed", errBody.Error.Code)
			}
			if len(errBody.Error.Fields[tc.field]) == 0 {
				t.Errorf("fields = %v, want an error for %q", errBody.Error.Fields, tc.field)
			}
		})
	}

	// The path id must match the body's id.
	res := client.WithToken(token).PutJSON("/api/training-blocks/"+trainingBlockID2,
		trainingBlockPayload(trainingBlockID1, "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[trainingBlockErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestTrainingBlocksRequireAuth(t *testing.T) {
	client, _ := trainingBlockClient(t)
	path := "/api/training-blocks/" + trainingBlockID1

	client.GetJSON("/api/training-blocks").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, trainingBlockPayload(trainingBlockID1, "2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()

	res := client.GetJSON("/api/training-blocks")
	body := res.JSON[trainingBlockErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}
