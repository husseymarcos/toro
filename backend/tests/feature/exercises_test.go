package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"uuid"

	"app/tests"
)

// contractErrorBody is the OpenAPI error envelope shared by the
// exercises, gym profiles, and shoes API tests.
type contractErrorBody struct {
	Error struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Fields  map[string][]string `json:"fields"`
	} `json:"error"`
}

type exerciseLibraryBody struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	PrimaryMuscle    string   `json:"primary_muscle"`
	SecondaryMuscles []string `json:"secondary_muscles"`
	Equipment        *string  `json:"equipment"`
	CueNotes         *string  `json:"cue_notes"`
	VideoURL         *string  `json:"video_url"`
	IsCustom         bool     `json:"is_custom"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
	DeletedAt        *string  `json:"deleted_at"`
	ClientUpdatedAt  string   `json:"client_updated_at"`
}

const (
	exerciseBenchID            = "44444444-4444-4444-8444-444444444444"
	exerciseInclineID          = "44444444-4444-4444-8444-444444444455"
	exercisePushUpID           = "44444444-4444-4444-8444-444444444466"
	exerciseRowID              = "44444444-4444-4444-8444-444444444477"
	exerciseLibraryBodySquatID = "44444444-4444-4444-8444-444444444488"
)

func exerciseClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func exerciseLibraryPayload(id, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"name":              "Bench Press",
		"primary_muscle":    "Chest",
		"secondary_muscles": []string{"Triceps", "Anterior Deltoid"},
		"equipment":         "Barbell",
		"cue_notes":         "Retract scapulae, feet planted.",
		"video_url":         nil,
		"is_custom":         false,
		"client_updated_at": clientUpdatedAt,
	}
}

func TestExerciseLifecycleLastWriteWins(t *testing.T) {
	client, token := exerciseClient(t)
	path := "/api/exercises/" + exerciseBenchID

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[contractErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path,
		exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[exerciseLibraryBody]()
	if body.ID != exerciseBenchID || body.Name != "Bench Press" || body.PrimaryMuscle != "Chest" {
		t.Errorf("created exercise = %+v", body)
	}
	if body.IsCustom {
		t.Errorf("is_custom = true, want false for a seeded library row")
	}
	if len(body.SecondaryMuscles) != 2 || body.SecondaryMuscles[0] != "Triceps" {
		t.Errorf("secondary_muscles = %v, want [Triceps Anterior Deltoid]", body.SecondaryMuscles)
	}
	if body.Equipment == nil || *body.Equipment != "Barbell" {
		t.Errorf("equipment = %v, want Barbell", body.Equipment)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live exercise", *body.DeletedAt)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same write at a later server time is a no-op:
	// updated_at does not move.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[exerciseLibraryBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:00:00Z")
	stale["name"] = "Stale Press"
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[exerciseLibraryBody]()
	if body.Name != "Bench Press" {
		t.Errorf("name after stale write = %q, want stored name", body.Name)
	}

	// A newer write replaces the row in full: equipment and
	// secondary muscles can be cleared by the replacement.
	newer := exerciseLibraryPayload(exerciseBenchID, "2026-12-09T10:30:00Z")
	newer["name"] = "Bench Press (Custom)"
	newer["equipment"] = nil
	delete(newer, "secondary_muscles")
	newer["is_custom"] = true
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[exerciseLibraryBody]()
	if body.Name != "Bench Press (Custom)" || !body.IsCustom {
		t.Errorf("exercise after newer write = %+v, want the replacement", body)
	}
	if body.Equipment != nil {
		t.Errorf("equipment = %v after null replacement, want null", *body.Equipment)
	}
	if len(body.SecondaryMuscles) != 0 {
		t.Errorf("secondary_muscles = %v after omitted replacement, want empty", body.SecondaryMuscles)
	}
}

func TestExerciseSoftDeleteAndDeltaPull(t *testing.T) {
	client, token := exerciseClient(t)
	path := "/api/exercises/" + exerciseBenchID

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path,
		exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z")).AssertCreated()

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[exerciseLibraryBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row; GET still returns it.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[exerciseLibraryBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	tombstone := *body.DeletedAt

	// Delta pulls include the tombstone.
	rows := client.WithToken(token).
		GetJSON("/api/exercises?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]exerciseLibraryBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull = %+v, want the single tombstone", rows)
	}

	// A winning repeat delete keeps the original deleted_at but
	// advances client_updated_at, blocking an intervening restore.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[exerciseLibraryBody]()
	if body.DeletedAt == nil || *body.DeletedAt != tombstone {
		t.Errorf("deleted_at after repeat delete = %v, want original %q", body.DeletedAt, tombstone)
	}
	intervening := exerciseLibraryPayload(exerciseBenchID, "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[exerciseLibraryBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// A strictly newer write restores the row.
	restore := exerciseLibraryPayload(exerciseBenchID, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[exerciseLibraryBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}
}

func TestExerciseValidationErrorsUseContractShape(t *testing.T) {
	client, token := exerciseClient(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"missing name", func(p map[string]any) { delete(p, "name") }, "name"},
		{"missing primary_muscle", func(p map[string]any) { delete(p, "primary_muscle") }, "primary_muscle"},
		{"missing is_custom", func(p map[string]any) { delete(p, "is_custom") }, "is_custom"},
		{"invalid video_url", func(p map[string]any) { p["video_url"] = "not a url" }, "video_url"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"invalid client_updated_at", func(p map[string]any) { p["client_updated_at"] = "tomorrow" }, "client_updated_at"},
		{"missing id", func(p map[string]any) { delete(p, "id") }, "id"},
		{"invalid id", func(p map[string]any) { p["id"] = "not-a-uuid" }, "id"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed updated_at", func(p map[string]any) { p["updated_at"] = "2026-12-09T08:05:00Z" }, "updated_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
		{"unknown field", func(p map[string]any) { p["bogus_field"] = "x" }, "bogus_field"},
		{"secondary_muscles wrong type", func(p map[string]any) { p["secondary_muscles"] = "Triceps" }, "secondary_muscles"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z")
			tc.mutate(payload)
			pathID := exerciseBenchID
			if id, ok := payload["id"].(string); ok {
				if _, err := uuid.Parse(id); err == nil {
					pathID = id
				}
			}

			res := client.WithToken(token).PutJSON("/api/exercises/"+pathID, payload)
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
	res := client.WithToken(token).PutJSON("/api/exercises/"+exerciseInclineID,
		exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestExerciseBrowseFilters(t *testing.T) {
	client, token := exerciseClient(t)

	seed := []struct {
		id        string
		name      string
		primary   string
		secondary []string
		equipment any
	}{
		{exerciseBenchID, "Bench Press", "Chest", []string{"Triceps"}, "Barbell"},
		{exerciseInclineID, "Incline Dumbbell Press", "Chest", []string{"Anterior Deltoid"}, "Dumbbell"},
		{exercisePushUpID, "Push-Up", "Chest", nil, nil},
		{exerciseRowID, "Barbell Row", "Back", []string{"Biceps"}, "Barbell"},
		{exerciseLibraryBodySquatID, "Bodyweight Squat", "Quadriceps", nil, "bodyweight"},
	}
	for _, row := range seed {
		payload := exerciseLibraryPayload(row.id, "2026-12-09T09:30:00Z")
		payload["name"] = row.name
		payload["primary_muscle"] = row.primary
		payload["equipment"] = row.equipment
		if row.secondary == nil {
			delete(payload, "secondary_muscles")
		} else {
			payload["secondary_muscles"] = row.secondary
		}
		client.WithToken(token).PutJSON("/api/exercises/"+row.id, payload).AssertCreated()
	}

	// The contract shape always carries secondary_muscles as an
	// array, even when the stored column is null.
	raw := client.WithToken(token).GetJSON("/api/exercises/" + exercisePushUpID).
		AssertOK().JSON[map[string]any]()
	if list, ok := raw["secondary_muscles"].([]any); !ok || len(list) != 0 {
		t.Errorf("secondary_muscles = %v, want an empty array", raw["secondary_muscles"])
	}

	dumbbellProfileID := "d1111111-1111-4111-8111-111111111111"
	client.WithToken(token).PutJSON("/api/gym-profiles/"+dumbbellProfileID, map[string]any{
		"id":                dumbbellProfileID,
		"name":              "Dumbbell Only",
		"equipment":         []string{"Dumbbell"},
		"client_updated_at": "2026-12-09T09:30:00Z",
	}).AssertCreated()

	names := func(query string) map[string]bool {
		t.Helper()
		rows := client.WithToken(token).GetJSON("/api/exercises?" + query).
			AssertOK().JSON[[]exerciseLibraryBody]()
		out := map[string]bool{}
		for _, row := range rows {
			out[row.Name] = true
		}

		return out
	}

	// q searches the name, case-insensitively.
	if got := names("q=press"); len(got) != 2 || !got["Bench Press"] || !got["Incline Dumbbell Press"] {
		t.Errorf("q=press = %v, want both presses", got)
	}
	if got := names("q=BENCH"); len(got) != 1 || !got["Bench Press"] {
		t.Errorf("q=BENCH = %v, want Bench Press only", got)
	}

	// muscle matches the primary muscle, case-insensitively, and
	// also secondary muscles.
	if got := names("muscle=chest"); len(got) != 3 || !got["Push-Up"] {
		t.Errorf("muscle=chest = %v, want the three chest exercises", got)
	}
	if got := names("muscle=Triceps"); len(got) != 1 || !got["Bench Press"] {
		t.Errorf("muscle=Triceps = %v, want Bench Press via its secondary muscle", got)
	}
	if got := names("muscle=biceps"); len(got) != 1 || !got["Barbell Row"] {
		t.Errorf("muscle=biceps = %v, want Barbell Row via its secondary muscle", got)
	}

	// The gym profile filter keeps exercises whose equipment the
	// profile has, plus the ones needing no equipment at all; the
	// Barbell exercises are excluded.
	got := names("gym_profile_id=" + dumbbellProfileID)
	want := map[string]bool{"Incline Dumbbell Press": true, "Push-Up": true, "Bodyweight Squat": true}
	if len(got) != len(want) {
		t.Errorf("gym_profile_id filter = %v, want %v", got, want)
	}
	for name := range want {
		if !got[name] {
			t.Errorf("gym_profile_id filter = %v, want %q included", got, name)
		}
	}
	if got["Bench Press"] || got["Barbell Row"] {
		t.Errorf("gym_profile_id filter = %v, want Barbell exercises excluded", got)
	}

	// Filters compose.
	if got := names("q=press&gym_profile_id=" + dumbbellProfileID); len(got) != 1 || !got["Incline Dumbbell Press"] {
		t.Errorf("q=press with dumbbell profile = %v, want Incline Dumbbell Press only", got)
	}

	// An unknown gym profile id fails validation, as does a
	// malformed one.
	res := client.WithToken(token).GetJSON("/api/exercises?gym_profile_id=99999999-9999-4999-8999-999999999999")
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["gym_profile_id"]) == 0 {
		t.Errorf("unknown profile fields = %v, want a gym_profile_id error", errBody.Error.Fields)
	}
	client.WithToken(token).GetJSON("/api/exercises?gym_profile_id=banana").AssertBadRequest()

	// Browse filters exclude soft-deleted rows: after deleting
	// Bench Press, the search no longer offers it, while the
	// unfiltered delta pull still carries its tombstone.
	client.WithToken(token).
		DeleteJSON("/api/exercises/" + exerciseBenchID + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK()
	if got := names("q=bench"); len(got) != 0 {
		t.Errorf("q=bench after delete = %v, want no live matches", got)
	}

	// A filtered delta pull (updated_since present) still carries
	// the tombstone, narrowed by the same filters, so a client
	// syncing a filtered list learns about the deletion.
	delta := client.WithToken(token).
		GetJSON("/api/exercises?q=bench&updated_since=2026-01-01T00:00:00Z").
		AssertOK().JSON[[]exerciseLibraryBody]()
	if len(delta) != 1 || delta[0].ID != exerciseBenchID || delta[0].DeletedAt == nil {
		t.Errorf("filtered delta pull = %+v, want the single Bench Press tombstone", delta)
	}
	rows := client.WithToken(token).GetJSON("/api/exercises").AssertOK().JSON[[]exerciseLibraryBody]()
	found := false
	for _, row := range rows {
		if row.ID == exerciseBenchID && row.DeletedAt != nil {
			found = true
		}
	}
	if !found {
		t.Errorf("full pull = %v ids, want the Bench Press tombstone included", rows)
	}

	// A soft-deleted gym profile cannot filter any more.
	client.WithToken(token).
		DeleteJSON("/api/gym-profiles/" + dumbbellProfileID + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK()
	client.WithToken(token).GetJSON("/api/exercises?gym_profile_id=" + dumbbellProfileID).AssertBadRequest()
}

func TestExercisesRequireAuth(t *testing.T) {
	client, _ := exerciseClient(t)
	path := "/api/exercises/" + exerciseBenchID

	client.GetJSON("/api/exercises").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()

	res := client.GetJSON("/api/exercises")
	body := res.JSON[contractErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}
