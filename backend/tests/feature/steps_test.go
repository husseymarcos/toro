package feature_test

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/tests"
)

type stepBucketBody struct {
	ID              string   `json:"id"`
	Date            string   `json:"date"`
	Hour            int64    `json:"hour"`
	Steps           int64    `json:"steps"`
	DistanceM       *float64 `json:"distance_m"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	DeletedAt       *string  `json:"deleted_at"`
	ClientUpdatedAt string   `json:"client_updated_at"`
}

type appSettingsBody struct {
	ID              string  `json:"id"`
	DailyStepGoal   *int64  `json:"daily_step_goal"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	DeletedAt       *string `json:"deleted_at"`
	ClientUpdatedAt string  `json:"client_updated_at"`
}

const (
	stepBucketID1 = "99999999-9999-4999-8999-999999999991"
	stepBucketID2 = "99999999-9999-4999-8999-999999999992"
	stepBucketID3 = "99999999-9999-4999-8999-999999999993"
)

func stepsClient(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	return client, token
}

func stepBucketPayload(id, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id,
		"date":              "2026-12-09",
		"hour":              8,
		"steps":             320,
		"distance_m":        250.5,
		"client_updated_at": clientUpdatedAt,
	}
}

func TestStepBucketLifecycleLastWriteWins(t *testing.T) {
	client, token := stepsClient(t)
	path := "/api/step-buckets/" + stepBucketID1

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()
	if body := res.JSON[contractErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 code = %q, want not_found", body.Error.Code)
	}

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path,
		stepBucketPayload(stepBucketID1, "2026-12-09T09:30:00Z"))
	created.AssertCreated()
	body := created.JSON[stepBucketBody]()
	if body.ID != stepBucketID1 || body.Date != "2026-12-09" || body.Hour != 8 || body.Steps != 320 {
		t.Errorf("created step bucket = %+v", body)
	}
	if body.DistanceM == nil || *body.DistanceM != 250.5 {
		t.Errorf("distance_m = %v, want 250.5", body.DistanceM)
	}
	if body.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want null on a live bucket", *body.DeletedAt)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replaying the same write at a later server time is a no-op:
	// updated_at does not move.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path,
		stepBucketPayload(stepBucketID1, "2026-12-09T09:30:00Z"))
	replay.AssertOK()
	if got := replay.JSON[stepBucketBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	// An older client_updated_at does not overwrite newer data.
	stale := stepBucketPayload(stepBucketID1, "2026-12-09T09:00:00Z")
	stale["steps"] = 1
	body = client.WithToken(token).PutJSON(path, stale).AssertOK().JSON[stepBucketBody]()
	if body.Steps != 320 {
		t.Errorf("steps after stale write = %d, want stored 320", body.Steps)
	}

	// A newer write replaces the bucket in full.
	newer := stepBucketPayload(stepBucketID1, "2026-12-09T10:00:00Z")
	newer["steps"] = 400
	newer["distance_m"] = nil
	body = client.WithToken(token).PutJSON(path, newer).AssertOK().JSON[stepBucketBody]()
	if body.Steps != 400 || body.DistanceM != nil {
		t.Errorf("bucket after newer write = %+v, want steps 400 and null distance", body)
	}

	// Validation: hour and steps ranges, unknown fields, id mismatch.
	badHour := stepBucketPayload(stepBucketID2, "2026-12-09T10:00:00Z")
	badHour["hour"] = 24
	bad := client.WithToken(token).PutJSON("/api/step-buckets/"+stepBucketID2, badHour)
	bad.AssertBadRequest()
	if fields := bad.JSON[contractErrorBody]().Error.Fields; fields["hour"] == nil {
		t.Errorf("hour=24 fields = %v, want an hour error", fields)
	}

	badSteps := stepBucketPayload(stepBucketID2, "2026-12-09T10:00:00Z")
	badSteps["steps"] = -5
	bad = client.WithToken(token).PutJSON("/api/step-buckets/"+stepBucketID2, badSteps)
	bad.AssertBadRequest()

	unknown := stepBucketPayload(stepBucketID2, "2026-12-09T10:00:00Z")
	unknown["bogus"] = true
	bad = client.WithToken(token).PutJSON("/api/step-buckets/"+stepBucketID2, unknown)
	bad.AssertBadRequest()
	if fields := bad.JSON[contractErrorBody]().Error.Fields; fields["bogus"] == nil {
		t.Errorf("unknown field fields = %v, want a bogus error", fields)
	}

	mismatch := client.WithToken(token).PutJSON("/api/step-buckets/"+stepBucketID2,
		stepBucketPayload(stepBucketID3, "2026-12-09T10:00:00Z"))
	mismatch.AssertBadRequest()

	// Soft delete tombstones; a strictly newer write restores.
	deleted := client.WithToken(token).DeleteJSON(path + "?client_updated_at=2026-12-09T11:00:00Z")
	deleted.AssertOK()
	body = deleted.JSON[stepBucketBody]()
	if body.DeletedAt == nil {
		t.Errorf("deleted_at after delete = %v, want a tombstone", body.DeletedAt)
	}
	shown := client.WithToken(token).GetJSON(path).AssertOK().JSON[stepBucketBody]()
	if shown.DeletedAt == nil {
		t.Errorf("show after delete = %+v, want the tombstone preserved", shown)
	}

	restored := stepBucketPayload(stepBucketID1, "2026-12-09T12:00:00Z")
	body = client.WithToken(token).PutJSON(path, restored).AssertOK().JSON[stepBucketBody]()
	if body.DeletedAt != nil {
		t.Errorf("deleted_at after restore = %v, want null", *body.DeletedAt)
	}

	// Delta pull: rows changed at/after updated_since, tombstones
	// included.
	rows := client.WithToken(token).
		GetJSON("/api/step-buckets?updated_since=2026-12-09T00:00:00Z").
		AssertOK().JSON[[]stepBucketBody]()
	found := false
	for _, row := range rows {
		if row.ID == stepBucketID1 {
			found = true
		}
	}
	if !found {
		t.Errorf("delta pull = %+v, want bucket %s included", rows, stepBucketID1)
	}
}

