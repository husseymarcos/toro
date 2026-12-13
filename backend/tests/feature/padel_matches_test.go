package feature_test

import (
	"math"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/tests"
)

type padelMatchBody struct {
	ID              string   `json:"id"`
	PlayedDate      string   `json:"played_date"`
	Status          string   `json:"status"`
	DurationSec     *int64   `json:"duration_sec"`
	RPE             *float64 `json:"rpe"`
	PartnerName     *string  `json:"partner_name"`
	OpponentNames   []string `json:"opponent_names"`
	Result          *string  `json:"result"`
	ScoreText       *string  `json:"score_text"`
	Notes           *string  `json:"notes"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	DeletedAt       *string  `json:"deleted_at"`
	ClientUpdatedAt string   `json:"client_updated_at"`
}

const (
	padelMatchID1 = "88888888-8888-4888-8888-888888888888"
	padelMatchID2 = "88888888-8888-4888-8888-888888888889"
	padelMatchID3 = "88888888-8888-4888-8888-88888888888a"
)

func padelClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func padelPayload(id, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":             id,
		"played_date":    "2026-12-07",
		"status":         "completed",
		"duration_sec":   5400,
		"rpe":            8.0,
		"partner_name":   "Alex",
		"opponent_names": []string{"Sam", "Jo"},
		"result":         "won",
		"score_text":     "6-3, 6-4",
		"notes":          nil,
		"client_updated_at": clientUpdatedAt,
	}
}

func TestPadelMatchLifecycleLastWriteWins(t *testing.T) {
	client, token := padelClient(t)
	path := "/api/padel-matches/" + padelMatchID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[contractErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path,
		padelPayload(padelMatchID1, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[padelMatchBody]()
	if body.ID != padelMatchID1 || body.PlayedDate != "2026-12-07" || body.Status != "completed" {
		t.Errorf("created padel match = %+v", body)
	}
	if body.DurationSec == nil || *body.DurationSec != 5400 {
		t.Errorf("duration_sec = %v, want 5400", body.DurationSec)
	}
	if body.RPE == nil || *body.RPE != 8 {
		t.Errorf("rpe = %v, want 8", body.RPE)
	}
	if body.PartnerName == nil || *body.PartnerName != "Alex" {
		t.Errorf("partner_name = %v, want Alex", body.PartnerName)
	}
	if len(body.OpponentNames) != 2 || body.OpponentNames[0] != "Sam" || body.OpponentNames[1] != "Jo" {
		t.Errorf("opponent_names = %v, want [Sam Jo]", body.OpponentNames)
	}
	if body.Result == nil || *body.Result != "won" {
		t.Errorf("result = %v, want won", body.Result)
	}
	if body.ScoreText == nil || *body.ScoreText != "6-3, 6-4" {
		t.Errorf("score_text = %v, want 6-3, 6-4", body.ScoreText)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live match", *body.DeletedAt)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same write at a later server time is a no-op:
	// updated_at does not move.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		padelPayload(padelMatchID1, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[padelMatchBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := padelPayload(padelMatchID1, "2026-12-09T09:00:00Z")
	stale["partner_name"] = "Stale Partner"
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[padelMatchBody]()
	if body.PartnerName == nil || *body.PartnerName != "Alex" {
		t.Errorf("partner_name after stale write = %v, want stored Alex", body.PartnerName)
	}

	// A newer write replaces the row in full.
	newer := padelPayload(padelMatchID1, "2026-12-09T10:30:00Z")
	newer["result"] = "lost"
	delete(newer, "duration_sec")
	delete(newer, "rpe")
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[padelMatchBody]()
	if body.Result == nil || *body.Result != "lost" {
		t.Errorf("result = %v after newer write, want the new lost", body.Result)
	}
	if body.DurationSec != nil || body.RPE != nil {
		t.Errorf("duration_sec/rpe = %v/%v after omitted replacement, want nulls", body.DurationSec, body.RPE)
	}
}

func TestPadelMatchSoftDeleteAndDeltaPull(t *testing.T) {
	client, token := padelClient(t)
	path := "/api/padel-matches/" + padelMatchID1

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	client.WithToken(token).PutJSON(path,
		padelPayload(padelMatchID1, "2026-12-09T09:30:00Z")).AssertCreated()

	// A stale delete is a no-op returning the live row.
	body := client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T09:00:00Z").
		AssertOK().JSON[padelMatchBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after stale delete, want null", *body.DeletedAt)
	}

	// A winning delete tombstones the row; GET still returns it.
	client.TravelTo(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK().JSON[padelMatchBody]()
	if body.DeletedAt == nil {
		t.Fatal("deleted_at = null after winning delete, want a tombstone")
	}
	tombstone := *body.DeletedAt

	// Delta pulls include the tombstone.
	rows := client.WithToken(token).
		GetJSON("/api/padel-matches?updated_since=2026-12-09T10:00:00Z").
		AssertOK().JSON[[]padelMatchBody]()
	if len(rows) != 1 || rows[0].DeletedAt == nil {
		t.Errorf("delta pull = %+v, want the single tombstone", rows)
	}

	// A winning repeat delete keeps the original deleted_at but
	// advances client_updated_at, blocking an intervening restore.
	body = client.WithToken(token).
		DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z").
		AssertOK().JSON[padelMatchBody]()
	if body.DeletedAt == nil || *body.DeletedAt != tombstone {
		t.Errorf("deleted_at after repeat delete = %v, want original %q", body.DeletedAt, tombstone)
	}
	intervening := padelPayload(padelMatchID1, "2026-12-09T10:30:00Z")
	body = client.WithToken(token).PutJSON(path, intervening).AssertOK().JSON[padelMatchBody]()
	if body.DeletedAt == nil {
		t.Error("write older than the repeat delete restored the row")
	}

	// A strictly newer write restores the row.
	restore := padelPayload(padelMatchID1, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restore).AssertOK().JSON[padelMatchBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want null", *body.DeletedAt)
	}
}

func TestPadelMatchValidationErrorsUseContractShape(t *testing.T) {
	client, token := padelClient(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"missing played_date", func(p map[string]any) { delete(p, "played_date") }, "played_date"},
		{"malformed played_date", func(p map[string]any) { p["played_date"] = "07/12/2026" }, "played_date"},
		{"missing status", func(p map[string]any) { delete(p, "status") }, "status"},
		{"unknown status", func(p map[string]any) { p["status"] = "played" }, "status"},
		{"negative duration_sec", func(p map[string]any) { p["duration_sec"] = -60 }, "duration_sec"},
		{"rpe below range", func(p map[string]any) { p["rpe"] = 0.5 }, "rpe"},
		{"rpe above range", func(p map[string]any) { p["rpe"] = 11.0 }, "rpe"},
		{"unknown result", func(p map[string]any) { p["result"] = "drew" }, "result"},
		{"three opponents", func(p map[string]any) {
			p["opponent_names"] = []string{"Sam", "Jo", "Kim"}
		}, "opponent_names"},
		{"missing client_updated_at", func(p map[string]any) { delete(p, "client_updated_at") }, "client_updated_at"},
		{"server-managed created_at", func(p map[string]any) { p["created_at"] = "2026-12-09T08:05:00Z" }, "created_at"},
		{"server-managed deleted_at", func(p map[string]any) { p["deleted_at"] = nil }, "deleted_at"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := padelPayload(padelMatchID1, "2026-12-09T09:30:00Z")
			tc.mutate(payload)

			res := client.WithToken(token).PutJSON("/api/padel-matches/"+padelMatchID1, payload)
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
	res := client.WithToken(token).PutJSON("/api/padel-matches/"+padelMatchID2,
		padelPayload(padelMatchID1, "2026-12-09T09:30:00Z"))
	res.AssertBadRequest()
	if errBody := res.JSON[contractErrorBody](); len(errBody.Error.Fields["id"]) == 0 {
		t.Errorf("path mismatch fields = %v, want an id error", errBody.Error.Fields)
	}
}

func TestPadelMatchesRequireAuth(t *testing.T) {
	client, _ := padelClient(t)
	path := "/api/padel-matches/" + padelMatchID1

	client.GetJSON("/api/padel-matches").AssertUnauthorized()
	client.GetJSON(path).AssertUnauthorized()
	client.PutJSON(path, padelPayload(padelMatchID1, "2026-12-09T09:30:00Z")).AssertUnauthorized()
	client.DeleteJSON(path).AssertUnauthorized()

	res := client.GetJSON("/api/padel-matches")
	body := res.JSON[contractErrorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the contract unauthorized error", body.Error)
	}
}

// TestPadelMatchContributesToTrainingLoad is the issue #79 load
// acceptance proof: a completed padel match contributes session
// RPE x duration (90 min x RPE 8 = 720 load, 120 stress on the TSS
// scale) to the unified training-load model (#62) alongside
// workouts, while planned and soft-deleted matches contribute
// nothing.
func TestPadelMatchContributesToTrainingLoad(t *testing.T) {
	client, token := padelClient(t)
	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))

	// Completed match, Monday 2026-12-07: 90 min at RPE 8.
	played := padelPayload(padelMatchID1, "2026-12-09T09:30:00Z")
	client.WithToken(token).PutJSON("/api/padel-matches/"+padelMatchID1, played).AssertCreated()

	// Planned match, Tuesday: must not count.
	planned := padelPayload(padelMatchID2, "2026-12-09T09:30:00Z")
	planned["played_date"] = "2026-12-08"
	planned["status"] = "planned"
	planned["duration_sec"] = 3600
	planned["rpe"] = 10.0
	client.WithToken(token).PutJSON("/api/padel-matches/"+padelMatchID2, planned).AssertCreated()

	// Completed match on Wednesday, then soft-deleted: must not count.
	deleted := padelPayload(padelMatchID3, "2026-12-09T09:30:00Z")
	deleted["played_date"] = "2026-12-09"
	deleted["duration_sec"] = 3600
	deleted["rpe"] = 10.0
	client.WithToken(token).PutJSON("/api/padel-matches/"+padelMatchID3, deleted).AssertCreated()
	client.WithToken(token).
		DeleteJSON("/api/padel-matches/" + padelMatchID3 + "?client_updated_at=2026-12-09T10:00:00Z").
		AssertOK()

	// A completed lift on Wednesday (60 min at RPE 6: load 360,
	// stress 60) shares the series with the padel match.
	analyticsWorkout(t, client, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		"lift", "completed", "2026-12-09", analyticsInt(3600), analyticsFloat(6))

	body := client.WithToken(token).
		GetJSON("/api/analytics?from=2026-12-07&to=2026-12-13").
		AssertOK().JSON[analyticsBody]()

	if len(body.WeeklyLoad) != 1 {
		t.Fatalf("weekly_load = %+v, want the single week of 2026-12-07", body.WeeklyLoad)
	}
	week := body.WeeklyLoad[0]
	if week.Total != 1080 {
		t.Errorf("weekly total = %v, want 1080 (720 padel + 360 lift)", week.Total)
	}
	if week.ByDiscipline["padel"] != 720 {
		t.Errorf("weekly by_discipline[padel] = %v, want 720 (90 min x RPE 8)", week.ByDiscipline["padel"])
	}
	if week.ByDiscipline["lift"] != 360 {
		t.Errorf("weekly by_discipline[lift] = %v, want 360 (60 min x RPE 6)", week.ByDiscipline["lift"])
	}

	byDate := map[string]analyticsDailyObs{}
	for _, day := range body.DailyTrainingLoad {
		byDate[day.Date] = day
	}
	monday, ok := byDate["2026-12-07"]
	if !ok {
		t.Fatalf("daily_training_load has no 2026-12-07 point: %+v", body.DailyTrainingLoad)
	}
	if monday.Stress != 120 {
		t.Errorf("2026-12-07 stress = %v, want 120 (720 / 6)", monday.Stress)
	}
	if math.Abs(monday.ATL-17.142857142857142) > 1e-9 {
		t.Errorf("2026-12-07 ATL = %v, want 120/7", monday.ATL)
	}
	if math.Abs(monday.CTL-2.857142857142857) > 1e-9 {
		t.Errorf("2026-12-07 CTL = %v, want 120/42", monday.CTL)
	}
	if wednesday, ok := byDate["2026-12-09"]; !ok {
		t.Errorf("daily_training_load has no 2026-12-09 point")
	} else if wednesday.Stress != 60 {
		t.Errorf("2026-12-09 stress = %v, want 60 (lift only; planned and deleted padel matches excluded)", wednesday.Stress)
	}
}
