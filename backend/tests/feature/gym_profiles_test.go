package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"uuid"

	"app/tests"
)

type gymProfileBody struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Equipment       []string `json:"equipment"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	DeletedAt       *string  `json:"deleted_at"`
	ClientUpdatedAt string   `json:"client_updated_at"`
}

const (
	gymProfileID1 = "d1111111-1111-4111-8111-111111111111"
	gymProfileID2 = "d2222222-2222-4222-8222-222222222222"
)

func gymProfileClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func gymProfilePayload(id, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"name":              "Commercial Gym",
		"equipment":         []string{"barbell", "dumbbell", "cable", "machine"},
		"client_updated_at": clientUpdatedAt,
	}
}

func TestGymProfileLifecycleLastWriteWins(t *testing.T) {
	client, token := gymProfileClient(t)
	path := "/api/gym-profiles/" + gymProfileID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[contractErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path,
		gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[gymProfileBody]()
	if body.ID != gymProfileID1 || body.Name != "Commercial Gym" {
		t.Errorf("created profile = %+v", body)
	}
	if len(body.Equipment) != 4 || body.Equipment[0] != "barbell" {
		t.Errorf("equipment = %v, want the commercial gym list", body.Equipment)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live profile", *body.DeletedAt)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same write at a later server time is a no-op:
	// updated_at does not move.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[gymProfileBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := gymProfilePayload(gymProfileID1, "2026-12-09T09:00:00Z")
	stale["name"] = "Stale Gym"
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[gymProfileBody]()
	if body.Name != "Commercial Gym" {
		t.Errorf("name after stale write = %q, want stored name", body.Name)
	}

	// A newer write replaces the row in full: the equipment list
	// can be cleared by the replacement.
	newer := gymProfilePayload(gymProfileID1, "2026-12-09T10:30:00Z")
	newer["name"] = "Travel"
	delete(newer, "equipment")
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[gymProfileBody]()
	if body.Name != "Travel" {
		t.Errorf("profile after newer write = %+v, want the replacement", body)
	}
	if len(body.Equipment) != 0 {
		t.Errorf("equipment = %v after omitted replacement, want empty", body.Equipment)
	}

	// The contract shape always carries equipment as an array,
	// even when the stored column is null.
	raw := client.WithToken(token).GetJSON(path).AssertOK().JSON[map[string]any]()
	if list, ok := raw["equipment"].([]any); !ok || len(list) != 0 {
		t.Errorf("equipment = %v, want an empty array", raw["equipment"])
	}
}

func TestGymProfileSoftDeleteAndDeltaPull(t *testing.T) {
	client, token := gymProfileClient(t)
	path := "/api/gym-profiles/" + gymProfileID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path,
		gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z")).AssertCreated()

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[gymProfileBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row; GET still returns it.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[gymProfileBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	tombstone := *body.DeletedAt

	// Delta pulls include the tombstone.
	rows := client.WithToken(token).
		GetJSON("/api/gym-profiles?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]gymProfileBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull = %+v, want the single tombstone", rows)
	}

	// A winning repeat delete keeps the original deleted_at but
	// advances client_updated_at, blocking an intervening restore.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[gymProfileBody]()
	if body.DeletedAt == nil || *body.DeletedAt != tombstone {
		t.Errorf("deleted_at after repeat delete = %v, want original %q", body.DeletedAt, tombstone)
	}
	intervening := gymProfilePayload(gymProfileID1, "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[gymProfileBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// A strictly newer write restores the row.
	restore := gymProfilePayload(gymProfileID1, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[gymProfileBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}
}

func TestGymProfileValidationErrorsUseContractShape(t *testing.T) {
	client, token := gymProfileClient(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"missing name", func(p map[string]any) { delete(p, "name") }, "name"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"invalid client_updated_at", func(p map[string]any) { p["client_updated_at"] = "tomorrow" }, "client_updated_at"},
		{"missing id", func(p map[string]any) { delete(p, "id") }, "id"},
		{"invalid id", func(p map[string]any) { p["id"] = "not-a-uuid" }, "id"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
		{"equipment wrong type", func(p map[string]any) { p["equipment"] = "Barbell" }, "equipment"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z")
			tc.mutate(payload)
			pathID := gymProfileID1
			if id, ok := payload["id"].(string); ok {
				if _, err := uuid.Parse(id); err == nil {
					pathID = id
				}
			}

			res := client.WithToken(token).PutJSON("/api/gym-profiles/"+pathID, payload)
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
	res := client.WithToken(token).PutJSON("/api/gym-profiles/"+gymProfileID2,
		gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestGymProfilesRequireAuth(t *testing.T) {
	client, _ := gymProfileClient(t)
	path := "/api/gym-profiles/" + gymProfileID1

	client.GetJSON("/api/gym-profiles").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()

	res := client.GetJSON("/api/gym-profiles")
	body := res.JSON[contractErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}