type stepSummaryBody struct {
	From       string `json:"from"`
	To         string `json:"to"`
	On         string `json:"on"`
	Goal       *int64 `json:"goal"`
	TodaySteps int64  `json:"today_steps"`
	Hourly     []struct {
		Hour      int64    `json:"hour"`
		Steps     int64    `json:"steps"`
		DistanceM *float64 `json:"distance_m"`
	} `json:"hourly"`
	Daily []struct {
		Date      string   `json:"date"`
		Steps     int64    `json:"steps"`
		DistanceM *float64 `json:"distance_m"`
	} `json:"daily"`
	Weekly []struct {
		WeekStart string   `json:"week_start"`
		Steps     int64    `json:"steps"`
		DistanceM *float64 `json:"distance_m"`
	} `json:"weekly"`
}

func putStepBucket(t *testing.T, client *laraveltest.Client, token, id, day string, hour, stepsTotal int64, distance *float64) {
	t.Helper()

	payload := map[string]any{
		"id":                id,
		"date":              day,
		"hour":              hour,
		"steps":             stepsTotal,
		"distance_m":        distance,
		"client_updated_at": "2026-12-09T10:00:00Z",
	}
	client.WithToken(token).PutJSON("/api/step-buckets/"+id, payload).AssertCreated()
}

