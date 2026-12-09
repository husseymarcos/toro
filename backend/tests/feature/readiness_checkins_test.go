package feature_test

import (
	"testing"
	"time"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

type readinessBody struct {
	ID              string   `json:"id"`
	Date            string   `json:"date"`
	BodyweightKg    *float64 `json:"bodyweight_kg"`
	SleepHours      *float64 `json:"sleep_hours"`
	Soreness15      *int64   `json:"soreness_1_5"`
	Energy15        *int64   `json:"energy_1_5"`
	Notes           *string  `json:"notes"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	DeletedAt       *string  `json:"deleted_at"`
	ClientUpdatedAt string   `json:"client_updated_at"`
}

type readinessErrorBody struct {
	Error struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Fields  map[string][]string `json:"fields"`
	} `json:"error"`
}

const (
	readinessID1 = "f1111111-1111-4111-8111-111111111111"
	readinessID2 = "f2222222-2222-4222-8222-222222222222"
	readinessID3 = "f3333333-3333-4333-8333-333333333333"
)

func readinessClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func readinessPayload(id, date, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"date":              date,
		"bodyweight_kg":     78.4,
		"sleep_hours":       7.5,
		"soreness_1_5":      3,
		"energy_1_5":        4,
		"notes":             "Legs still heavy from Sunday.",
		"client_updated_at": clientUpdatedAt,
	}
}

func upsertCheckin(t *testing.T, client *laraveltest.Client, token string, payload map[string]any) {
	t.Helper()

	client.WithToken(token).
		PutJSON("/api/readiness-checkins/"+payload["id"].(string), payload).
		AssertCreated()
}

func TestReadinessCheckinUpsertCreatesReplacesAndIgnoresStaleWrites(t *testing.T) {
	client, token := readinessClient(t)
	path := "/api/readiness-checkins/" + readinessID1

	created := client.WithToken(token).
		PutJSON(path, readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[readinessBody]()
	if body.ID != readinessID1 || body.Date != "2026-12-09" {
		t.Errorf("created check-in = %+v, want id %s on 2026-12-09", body, readinessID1)
	}
	if body.BodyweightKg == nil || *body.BodyweightKg != 78.4 {
		t.Errorf("bodyweight_kg = %v, want 78.4", body.BodyweightKg)
	}
	if body.Soreness15 == nil || *body.Soreness15 != 3 {
		t.Errorf("soreness_1_5 = %v, want 3", body.Soreness15)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live check-in", *body.DeletedAt)
	}
	if body.ClientUpdatedAt != "2026-12-09T09:30:00Z" {
		t.Errorf("client_updated_at = %q, want the supplied write time", body.ClientUpdatedAt)
	}
	if body.CreatedAt == "" || body.UpdatedAt == "" {
		t.Errorf("server timestamps missing: created_at=%q updated_at=%q", body.CreatedAt, body.UpdatedAt)
	}

	// A strictly newer write replaces the row in full, including
	// clearing fields sent as null.
	replacement := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T10:30:00Z")
	replacement["bodyweight_kg"] = nil
	replacement["notes"] = "Better after a walk."
	replaced := client.WithToken(token).PutJSON(path, replacement)
	replaced.AssertOK()
	body = replaced.JSON[readinessBody]()
	if body.BodyweightKg != nil {
		t.Errorf("bodyweight_kg = %v after null replacement, want null", *body.BodyweightKg)
	}
	if body.Notes == nil || *body.Notes != "Better after a walk." {
		t.Errorf("notes = %v, want the replacement notes", body.Notes)
	}
	if body.ClientUpdatedAt != "2026-12-09T10:30:00Z" {
		t.Errorf("client_updated_at = %q, want the winning write time", body.ClientUpdatedAt)
	}

	// Replaying the same write, and an older write, are accepted but
	// superseded: the stored row comes back unchanged.
	replay := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T10:30:00Z")
	replay["notes"] = "Replay must not win."
	body = client.WithToken(token).PutJSON(path, replay).AssertOK().JSON[readinessBody]()
	if body.Notes == nil || *body.Notes != "Better after a walk." {
		t.Errorf("notes = %v after replay, want the stored notes", body.Notes)
	}

	stale := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:00:00Z")
	stale["notes"] = "Stale write."
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[readinessBody]()
	if body.Notes == nil || *body.Notes != "Better after a walk." {
		t.Errorf("notes = %v after stale write, want the stored notes", body.Notes)
	}
	if body.ClientUpdatedAt != "2026-12-09T10:30:00Z" {
		t.Errorf("client_updated_at = %q after stale write, want stored value", body.ClientUpdatedAt)
	}
}

func TestSecondReadinessCheckinForSameDateReturns409(t *testing.T) {
	client, token := readinessClient(t)

	upsertCheckin(t, client, token, readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z"))

	res := client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID2,
		readinessPayload(readinessID2, "2026-12-09", "2026-12-09T09:35:00Z"))
	res.AssertStatus(409)
	errBody := res.JSON[readinessErrorBody]()
	if errBody.Error.Code != "conflict" {
		t.Errorf("409 code = %q, want conflict", errBody.Error.Code)
	}
	if _, ok := errBody.Error.Fields["date"]; !ok {
		t.Errorf("409 fields = %v, want a date field error", errBody.Error.Fields)
	}

	// Moving another check-in onto the occupied date conflicts too,
	// and leaves the stored row unchanged.
	upsertCheckin(t, client, token, readinessPayload(readinessID3, "2026-12-10", "2026-12-09T09:35:00Z"))
	res = client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID3,
		readinessPayload(readinessID3, "2026-12-09", "2026-12-09T09:40:00Z"))
	res.AssertStatus(409)

	body := client.WithToken(token).GetJSON("/api/readiness-checkins/" + readinessID3).
		AssertOK().JSON[readinessBody]()
	if body.Date != "2026-12-10" {
		t.Errorf("date = %q after conflicting move, want 2026-12-10", body.Date)
	}
}

func TestReadinessValidationErrorsUseContractShape(t *testing.T) {
	client, token := readinessClient(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"soreness above range", func(p map[string]any) { p["soreness_1_5"] = 6 }, "soreness_1_5"},
		{"soreness below range", func(p map[string]any) { p["soreness_1_5"] = 0 }, "soreness_1_5"},
		{"energy above range", func(p map[string]any) { p["energy_1_5"] = 6 }, "energy_1_5"},
		{"energy below range", func(p map[string]any) { p["energy_1_5"] = 0 }, "energy_1_5"},
		{"sleep above range", func(p map[string]any) { p["sleep_hours"] = 25 }, "sleep_hours"},
		{"sleep below range", func(p map[string]any) { p["sleep_hours"] = -1 }, "sleep_hours"},
		{"bodyweight zero", func(p map[string]any) { p["bodyweight_kg"] = 0 }, "bodyweight_kg"},
		{"bodyweight negative", func(p map[string]any) { p["bodyweight_kg"] = -3 }, "bodyweight_kg"},
		{"missing date", func(p map[string]any) { delete(p, "date") }, "date"},
		{"invalid date", func(p map[string]any) { p["date"] = "2026-02-30" }, "date"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"invalid client_updated_at", func(p map[string]any) { p["client_updated_at"] = "tomorrow" }, "client_updated_at"},
		{"missing id", func(p map[string]any) { delete(p, "id") }, "id"},
		{"invalid id", func(p map[string]any) { p["id"] = "not-a-uuid" }, "id"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z")
			tc.mutate(payload)
			pathID := readinessID1
			if id, ok := payload["id"].(string); ok && id != "" {
				pathID = id
			}

			res := client.WithToken(token).PutJSON("/api/readiness-checkins/"+pathID, payload)
			res.AssertBadRequest()
			errBody := res.JSON[readinessErrorBody]()
			if errBody.Error.Code != "validation_failed" {
				t.Errorf("error code = %q, want validation_failed", errBody.Error.Code)
			}
			if errBody.Error.Message != "The given data failed validation." {
				t.Errorf("error message = %q, want the contract message", errBody.Error.Message)
			}
			if len(errBody.Error.Fields[tc.field]) == 0 {
				t.Errorf("fields = %v, want an error for %q", errBody.Error.Fields, tc.field)
			}
		})
	}

	// The path id must match the body's id.
	res := client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID2,
		readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	errBody := res.JSON[readinessErrorBody]()
	if len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestReadinessBoundaryValuesPass(t *testing.T) {
	client, token := readinessClient(t)

	low := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z")
	low["sleep_hours"] = 0
	low["soreness_1_5"] = 1
	low["energy_1_5"] = 1
	low["bodyweight_kg"] = 0.1
	low["notes"] = nil
	client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID1, low).AssertCreated()

	high := readinessPayload(readinessID2, "2026-12-10", "2026-12-10T09:30:00Z")
	high["sleep_hours"] = 24
	high["soreness_1_5"] = 5
	high["energy_1_5"] = 5
	delete(high, "notes")
	client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID2, high).AssertCreated()
}

func TestReadinessListDeltaPullAndDateRange(t *testing.T) {
	client, token := readinessClient(t)

	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID1,
		readinessPayload(readinessID1, "2026-12-08", "2026-12-08T09:30:00Z")).AssertCreated()
	client.TravelTo(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
	second := client.WithToken(token).PutJSON("/api/readiness-checkins/"+readinessID2,
		readinessPayload(readinessID2, "2026-12-09", "2026-12-09T09:30:00Z"))
	second.AssertCreated()
	secondBody := second.JSON[readinessBody]()

	rows := client.WithToken(token).GetJSON("/api/readiness-checkins").
		AssertOK().JSON[[]readinessBody]()
	if len(rows) != 2 {
		t.Fatalf("full pull = %d rows, want 2", len(rows))
	}

	// Boundary rows repeat: updated_since at a row's updated_at
	// includes that row.
	rows = client.WithToken(token).
		GetJSON("/api/readiness-checkins?updated_since=" + secondBody.UpdatedAt).
		AssertOK().JSON[[]readinessBody]()
	if len(rows) != 1 || rows[0].ID != readinessID2 {
		t.Errorf("delta pull at boundary = %+v, want only %s", rows, readinessID2)
	}

	rows = client.WithToken(token).
		GetJSON("/api/readiness-checkins?updated_since=2999-01-01T00:00:00Z").
		AssertOK().JSON[[]readinessBody]()
	if len(rows) != 0 {
		t.Errorf("future delta pull = %d rows, want 0", len(rows))
	}

	res := client.WithToken(token).GetJSON("/api/readiness-checkins?updated_since=banana")
	res.AssertBadRequest()
	errBody := res.JSON[readinessErrorBody]()
	if errBody.Error.Code != "validation_failed" {
		t.Errorf("invalid updated_since code = %q, want validation_failed", errBody.Error.Code)
	}
	if len(errBody.Error.Fields["updated_since"]) == 0 {
		t.Errorf("invalid updated_since fields = %v, want an updated_since error", errBody.Error.Fields)
	}

	rows = client.WithToken(token).
		GetJSON("/api/readiness-checkins?from_date=2026-12-09&to_date=2026-12-09").
		AssertOK().JSON[[]readinessBody]()
	if len(rows) != 1 || rows[0].ID != readinessID2 {
		t.Errorf("date-range pull = %+v, want only %s", rows, readinessID2)
	}

	res = client.WithToken(token).GetJSON("/api/readiness-checkins?from_date=banana")
	res.AssertBadRequest()
}

func TestReadinessGetAndSoftDeleteTombstoneSemantics(t *testing.T) {
	client, token := readinessClient(t)
	path := "/api/readiness-checkins/" + readinessID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[readinessErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}
	client.WithToken(token).GetJSON("/api/readiness-checkins/not-a-uuid").AssertNotFound()
	client.WithToken(token).DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertNotFound()

	client.TravelTo(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	upsertCheckin(t, client, token, readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z"))

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[readinessBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[readinessBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	if body.ClientUpdatedAt != "2026-12-09T10:00:00Z" {
		t.Errorf("client_updated_at = %q after delete, want the deletion time", body.ClientUpdatedAt)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, body.UpdatedAt)
	if err != nil {
		t.Fatalf("updated_at = %q, want RFC 3339: %v", body.UpdatedAt, err)
	}
	if want := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC); !updatedAt.Equal(want) {
		t.Errorf("updated_at = %v after delete, want the frozen deletion time %v", updatedAt, want)
	}
	// Gets and delta pulls still return the tombstone.
	body = client.WithToken(token).GetJSON(path).AssertOK().JSON[readinessBody]()
	if body.DeletedAt == nil {
		t.Error("GET of tombstone returned deleted_at=null")
	}
	// The deletion advanced updated_at to 10:00, so a delta pull at
	// that known instant (after the 08:00 creation) returns it.
	rows := client.WithToken(token).
		GetJSON("/api/readiness-checkins?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]readinessBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull at deletion = %+v, want the single tombstone", rows)
	}

	// An older write against the tombstone loses; a strictly newer
	// write restores the row.
	stale := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:45:00Z")
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[readinessBody]()
	if body.DeletedAt == nil {
		t.Error("stale write restored a tombstone")
	}

	restore := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[readinessBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}

	// A winning repeat delete keeps the original deleted_at while
	// advancing client_updated_at, so an intervening write cannot
	// restore the row.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[readinessBody]()
	secondTombstone := *body.DeletedAt
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T12:00:00Z").
		AssertOK().JSON[readinessBody]()
	if *body.DeletedAt != secondTombstone {
		t.Errorf("deleted_at moved on repeat delete: %q, want original %q", *body.DeletedAt, secondTombstone)
	}

	intervening := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T11:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[readinessBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// An unparseable deletion time fails validation.
	res = client.WithToken(token).DeleteJSON(path + "?client_updated_at=banana")
	res.AssertBadRequest()
	errBody := res.JSON[readinessErrorBody]()
	if len(errBody.Error.Fields["client_updated_at"]) == 0 {
		t.Errorf("invalid delete time fields = %v, want a client_updated_at error", errBody.Error.Fields)
	}
}

func TestReadinessDeleteWithoutClientTimeUsesServerReceiptTime(t *testing.T) {
	client, token := readinessClient(t)
	client.TravelTo(time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC))
	path := "/api/readiness-checkins/" + readinessID1

	upsertCheckin(t, client, token, readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z"))

	body := client.WithToken(token).DeleteJSON(path).AssertOK().JSON[readinessBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after delete without client_updated_at, want a tombstone")
	}
	mutation, err := time.Parse(time.RFC3339, body.ClientUpdatedAt)
	if err != nil {
		t.Fatalf("client_updated_at = %q, want RFC 3339: %v", body.ClientUpdatedAt, err)
	}
	if want := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC); !mutation.Equal(want) {
		t.Errorf("client_updated_at = %v, want server receipt time %v", mutation, want)
	}

	// A new UUID may take the date once the old check-in is deleted.
	upsertCheckin(t, client, token, readinessPayload(readinessID2, "2026-12-09", "2026-12-09T16:00:00Z"))
}

func TestReadinessLiveDateUniqueIndexEnforcedByDatabase(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	day, err := date.Parse("2026-12-09")
	if err != nil {
		t.Fatalf("parse date: %v", err)
	}
	writeTime := time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC)

	first := models.ReadinessCheckin{ID: uuid.New(), Date: day, ClientUpdatedAt: writeTime}
	if err := model.Create(ctx, &first); err != nil {
		t.Fatalf("create first check-in: %v", err)
	}

	second := models.ReadinessCheckin{ID: uuid.New(), Date: day, ClientUpdatedAt: writeTime}
	if err := model.Create(ctx, &second); !db.IsUniqueViolation(err) {
		t.Errorf("second live check-in for same date error = %v, want unique violation", err)
	}

	// Tombstones do not occupy the date.
	trash(t, ctx, &first)
	third := models.ReadinessCheckin{ID: uuid.New(), Date: day, ClientUpdatedAt: writeTime}
	if err := model.Create(ctx, &third); err != nil {
		t.Errorf("create after tombstoning same date: %v, want success", err)
	}
}

func TestReadinessEndpointsRequireAuth(t *testing.T) {
	client, _ := readinessClient(t)
	payload := readinessPayload(readinessID1, "2026-12-09", "2026-12-09T09:30:00Z")
	path := "/api/readiness-checkins/" + readinessID1

	client.GetJSON("/api/readiness-checkins").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, payload).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()

	client.WithToken("toro_invalid").GetJSON("/api/readiness-checkins").AssertUnauthorized()

	res := client.GetJSON("/api/readiness-checkins")
	body := res.JSON[readinessErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}
