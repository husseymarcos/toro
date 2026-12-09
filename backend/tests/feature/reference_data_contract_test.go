package feature_test

import (
	"testing"
)

// TestReferenceDataResponsesMatchOpenAPISchemas validates raw
// response bodies against the property sets declared by the
// Exercise, GymProfile, and Shoe schemas in openapi.yaml. Typed
// decoding cannot distinguish an omitted required key from a
// valid null (deleted_at), so these assertions work on the raw
// JSON maps: every schema property must be present, no extra keys
// may leak, and the array/number/boolean-typed properties must
// carry JSON values of the declared kind.
func TestReferenceDataResponsesMatchOpenAPISchemas(t *testing.T) {
	client, token := exerciseClient(t)

	exerciseKeys := []string{
		"id", "name", "primary_muscle", "secondary_muscles", "equipment",
		"cue_notes", "video_url", "is_custom",
		"created_at", "updated_at", "deleted_at", "client_updated_at",
	}
	gymProfileKeys := []string{
		"id", "name", "equipment",
		"created_at", "updated_at", "deleted_at", "client_updated_at",
	}
	shoeKeys := []string{
		"id", "name", "retired_at", "start_km", "total_km",
		"created_at", "updated_at", "deleted_at", "client_updated_at",
	}

	// Exercise: create without secondary muscles, so the stored
	// column is null and the response must still emit an array.
	exercise := exerciseLibraryPayload(exerciseBenchID, "2026-12-09T09:30:00Z")
	delete(exercise, "secondary_muscles")
	created := client.WithToken(token).PutJSON("/api/exercises/"+exerciseBenchID, exercise)
	created.AssertCreated()
	raw := created.JSON[map[string]any]()
	assertExactKeys(t, "exercise create", raw, exerciseKeys)
	if _, ok := raw["secondary_muscles"].([]any); !ok {
		t.Errorf("exercise secondary_muscles = %T, want a JSON array", raw["secondary_muscles"])
	}
	if _, ok := raw["is_custom"].(bool); !ok {
		t.Errorf("exercise is_custom = %T, want a JSON boolean", raw["is_custom"])
	}
	assertLiveTombstoneKey(t, "exercise create", raw)

	raw = client.WithToken(token).GetJSON("/api/exercises/" + exerciseBenchID).
		AssertOK().JSON[map[string]any]()
	assertExactKeys(t, "exercise get", raw, exerciseKeys)
	if _, ok := raw["secondary_muscles"].([]any); !ok {
		t.Errorf("exercise get secondary_muscles = %T, want a JSON array", raw["secondary_muscles"])
	}
	assertLiveTombstoneKey(t, "exercise get", raw)

	list := client.WithToken(token).GetJSON("/api/exercises").
		AssertOK().JSON[[]map[string]any]()
	if len(list) != 1 {
		t.Fatalf("exercise list = %d rows, want 1", len(list))
	}
	assertExactKeys(t, "exercise list row", list[0], exerciseKeys)
	if _, ok := list[0]["secondary_muscles"].([]any); !ok {
		t.Errorf("exercise list secondary_muscles = %T, want a JSON array", list[0]["secondary_muscles"])
	}
	assertLiveTombstoneKey(t, "exercise list row", list[0])

	// Gym profile: create without equipment (null column), the
	// response must still emit an array.
	profile := gymProfilePayload(gymProfileID1, "2026-12-09T09:30:00Z")
	delete(profile, "equipment")
	created = client.WithToken(token).PutJSON("/api/gym-profiles/"+gymProfileID1, profile)
	created.AssertCreated()
	raw = created.JSON[map[string]any]()
	assertExactKeys(t, "gym profile create", raw, gymProfileKeys)
	if _, ok := raw["equipment"].([]any); !ok {
		t.Errorf("gym profile equipment = %T, want a JSON array", raw["equipment"])
	}
	assertLiveTombstoneKey(t, "gym profile create", raw)

	raw = client.WithToken(token).GetJSON("/api/gym-profiles/" + gymProfileID1).
		AssertOK().JSON[map[string]any]()
	assertExactKeys(t, "gym profile get", raw, gymProfileKeys)
	if _, ok := raw["equipment"].([]any); !ok {
		t.Errorf("gym profile get equipment = %T, want a JSON array", raw["equipment"])
	}
	assertLiveTombstoneKey(t, "gym profile get", raw)

	list = client.WithToken(token).GetJSON("/api/gym-profiles").
		AssertOK().JSON[[]map[string]any]()
	if len(list) != 1 {
		t.Fatalf("gym profile list = %d rows, want 1", len(list))
	}
	assertExactKeys(t, "gym profile list row", list[0], gymProfileKeys)
	if _, ok := list[0]["equipment"].([]any); !ok {
		t.Errorf("gym profile list equipment = %T, want a JSON array", list[0]["equipment"])
	}
	assertLiveTombstoneKey(t, "gym profile list row", list[0])

	// Shoe: total_km is required and numeric in every response.
	created = client.WithToken(token).PutJSON("/api/shoes/"+shoeID1,
		shoePayload(shoeID1, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	raw = created.JSON[map[string]any]()
	assertExactKeys(t, "shoe create", raw, shoeKeys)
	if _, ok := raw["total_km"].(float64); !ok {
		t.Errorf("shoe total_km = %T, want a JSON number", raw["total_km"])
	}
	if _, ok := raw["start_km"].(float64); !ok {
		t.Errorf("shoe start_km = %T, want a JSON number", raw["start_km"])
	}
	assertLiveTombstoneKey(t, "shoe create", raw)

	raw = client.WithToken(token).GetJSON("/api/shoes/" + shoeID1).
		AssertOK().JSON[map[string]any]()
	assertExactKeys(t, "shoe get", raw, shoeKeys)
	if _, ok := raw["total_km"].(float64); !ok {
		t.Errorf("shoe get total_km = %T, want a JSON number", raw["total_km"])
	}
	assertLiveTombstoneKey(t, "shoe get", raw)

	list = client.WithToken(token).GetJSON("/api/shoes").
		AssertOK().JSON[[]map[string]any]()
	if len(list) != 1 {
		t.Fatalf("shoe list = %d rows, want 1", len(list))
	}
	assertExactKeys(t, "shoe list row", list[0], shoeKeys)
	if _, ok := list[0]["total_km"].(float64); !ok {
		t.Errorf("shoe list total_km = %T, want a JSON number", list[0]["total_km"])
	}
	assertLiveTombstoneKey(t, "shoe list row", list[0])
}

// assertExactKeys fails unless raw carries exactly the schema
// properties in want: no missing required keys, no leaked extras.
func assertExactKeys(t *testing.T, what string, raw map[string]any, want []string) {
	t.Helper()

	if len(raw) != len(want) {
		t.Errorf("%s keys = %v, want exactly %v", what, keysOf(raw), want)
	}
	for _, key := range want {
		if _, ok := raw[key]; !ok {
			t.Errorf("%s missing required key %q (keys: %v)", what, key, keysOf(raw))
		}
	}
}

// assertLiveTombstoneKey fails unless deleted_at is present and
// null, the live-row shape every synced schema requires. Decoding
// into a typed struct cannot tell this from an omitted key.
func assertLiveTombstoneKey(t *testing.T, what string, raw map[string]any) {
	t.Helper()

	value, ok := raw["deleted_at"]
	if !ok {
		t.Errorf("%s missing deleted_at key", what)
	}
	if value != nil {
		t.Errorf("%s deleted_at = %v, want present and null on a live row", what, value)
	}
}

func keysOf(raw map[string]any) []string {
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}

	return keys
}