func TestStepSummaryEndpoint(t *testing.T) {
	client, token := stepsClient(t)

	client.TravelTo(time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC))

	d1 := 80.0
	putStepBucket(t, client, token, stepBucketID1, "2026-12-09", 8, 100, &d1)
	putStepBucket(t, client, token, stepBucketID2, "2026-12-09", 9, 50, nil)
	putStepBucket(t, client, token, stepBucketID3, "2026-12-08", 18, 200, nil)

	goal := int64(8000)
	settingsPath := "/api/app-settings/" + models.AppSettingsSingletonID
	client.WithToken(token).PutJSON(settingsPath, map[string]any{
		"id":                models.AppSettingsSingletonID,
		"daily_step_goal":   goal,
		"client_updated_at": "2026-12-09T10:00:00Z",
	}).AssertCreated()

	summary := client.WithToken(token).
		GetJSON("/api/steps/summary?from=2026-12-08&to=2026-12-09&date=2026-12-09").
		AssertOK().JSON[stepSummaryBody]()

	if summary.Goal == nil || *summary.Goal != 8000 {
		t.Errorf("goal = %v, want 8000", summary.Goal)
	}
	if summary.TodaySteps != 150 {
		t.Errorf("today_steps = %d, want 150", summary.TodaySteps)
	}
	if len(summary.Hourly) != 24 {
		t.Fatalf("hourly = %d entries, want 24", len(summary.Hourly))
	}
	if summary.Hourly[8].Steps != 100 || summary.Hourly[8].DistanceM == nil || *summary.Hourly[8].DistanceM != 80 {
		t.Errorf("hourly[8] = %+v, want 100 steps / 80m", summary.Hourly[8])
	}
	if summary.Hourly[9].Steps != 50 || summary.Hourly[10].Steps != 0 {
		t.Errorf("hourly[9]=%+v hourly[10]=%+v, want 50 and a zero-filled hour", summary.Hourly[9], summary.Hourly[10])
	}
	if len(summary.Daily) != 2 ||
		summary.Daily[0].Date != "2026-12-08" || summary.Daily[0].Steps != 200 ||
		summary.Daily[1].Date != "2026-12-09" || summary.Daily[1].Steps != 150 {
		t.Errorf("daily = %+v, want [2026-12-08:200, 2026-12-09:150]", summary.Daily)
	}
	// 2026-12-08 (Tue) and 2026-12-09 (Wed) share the week of Mon 2026-12-07.
	if len(summary.Weekly) != 1 || summary.Weekly[0].WeekStart != "2026-12-07" || summary.Weekly[0].Steps != 350 {
		t.Errorf("weekly = %+v, want one week starting 2026-12-07 with 350 steps", summary.Weekly)
	}

	// The hourly day may sit outside the trend range; its total
	// still reports.
	outside := client.WithToken(token).
		GetJSON("/api/steps/summary?from=2026-12-09&to=2026-12-09&date=2026-12-08").
		AssertOK().JSON[stepSummaryBody]()
	if outside.TodaySteps != 200 || outside.Hourly[18].Steps != 200 {
		t.Errorf("outside-range day: today_steps=%d hourly[18]=%+v, want 200/200",
			outside.TodaySteps, outside.Hourly[18])
	}

	// Defaults: trailing seven days ending today.
	defaults := client.WithToken(token).GetJSON("/api/steps/summary").AssertOK().JSON[stepSummaryBody]()
	if len(defaults.Daily) != 7 || defaults.To != "2026-12-09" || defaults.From != "2026-12-03" {
		t.Errorf("default range = %s..%s (%d days), want 2026-12-03..2026-12-09 (7)",
			defaults.From, defaults.To, len(defaults.Daily))
	}

	// Validation: inverted range and malformed dates are 400s.
	client.WithToken(token).
		GetJSON("/api/steps/summary?from=2026-12-09&to=2026-12-08").
		AssertBadRequest()
	client.WithToken(token).
		GetJSON("/api/steps/summary?from=2026-13-01").
		AssertBadRequest()
}

func TestAppSettingsLifecycle(t *testing.T) {
	client, token := stepsClient(t)
	path := "/api/app-settings/" + models.AppSettingsSingletonID

	res := client.WithToken(token).GetJSON(path)
	res.AssertNotFound()

	client.TravelTo(time.Date(2026, 12, 9, 8, 5, 0, 0, time.UTC))
	created := client.WithToken(token).PutJSON(path, map[string]any{
		"id":                models.AppSettingsSingletonID,
		"daily_step_goal":   10000,
		"client_updated_at": "2026-12-09T09:30:00Z",
	})
	created.AssertCreated()
	body := created.JSON[appSettingsBody]()
	if body.ID != models.AppSettingsSingletonID || body.DailyStepGoal == nil || *body.DailyStepGoal != 10000 {
		t.Errorf("created settings = %+v, want goal 10000", body)
	}
	createdUpdatedAt := body.UpdatedAt

	// Replay and stale writes are no-ops; the goal must be positive.
	client.TravelTo(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	replay := client.WithToken(token).PutJSON(path, map[string]any{
		"id":                models.AppSettingsSingletonID,
		"daily_step_goal":   10000,
		"client_updated_at": "2026-12-09T09:30:00Z",
	})
	replay.AssertOK()
	if got := replay.JSON[appSettingsBody]().UpdatedAt; got != createdUpdatedAt {
		t.Errorf("updated_at after replay = %q, want unchanged %q", got, createdUpdatedAt)
	}

	bad := client.WithToken(token).PutJSON(path, map[string]any{
		"id":                models.AppSettingsSingletonID,
		"daily_step_goal":   0,
		"client_updated_at": "2026-12-09T13:00:00Z",
	})
	bad.AssertBadRequest()

	// Clearing the goal with null is a valid newer write.
	cleared := client.WithToken(token).PutJSON(path, map[string]any{
		"id":                models.AppSettingsSingletonID,
		"daily_step_goal":   nil,
		"client_updated_at": "2026-12-09T13:00:00Z",
	})
	cleared.AssertOK()
	if cleared.JSON[appSettingsBody]().DailyStepGoal != nil {
		t.Errorf("daily_step_goal after clear = %v, want null", cleared.JSON[appSettingsBody]().DailyStepGoal)
	}

	// The summary reads the same (now cleared) goal.
	summary := client.WithToken(token).GetJSON("/api/steps/summary").AssertOK().JSON[stepSummaryBody]()
	if summary.Goal != nil {
		t.Errorf("summary goal = %v, want null after clear", *summary.Goal)
	}
}

// TestMCPTrainingSummaryStepContext proves steps reach
// get_training_summary as context (#80) and never alter the
// ATL/CTL/TSB load values (#62): the same seeded lifts report
// byte-identical load before and after buckets + goal land.
func TestMCPTrainingSummaryStepContextDoesNotAlterLoad(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()

	duration := int64(3600)
	rpe := 8.0
	seedLift := func(dayOffset int) {
		scheduled := date.Of(mcpReadDay(dayOffset))
		row := models.Workout{
			ID:              uuid.New(),
			Discipline:      models.DisciplineLift,
			Title:           "Load lift",
			ScheduledDate:   &scheduled,
			Status:          models.WorkoutStatusCompleted,
			DurationSec:     &duration,
			RPE:             &rpe,
			ClientUpdatedAt: mcpReadDay(0).Add(12 * time.Hour),
		}
		if err := model.Create(seedCtx, &row); err != nil {
			t.Fatalf("seed lift at T%+d: %v", dayOffset, err)
		}
	}
	seedLift(-9)
	seedLift(-1)

	type summaryOut struct {
		ATL        float64 `json:"atl"`
		CTL        float64 `json:"ctl"`
		TSB        float64 `json:"tsb"`
		DailySteps []struct {
			Date      string   `json:"date"`
			Steps     int64    `json:"steps"`
			DistanceM *float64 `json:"distance_m"`
		} `json:"daily_steps"`
		TotalSteps        int64    `json:"total_steps"`
		AverageDailySteps *float64 `json:"average_daily_steps"`
		DailyStepGoal     *int64   `json:"daily_step_goal"`
	}

	call := func() summaryOut {
		result := callMCPTool(t, ctx, session, "get_training_summary", map[string]any{"days": 7})
		if result.IsError {
			t.Fatalf("get_training_summary returned a tool error: %s", mcpToolErrorText(t, result))
		}

		return decodeMCPResult[summaryOut](t, result)
	}

	before := call()
	if len(before.DailySteps) != 0 || before.TotalSteps != 0 ||
		before.AverageDailySteps != nil || before.DailyStepGoal != nil {
		t.Errorf("steps context before seeding = %+v, want empty/null", before)
	}

	// Seed two recorded days inside the window plus the goal.
	seedBucket := func(dayOffset int, hour, total int64, distance *float64) {
		row := models.StepBucket{
			ID:              uuid.New(),
			Date:            date.Of(mcpReadDay(dayOffset)),
			Hour:            hour,
			Steps:           total,
			DistanceM:       distance,
			ClientUpdatedAt: mcpReadDay(0).Add(12 * time.Hour),
		}
		if err := model.Create(seedCtx, &row); err != nil {
			t.Fatalf("seed bucket at T%+d hour %d: %v", dayOffset, hour, err)
		}
	}
	d := 800.0
	seedBucket(-1, 7, 3000, &d)
	seedBucket(-1, 18, 1000, nil)
	seedBucket(0, 9, 2000, nil)

	goal := int64(8000)
	settings := models.AppSettings{
		ID:              uuid.MustParse(models.AppSettingsSingletonID),
		DailyStepGoal:   &goal,
		ClientUpdatedAt: mcpReadDay(0).Add(12 * time.Hour),
	}
	if err := model.Create(seedCtx, &settings); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	_ = baseURL
	_ = token

	after := call()

	if after.ATL != before.ATL || after.CTL != before.CTL || after.TSB != before.TSB {
		t.Errorf("load changed when steps landed: before ATL=%v CTL=%v TSB=%v, after ATL=%v CTL=%v TSB=%v",
			before.ATL, before.CTL, before.TSB, after.ATL, after.CTL, after.TSB)
	}
	if after.TotalSteps != 6000 {
		t.Errorf("total_steps = %d, want 6000", after.TotalSteps)
	}
	if after.AverageDailySteps == nil || *after.AverageDailySteps != 3000 {
		t.Errorf("average_daily_steps = %v, want 3000 over the two recorded days", after.AverageDailySteps)
	}
	if after.DailyStepGoal == nil || *after.DailyStepGoal != 8000 {
		t.Errorf("daily_step_goal = %v, want 8000", after.DailyStepGoal)
	}
	if len(after.DailySteps) != 2 ||
		after.DailySteps[0].Date != mcpReadDayStr(-1) || after.DailySteps[0].Steps != 4000 ||
		after.DailySteps[0].DistanceM == nil || *after.DailySteps[0].DistanceM != 800 ||
		after.DailySteps[1].Date != mcpReadDayStr(0) || after.DailySteps[1].Steps != 2000 ||
		after.DailySteps[1].DistanceM != nil {
		t.Errorf("daily_steps = %+v, want [T-1: 4000 steps/800m, T: 2000 steps/null]", after.DailySteps)
	}
}

// TestDashboardShowsStepsAndGoal covers the web dashboard (#80):
// the page renders today's steps, the hourly view, the week,
// and the goal, and the goal form persists through the service.
func TestDashboardShowsStepsAndGoal(t *testing.T) {
	client := tests.New(t)
	user := createUser(t, client)

	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")

	client.TravelTo(time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC))
	ctx := client.Context()
	d := 250.0
	bucket := models.StepBucket{
		ID:              uuid.MustParse(stepBucketID1),
		Date:            date.Date{Year: 2026, Month: 12, Day: 9},
		Hour:            8,
		Steps:           320,
		DistanceM:       &d,
		ClientUpdatedAt: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
	}
	if err := model.Create(ctx, &bucket); err != nil {
		t.Fatalf("seed bucket: %v", err)
	}
	_ = user

	res := client.Get("/dashboard")
	res.AssertOK().AssertInertia("Dashboard")
	res.AssertProp("steps.today_steps", 320)
	res.AssertProp("steps.today_date", "2026-12-09")
	res.AssertProp("steps.goal", nil)

	// Saving the goal through the dashboard form updates the read.
	client.Post("/dashboard/step-goal", url.Values{
		"daily_step_goal": {"8000"},
	}).AssertRedirect("/dashboard")

	client.Get("/dashboard").
		AssertOK().
		AssertProp("steps.goal", 8000).
		AssertProp("steps.today_steps", 320)
}
