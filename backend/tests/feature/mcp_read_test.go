package feature_test

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
)

// Integration tests for the #48 MCP read tools. Each test boots
// the real HTTP server (newMCPTestServerCtx), seeds through
// REST or direct model writes (telemetry has no REST write
// surface), then calls the tool over the MCP client. Dates are
// relative to today so the trailing-window tools are exercised
// against rows the window actually contains on any run date.

func mcpReadDay(offset int) time.Time {
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	return today.AddDate(0, 0, offset)
}

func mcpReadDayStr(offset int) string {
	return mcpReadDay(offset).Format("2006-01-02")
}

func mcpReadMonday(offset int) string {
	day := mcpReadDay(offset)
	shift := (int(day.Weekday()) + 6) % 7

	return day.AddDate(0, 0, -shift).Format("2006-01-02")
}

func mcpReadClose(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

func mcpReadREST(t *testing.T, baseURL, token, method, path string, body map[string]any, wantStatus int) {
	t.Helper()

	req, err := http.NewRequest(method, baseURL+path, strings.NewReader(string(mustJSON(t, body))))
	if err != nil {
		t.Fatalf("new %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d, want %d", method, path, resp.StatusCode, wantStatus)
	}
}

func mcpReadSession(t *testing.T) (context.Context, context.CancelFunc, string, string, context.Context, *mcp.ClientSession) {
	t.Helper()

	baseURL, token, seedCtx := newMCPTestServerCtx(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	session := mcpFeedbackSession(t, ctx, baseURL, token)

	return ctx, cancel, baseURL, token, seedCtx, session
}

type mcpReadScenario struct {
	BenchID       uuid.UUID
	LiftOldID     uuid.UUID
	LiftRecentID  uuid.UUID
	RunOldID      uuid.UUID
	RunRecentID   uuid.UUID
	PlannedID     uuid.UUID
	BlockID       uuid.UUID
	ReadinessDays []int
}

type mcpReadSet struct {
	weight    float64
	reps      int64
	completed bool
	setType   string // empty means working
}

func seedMCPReadExercise(t *testing.T, ctx context.Context, id uuid.UUID, name, primary string, secondaries []string) {
	t.Helper()

	row := models.Exercise{
		ID:               id,
		Name:             name,
		PrimaryMuscle:    primary,
		SecondaryMuscles: &db.JSON[[]string]{V: secondaries},
		ClientUpdatedAt:  time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC),
	}
	if err := model.Create(ctx, &row); err != nil {
		t.Fatalf("seed exercise %s: %v", id, err)
	}
}

func seedMCPReadLift(t *testing.T, baseURL, token string, workoutID uuid.UUID, dayOffset int, title, status string, exerciseID uuid.UUID, sets []mcpReadSet) {
	t.Helper()

	dateStr := mcpReadDayStr(dayOffset)
	slotID := uuid.New()
	setRows := []map[string]any{}
	for i, set := range sets {
		var completedAt any
		if set.completed {
			completedAt = dateStr + "T08:15:00Z"
		}
		setType := set.setType
		if setType == "" {
			setType = "working"
		}
		setRows = append(setRows, map[string]any{
			"id":                  uuid.New().String(),
			"workout_exercise_id": slotID.String(),
			"set_index":           i,
			"set_type":            setType,
			"weight_kg":           set.weight,
			"reps":                set.reps,
			"rir":                 2.0,
			"completed_at":        completedAt,
			"client_updated_at":   mcpReadDayStr(0) + "T12:00:00Z",
		})
	}
	var startedAt, endedAt any
	if status == "completed" {
		startedAt = dateStr + "T08:00:00Z"
		endedAt = dateStr + "T09:00:00Z"
	}
	body := map[string]any{
		"id":              workoutID.String(),
		"block_id":        nil,
		"discipline":      "lift",
		"title":           title,
		"scheduled_date":  dateStr,
		"status":          status,
		"started_at":      startedAt,
		"ended_at":        endedAt,
		"duration_sec":    3600,
		"rpe":             nil,
		"notes":           nil,
		"external_source": nil,
		"external_id":     nil,
		"shoe_id":         nil,
		"workout_exercises": []map[string]any{{
			"id":                slotID.String(),
			"workout_id":        workoutID.String(),
			"exercise_id":       exerciseID.String(),
			"order_index":       0,
			"superset_group":    nil,
			"target_sets":       nil,
			"target_rep_min":    nil,
			"target_rep_max":    nil,
			"target_rir":        nil,
			"rest_sec":          nil,
			"workout_sets":      setRows,
			"client_updated_at": mcpReadDayStr(0) + "T12:00:00Z",
		}},
		"endurance_steps":   []map[string]any{},
		"client_updated_at": mcpReadDayStr(0) + "T12:00:00Z",
	}
	mcpReadREST(t, baseURL, token, http.MethodPut, "/api/workouts/"+workoutID.String(), body, http.StatusCreated)
}

func seedMCPReadRun(t *testing.T, baseURL, token string, workoutID uuid.UUID, dayOffset int, title string) {
	t.Helper()

	dateStr := mcpReadDayStr(dayOffset)
	body := map[string]any{
		"id":                workoutID.String(),
		"block_id":          nil,
		"discipline":        "run",
		"title":             title,
		"scheduled_date":    dateStr,
		"status":            "completed",
		"started_at":        dateStr + "T08:00:00Z",
		"ended_at":          dateStr + "T09:00:00Z",
		"duration_sec":      3600,
		"rpe":               nil,
		"notes":             nil,
		"external_source":   nil,
		"external_id":       nil,
		"shoe_id":           nil,
		"workout_exercises": []map[string]any{},
		"endurance_steps": []map[string]any{{
			"id":                uuid.New().String(),
			"workout_id":        workoutID.String(),
			"step_index":        0,
			"step_type":         "interval",
			"target_type":       "distance",
			"target_value":      1000.0,
			"pace_min_sec_km":   330,
			"pace_max_sec_km":   360,
			"hr_zone":           "Z4",
			"client_updated_at": mcpReadDayStr(0) + "T12:00:00Z",
		}},
		"client_updated_at": mcpReadDayStr(0) + "T12:00:00Z",
	}
	mcpReadREST(t, baseURL, token, http.MethodPut, "/api/workouts/"+workoutID.String(), body, http.StatusCreated)
}

func seedMCPReadTelemetry(t *testing.T, ctx context.Context, workoutID uuid.UUID, distanceM, paceSecKm float64) {
	t.Helper()

	elevation := 120.0
	avgHR := 152.0
	splits := models.RawJSON(`[{"index":0,"distance_m":1000,"duration_sec":300,"avg_pace_sec_km":300}]`)
	row := models.EnduranceTelemetry{
		ID:              uuid.New(),
		WorkoutID:       workoutID,
		DistanceM:       &distanceM,
		AvgPaceSecKm:    &paceSecKm,
		ElevationGainM:  &elevation,
		AvgHR:           &avgHR,
		Splits:          &splits,
		ClientUpdatedAt: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC),
	}
	if err := model.Create(ctx, &row); err != nil {
		t.Fatalf("seed telemetry for %s: %v", workoutID, err)
	}
}

func seedMCPReadiness(t *testing.T, baseURL, token string, dayOffset int, energy, soreness int64, sleep, bodyweight float64) {
	t.Helper()

	id := uuid.New()
	body := map[string]any{
		"id":                id.String(),
		"date":              mcpReadDayStr(dayOffset),
		"bodyweight_kg":     bodyweight,
		"sleep_hours":       sleep,
		"soreness_1_5":      soreness,
		"energy_1_5":        energy,
		"notes":             "seeded readiness",
		"client_updated_at": mcpReadDayStr(0) + "T12:00:00Z",
	}
	mcpReadREST(t, baseURL, token, http.MethodPut, "/api/readiness-checkins/"+id.String(), body, http.StatusCreated)
}

// seedMCPReadScenario writes one shared world: two completed
// bench lifts (T-8, T-1), two completed runs with telemetry
// (T-7 10 km, T-1 5 km), one planned lift (T+2), an active
// block (T-7..T+7), and readiness on T, T-1, T-8, T-20.
func seedMCPReadScenario(t *testing.T, ctx context.Context, baseURL, token string) mcpReadScenario {
	t.Helper()

	scenario := mcpReadScenario{
		BenchID:       uuid.New(),
		LiftOldID:     uuid.New(),
		LiftRecentID:  uuid.New(),
		RunOldID:      uuid.New(),
		RunRecentID:   uuid.New(),
		PlannedID:     uuid.New(),
		BlockID:       uuid.New(),
		ReadinessDays: []int{0, -1, -8},
	}
	seedMCPReadExercise(t, ctx, scenario.BenchID, "Bench Press", "Chest", []string{"Triceps"})

	seedMCPReadLift(t, baseURL, token, scenario.LiftOldID, -8, "Read Lift Old", "completed", scenario.BenchID, []mcpReadSet{
		{weight: 60, reps: 8, completed: true},
		{weight: 60, reps: 8, completed: true},
	})
	seedMCPReadLift(t, baseURL, token, scenario.LiftRecentID, -1, "Read Lift Recent", "completed", scenario.BenchID, []mcpReadSet{
		{weight: 60, reps: 9, completed: true},
		{weight: 62.5, reps: 6, completed: true},
	})
	seedMCPReadLift(t, baseURL, token, scenario.PlannedID, 2, "Read Lift Planned", "planned", scenario.BenchID, []mcpReadSet{
		{weight: 60, reps: 8, completed: false},
	})

	seedMCPReadRun(t, baseURL, token, scenario.RunOldID, -7, "Read Run Old")
	seedMCPReadTelemetry(t, ctx, scenario.RunOldID, 10000, 300)
	seedMCPReadRun(t, baseURL, token, scenario.RunRecentID, -1, "Read Run Recent")
	seedMCPReadTelemetry(t, ctx, scenario.RunRecentID, 5000, 320)

	block := map[string]any{
		"id":                scenario.BlockID.String(),
		"name":              "Read Block",
		"goal":              "Base building",
		"discipline_focus":  "lift",
		"start_date":        mcpReadDayStr(-7),
		"end_date":          mcpReadDayStr(7),
		"status":            "active",
		"client_updated_at": mcpReadDayStr(0) + "T12:00:00Z",
	}
	mcpReadREST(t, baseURL, token, http.MethodPut, "/api/training-blocks/"+scenario.BlockID.String(), block, http.StatusCreated)

	seedMCPReadiness(t, baseURL, token, 0, 4, 2, 7.5, 80)
	seedMCPReadiness(t, baseURL, token, -1, 2, 4, 6, 80.5)
	seedMCPReadiness(t, baseURL, token, -8, 3, 3, 8, 81)
	seedMCPReadiness(t, baseURL, token, -20, 5, 1, 9, 79)

	return scenario
}

type mcpTrainingSummaryOut struct {
	Days          int64              `json:"days"`
	FromDate      string             `json:"from_date"`
	ToDate        string             `json:"to_date"`
	LiftSessions  int64              `json:"lift_sessions"`
	SetsPerMuscle map[string]float64 `json:"sets_per_muscle"`
	RunCount      int64              `json:"run_count"`
	RunKm         float64            `json:"run_km"`
	WeeklyKmTrend []struct {
		WeekStart string  `json:"week_start"`
		Km        float64 `json:"km"`
	} `json:"weekly_km_trend"`
	AverageReadiness  *float64 `json:"average_readiness"`
	AverageEnergy15   *float64 `json:"average_energy_1_5"`
	AverageSoreness15 *float64 `json:"average_soreness_1_5"`
	AverageSleepHours *float64 `json:"average_sleep_hours"`
	ReadinessCheckins int64    `json:"readiness_checkins"`
	ATL               float64  `json:"atl"`
	CTL               float64  `json:"ctl"`
	TSB               float64  `json:"tsb"`
	DailyTrainingLoad []struct {
		Date   string  `json:"date"`
		Stress float64 `json:"stress"`
		ATL    float64 `json:"atl"`
		CTL    float64 `json:"ctl"`
		TSB    float64 `json:"tsb"`
	} `json:"daily_training_load"`
}

func TestMCPGetTrainingSummaryAgainstSeededData(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()
	seedMCPReadScenario(t, seedCtx, baseURL, token)

	result := callMCPTool(t, ctx, session, "get_training_summary", map[string]any{"days": 14})
	if result.IsError {
		t.Fatalf("get_training_summary returned a tool error: %s", mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpTrainingSummaryOut](t, result)
	if out.Days != 14 {
		t.Errorf("days = %d, want 14", out.Days)
	}
	if out.FromDate != mcpReadDayStr(-13) || out.ToDate != mcpReadDayStr(0) {
		t.Errorf("window = %s..%s, want %s..%s", out.FromDate, out.ToDate, mcpReadDayStr(-13), mcpReadDayStr(0))
	}
	if out.LiftSessions != 2 {
		t.Errorf("lift_sessions = %d, want 2 (planned lift excluded)", out.LiftSessions)
	}
	mcpReadClose(t, "sets_per_muscle[Chest]", out.SetsPerMuscle["Chest"], 4)
	mcpReadClose(t, "sets_per_muscle[Triceps]", out.SetsPerMuscle["Triceps"], 2)
	if out.RunCount != 2 {
		t.Errorf("run_count = %d, want 2", out.RunCount)
	}
	mcpReadClose(t, "run_km", out.RunKm, 15)

	wantByWeek := map[string]float64{
		mcpReadMonday(-7): 10,
		mcpReadMonday(-1): 5,
	}
	// Same ISO week merges both runs into one bucket.
	if mcpReadMonday(-7) == mcpReadMonday(-1) {
		wantByWeek[mcpReadMonday(-7)] = 15
	}
	trendByWeek := map[string]float64{}
	trendTotal := 0.0
	for _, week := range out.WeeklyKmTrend {
		trendByWeek[week.WeekStart] = week.Km
		trendTotal += week.Km
	}
	mcpReadClose(t, "weekly_km_trend total", trendTotal, 15)
	for week, km := range wantByWeek {
		mcpReadClose(t, "weekly_km_trend["+week+"]", trendByWeek[week], km)
	}
	if len(out.WeeklyKmTrend) == 0 {
		t.Error("weekly_km_trend is empty, want one entry per ISO week in the window")
	}
	for i := 1; i < len(out.WeeklyKmTrend); i++ {
		if out.WeeklyKmTrend[i-1].WeekStart >= out.WeeklyKmTrend[i].WeekStart {
			t.Errorf("weekly_km_trend not ascending: %v", out.WeeklyKmTrend)
			break
		}
	}

	if out.ReadinessCheckins != 3 {
		t.Errorf("readiness_checkins = %d, want 3 (T-20 outside the 14-day window)", out.ReadinessCheckins)
	}
	if out.AverageEnergy15 == nil {
		t.Fatal("average_energy_1_5 = nil, want 3")
	}
	mcpReadClose(t, "average_energy_1_5", *out.AverageEnergy15, 3)
	if out.AverageReadiness == nil {
		t.Fatal("average_readiness = nil, want the mean energy 3")
	}
	mcpReadClose(t, "average_readiness", *out.AverageReadiness, 3)
	if out.AverageSoreness15 == nil {
		t.Fatal("average_soreness_1_5 = nil, want 3")
	}
	mcpReadClose(t, "average_soreness_1_5", *out.AverageSoreness15, 3)
	if out.AverageSleepHours == nil {
		t.Fatal("average_sleep_hours = nil, want 7.1666")
	}
	mcpReadClose(t, "average_sleep_hours", *out.AverageSleepHours, (7.5+6+8)/3)

	// Omitted days defaults to the last 7 days: only the recent
	// lift and run fall inside.
	defResult := callMCPTool(t, ctx, session, "get_training_summary", map[string]any{})
	if defResult.IsError {
		t.Fatalf("get_training_summary default returned a tool error: %s", mcpToolErrorText(t, defResult))
	}
	def := decodeMCPResult[mcpTrainingSummaryOut](t, defResult)
	if def.Days != 7 || def.LiftSessions != 1 || def.RunCount != 1 {
		t.Errorf("default window = days %d, lifts %d, runs %d, want 7/1/1", def.Days, def.LiftSessions, def.RunCount)
	}
	mcpReadClose(t, "default run_km", def.RunKm, 5)

	for _, days := range []any{0, -3, 366} {
		bad := callMCPTool(t, ctx, session, "get_training_summary", map[string]any{"days": days})
		if text := mcpToolErrorText(t, bad); !strings.Contains(text, "invalid days") {
			t.Errorf("get_training_summary days=%v error = %q, want an invalid-days tool error", days, text)
		}
	}
}

// TestMCPGetTrainingSummaryTrainingLoad proves the #62 load
// exposure over a lift-only history. Two completed lifts score
// 60 x RPE 8 / 6 = 80 stress each, at T-9 (before the 7-day
// window) and T-1; a planned lift at T-1 never counts. Folding
// ATL += (stress-ATL)/7 and CTL += (stress-CTL)/42 from zero at
// T-9 through rest days gives at T-1 ATL 14.758367449036216 and
// CTL 3.4755486473228894, and at today (T) after one rest day
// ATL 12.650029242031042, CTL 3.392797489053297, TSB
// -9.257231752977745. The pre-window lift warming the scalars up
// is what these literals prove.
func TestMCPGetTrainingSummaryTrainingLoad(t *testing.T) {
	ctx, cancel, _, _, seedCtx, session := mcpReadSession(t)
	defer cancel()

	duration := int64(3600)
	rpe := 8.0
	seedLift := func(dayOffset int, status string) {
		scheduled := date.Of(mcpReadDay(dayOffset))
		row := models.Workout{
			ID:              uuid.New(),
			Discipline:      models.DisciplineLift,
			Title:           "Load lift",
			ScheduledDate:   &scheduled,
			Status:          status,
			DurationSec:     &duration,
			RPE:             &rpe,
			ClientUpdatedAt: mcpReadDay(0).Add(12 * time.Hour),
		}
		if err := model.Create(seedCtx, &row); err != nil {
			t.Fatalf("seed lift at T%+d: %v", dayOffset, err)
		}
	}
	seedLift(-9, models.WorkoutStatusCompleted)
	seedLift(-1, models.WorkoutStatusCompleted)
	seedLift(-1, models.WorkoutStatusPlanned)

	result := callMCPTool(t, ctx, session, "get_training_summary", map[string]any{"days": 7})
	if result.IsError {
		t.Fatalf("get_training_summary returned a tool error: %s", mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpTrainingSummaryOut](t, result)

	mcpReadClose(t, "atl at today", out.ATL, 12.650029242031042)
	mcpReadClose(t, "ctl at today", out.CTL, 3.392797489053297)
	mcpReadClose(t, "tsb at today", out.TSB, -9.257231752977745)

	if len(out.DailyTrainingLoad) != 7 {
		t.Fatalf("daily_training_load = %d days, want 7", len(out.DailyTrainingLoad))
	}
	for i, day := range out.DailyTrainingLoad {
		wantDate := mcpReadDayStr(-6 + i)
		if day.Date != wantDate {
			t.Errorf("daily_training_load[%d].date = %s, want %s", i, day.Date, wantDate)
		}
		wantStress := 0.0
		if i == 5 {
			wantStress = 80
		}
		mcpReadClose(t, "stress "+wantDate, day.Stress, wantStress)
	}
	yesterday := out.DailyTrainingLoad[5]
	mcpReadClose(t, "atl at T-1", yesterday.ATL, 14.758367449036216)
	mcpReadClose(t, "ctl at T-1", yesterday.CTL, 3.4755486473228894)
	mcpReadClose(t, "tsb at T-1", yesterday.TSB, -11.282818801713328)
	last := out.DailyTrainingLoad[6]
	mcpReadClose(t, "daily atl at today", last.ATL, out.ATL)
	mcpReadClose(t, "daily ctl at today", last.CTL, out.CTL)
	mcpReadClose(t, "daily tsb at today", last.TSB, out.TSB)
}

type mcpPlanOut struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Workouts  []struct {
		ID            string  `json:"id"`
		Discipline    string  `json:"discipline"`
		Title         string  `json:"title"`
		ScheduledDate *string `json:"scheduled_date"`
		Status        string  `json:"status"`
	} `json:"workouts"`
	ActiveTrainingBlock *struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"active_training_block"`
}

func TestMCPGetPlanAgainstSeededData(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()
	scenario := seedMCPReadScenario(t, seedCtx, baseURL, token)

	result := callMCPTool(t, ctx, session, "get_plan", map[string]any{
		"start_date": mcpReadDayStr(-1),
		"end_date":   mcpReadDayStr(2),
	})
	if result.IsError {
		t.Fatalf("get_plan returned a tool error: %s", mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpPlanOut](t, result)
	if len(out.Workouts) != 3 {
		t.Fatalf("get_plan workouts = %d (%+v), want 3 (recent lift, recent run, planned lift)", len(out.Workouts), out.Workouts)
	}
	gotIDs := []string{out.Workouts[0].ID, out.Workouts[1].ID, out.Workouts[2].ID}
	wantIDs := []string{scenario.LiftRecentID.String(), scenario.RunRecentID.String(), scenario.PlannedID.String()}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Errorf("workouts[%d] = %s, want %s (ordered by scheduled_date then title)", i, gotIDs[i], wantIDs[i])
		}
	}
	if out.Workouts[2].Status != "planned" {
		t.Errorf("planned workout status = %q, want planned", out.Workouts[2].Status)
	}
	if out.ActiveTrainingBlock == nil {
		t.Fatal("active_training_block = nil, want the seeded active block")
	}
	if out.ActiveTrainingBlock.ID != scenario.BlockID.String() || out.ActiveTrainingBlock.Name != "Read Block" {
		t.Errorf("active_training_block = %+v, want the seeded Read Block %s", out.ActiveTrainingBlock, scenario.BlockID)
	}

	reversed := callMCPTool(t, ctx, session, "get_plan", map[string]any{
		"start_date": mcpReadDayStr(2),
		"end_date":   mcpReadDayStr(-1),
	})
	if text := mcpToolErrorText(t, reversed); !strings.Contains(text, "end_date is before start_date") {
		t.Errorf("get_plan reversed range error = %q, want an end-before-start tool error", text)
	}

	badStart := callMCPTool(t, ctx, session, "get_plan", map[string]any{
		"start_date": "banana",
		"end_date":   mcpReadDayStr(0),
	})
	if text := mcpToolErrorText(t, badStart); !strings.Contains(text, "invalid start_date") {
		t.Errorf("get_plan start_date=banana error = %q, want an invalid-start_date tool error", text)
	}

	badEnd := callMCPTool(t, ctx, session, "get_plan", map[string]any{
		"start_date": mcpReadDayStr(0),
		"end_date":   "2026-13-40",
	})
	if text := mcpToolErrorText(t, badEnd); !strings.Contains(text, "invalid end_date") {
		t.Errorf("get_plan end_date malformed error = %q, want an invalid-end_date tool error", text)
	}

	wide := callMCPTool(t, ctx, session, "get_plan", map[string]any{
		"start_date": mcpReadDayStr(0),
		"end_date":   mcpReadDayStr(400),
	})
	if text := mcpToolErrorText(t, wide); !strings.Contains(text, "too wide") {
		t.Errorf("get_plan wide range error = %q, want a too-wide tool error", text)
	}
}

type mcpWorkoutDetailOut struct {
	ID               string `json:"id"`
	Discipline       string `json:"discipline"`
	Title            string `json:"title"`
	Status           string `json:"status"`
	WorkoutExercises []struct {
		ExerciseName *string `json:"exercise_name"`
		WorkoutSets  []struct {
			WeightKg *float64 `json:"weight_kg"`
			Reps     *int64   `json:"reps"`
		} `json:"workout_sets"`
	} `json:"workout_exercises"`
	EnduranceSteps []struct {
		StepType     string `json:"step_type"`
		PaceMinSecKm *int64 `json:"pace_min_sec_km"`
	} `json:"endurance_steps"`
	Telemetry *struct {
		DistanceM    *float64 `json:"distance_m"`
		AvgPaceSecKm *float64 `json:"avg_pace_sec_km"`
		Splits       any      `json:"splits"`
	} `json:"telemetry"`
	Summary struct {
		TotalVolumeKg  *float64           `json:"total_volume_kg"`
		MuscleSets     map[string]float64 `json:"muscle_sets"`
		TotalDistanceM *float64           `json:"total_distance_m"`
		AvgPaceSecKm   *float64           `json:"avg_pace_sec_km"`
	} `json:"summary"`
}

func TestMCPGetWorkoutDetailAgainstSeededData(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()
	scenario := seedMCPReadScenario(t, seedCtx, baseURL, token)

	lift := callMCPTool(t, ctx, session, "get_workout_detail", map[string]any{"workout_id": scenario.LiftRecentID.String()})
	if lift.IsError {
		t.Fatalf("get_workout_detail lift returned a tool error: %s", mcpToolErrorText(t, lift))
	}
	liftOut := decodeMCPResult[mcpWorkoutDetailOut](t, lift)
	if liftOut.Discipline != "lift" || len(liftOut.WorkoutExercises) != 1 {
		t.Fatalf("lift detail = %+v, want one lift slot", liftOut)
	}
	slot := liftOut.WorkoutExercises[0]
	if slot.ExerciseName == nil || *slot.ExerciseName != "Bench Press" {
		t.Errorf("exercise_name = %v, want Bench Press", slot.ExerciseName)
	}
	if len(slot.WorkoutSets) != 2 {
		t.Fatalf("lift sets = %d, want 2", len(slot.WorkoutSets))
	}
	if slot.WorkoutSets[0].WeightKg == nil || *slot.WorkoutSets[0].WeightKg != 60 || slot.WorkoutSets[1].WeightKg == nil || *slot.WorkoutSets[1].WeightKg != 62.5 {
		t.Errorf("lift set weights = %v/%v, want 60/62.5 kg", slot.WorkoutSets[0].WeightKg, slot.WorkoutSets[1].WeightKg)
	}
	if liftOut.Summary.TotalVolumeKg == nil {
		t.Fatal("lift summary total_volume_kg = nil, want 915")
	}
	mcpReadClose(t, "lift summary total_volume_kg", *liftOut.Summary.TotalVolumeKg, 915)
	mcpReadClose(t, "lift summary muscle_sets[Chest]", liftOut.Summary.MuscleSets["Chest"], 2)
	mcpReadClose(t, "lift summary muscle_sets[Triceps]", liftOut.Summary.MuscleSets["Triceps"], 1)

	run := callMCPTool(t, ctx, session, "get_workout_detail", map[string]any{"workout_id": scenario.RunRecentID.String()})
	if run.IsError {
		t.Fatalf("get_workout_detail run returned a tool error: %s", mcpToolErrorText(t, run))
	}
	runOut := decodeMCPResult[mcpWorkoutDetailOut](t, run)
	if len(runOut.EnduranceSteps) != 1 {
		t.Fatalf("run steps = %d, want 1", len(runOut.EnduranceSteps))
	}
	if runOut.Telemetry == nil || runOut.Telemetry.DistanceM == nil {
		t.Fatal("run telemetry missing, want distance_m 5000")
	}
	mcpReadClose(t, "run telemetry distance_m", *runOut.Telemetry.DistanceM, 5000)
	if runOut.Telemetry.AvgPaceSecKm == nil {
		t.Fatal("run telemetry avg_pace_sec_km = nil, want 320")
	}
	mcpReadClose(t, "run telemetry avg_pace_sec_km", *runOut.Telemetry.AvgPaceSecKm, 320)
	if splits, ok := runOut.Telemetry.Splits.([]any); !ok || len(splits) != 1 {
		t.Errorf("run telemetry splits = %+v, want one recorded split", runOut.Telemetry.Splits)
	}
	if runOut.Summary.TotalDistanceM == nil || runOut.Summary.AvgPaceSecKm == nil {
		t.Fatal("run summary distance/pace = nil, want telemetry values")
	}
	mcpReadClose(t, "run summary total_distance_m", *runOut.Summary.TotalDistanceM, 5000)

	malformed := callMCPTool(t, ctx, session, "get_workout_detail", map[string]any{"workout_id": "not-a-uuid"})
	if text := mcpToolErrorText(t, malformed); !strings.Contains(text, "invalid workout_id") {
		t.Errorf("get_workout_detail malformed id error = %q, want an invalid-workout_id tool error", text)
	}

	unknown := callMCPTool(t, ctx, session, "get_workout_detail", map[string]any{"workout_id": uuid.New().String()})
	if text := mcpToolErrorText(t, unknown); !strings.Contains(text, "get_workout_detail") {
		t.Errorf("get_workout_detail unknown id error = %q, want a get_workout_detail tool error", text)
	}
}

type mcpExerciseHistoryOut struct {
	Exercise struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"exercise"`
	Sessions []struct {
		WorkoutID    string   `json:"workout_id"`
		VolumeKg     float64  `json:"volume_kg"`
		BestWeightKg *float64 `json:"best_weight_kg"`
		Sets         []struct {
			WeightKg *float64 `json:"weight_kg"`
			Reps     *int64   `json:"reps"`
		} `json:"sets"`
	} `json:"sessions"`
	PersonalRecords []struct {
		Metric   string   `json:"metric"`
		Value    float64  `json:"value"`
		WeightKg *float64 `json:"weight_kg"`
	} `json:"personal_records"`
	Estimated1RMTrend []struct {
		WorkoutID      string  `json:"workout_id"`
		Estimated1RMKg float64 `json:"estimated_1rm_kg"`
	} `json:"estimated_1rm_trend"`
}

func TestMCPGetExerciseHistoryAgainstSeededData(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()
	scenario := seedMCPReadScenario(t, seedCtx, baseURL, token)

	result := callMCPTool(t, ctx, session, "get_exercise_history", map[string]any{"exercise_id": scenario.BenchID.String()})
	if result.IsError {
		t.Fatalf("get_exercise_history returned a tool error: %s", mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpExerciseHistoryOut](t, result)
	if out.Exercise.Name != "Bench Press" {
		t.Fatalf("exercise = %+v, want Bench Press", out.Exercise)
	}
	if len(out.Sessions) != 2 {
		t.Fatalf("sessions = %d (%+v), want 2 performed sessions (planned lift excluded)", len(out.Sessions), out.Sessions)
	}
	if out.Sessions[0].WorkoutID != scenario.LiftOldID.String() || out.Sessions[1].WorkoutID != scenario.LiftRecentID.String() {
		t.Errorf("session order = %s, %s, want oldest first %s, %s", out.Sessions[0].WorkoutID, out.Sessions[1].WorkoutID, scenario.LiftOldID, scenario.LiftRecentID)
	}
	mcpReadClose(t, "old session volume_kg", out.Sessions[0].VolumeKg, 960)
	mcpReadClose(t, "recent session volume_kg", out.Sessions[1].VolumeKg, 915)
	if out.Sessions[1].BestWeightKg == nil || *out.Sessions[1].BestWeightKg != 62.5 {
		t.Errorf("recent best_weight_kg = %v, want 62.5", out.Sessions[1].BestWeightKg)
	}

	prByMetric := map[string]float64{}
	for _, pr := range out.PersonalRecords {
		prByMetric[pr.Metric] = pr.Value
	}
	mcpReadClose(t, "PR max_weight_kg", prByMetric["max_weight_kg"], 62.5)
	mcpReadClose(t, "PR estimated_one_rm_kg", prByMetric["estimated_one_rm_kg"], 78)
	mcpReadClose(t, "PR total_volume_kg", prByMetric["total_volume_kg"], 960)
	// max_reps_at_weight is one record per weight: 9 reps at 60 kg
	// (recent session beats the old 8) and 6 reps at 62.5 kg.
	repsAt60, repsAt625 := 0.0, 0.0
	for _, pr := range out.PersonalRecords {
		if pr.Metric != "max_reps_at_weight" || pr.WeightKg == nil {
			continue
		}
		if *pr.WeightKg == 60 {
			repsAt60 = pr.Value
		}
		if *pr.WeightKg == 62.5 {
			repsAt625 = pr.Value
		}
	}
	mcpReadClose(t, "PR max_reps_at_weight at 60kg", repsAt60, 9)
	mcpReadClose(t, "PR max_reps_at_weight at 62.5kg", repsAt625, 6)

	if len(out.Estimated1RMTrend) != 2 {
		t.Fatalf("estimated_1rm_trend = %d points, want 2", len(out.Estimated1RMTrend))
	}
	mcpReadClose(t, "trend[0] estimated_1rm_kg", out.Estimated1RMTrend[0].Estimated1RMKg, 76)
	mcpReadClose(t, "trend[1] estimated_1rm_kg", out.Estimated1RMTrend[1].Estimated1RMKg, 78)

	malformed := callMCPTool(t, ctx, session, "get_exercise_history", map[string]any{"exercise_id": "nope"})
	if text := mcpToolErrorText(t, malformed); !strings.Contains(text, "invalid exercise_id") {
		t.Errorf("get_exercise_history malformed id error = %q, want an invalid-exercise_id tool error", text)
	}

	unknown := callMCPTool(t, ctx, session, "get_exercise_history", map[string]any{"exercise_id": uuid.New().String()})
	if text := mcpToolErrorText(t, unknown); !strings.Contains(text, "get_exercise_history") {
		t.Errorf("get_exercise_history unknown id error = %q, want a get_exercise_history tool error", text)
	}
}

// A session where only warm-up sets were performed still
// enters history (every logged set is listed), while volume,
// records, and trend keep counting non-warm-up sets only.
func TestMCPGetExerciseHistoryIncludesWarmupOnlySession(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()

	exerciseID := uuid.New()
	seedMCPReadExercise(t, seedCtx, exerciseID, "Bench Press", "Chest", []string{"Triceps"})
	warmupOnlyID := uuid.New()
	workingID := uuid.New()
	seedMCPReadLift(t, baseURL, token, warmupOnlyID, -5, "Warmup Only", "completed", exerciseID, []mcpReadSet{
		{weight: 40, reps: 8, completed: true, setType: "warmup"},
	})
	seedMCPReadLift(t, baseURL, token, workingID, -1, "Working Session", "completed", exerciseID, []mcpReadSet{
		{weight: 60, reps: 8, completed: true},
	})

	result := callMCPTool(t, ctx, session, "get_exercise_history", map[string]any{"exercise_id": exerciseID.String()})
	if result.IsError {
		t.Fatalf("get_exercise_history returned a tool error: %s", mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpExerciseHistoryOut](t, result)
	if len(out.Sessions) != 2 {
		t.Fatalf("sessions = %d (%+v), want the warm-up-only and working sessions", len(out.Sessions), out.Sessions)
	}
	if out.Sessions[0].WorkoutID != warmupOnlyID.String() {
		t.Fatalf("sessions[0] = %s, want the warm-up-only session %s first", out.Sessions[0].WorkoutID, warmupOnlyID)
	}
	if len(out.Sessions[0].Sets) != 1 {
		t.Errorf("warm-up session sets = %d, want its logged warm-up set listed", len(out.Sessions[0].Sets))
	}
	mcpReadClose(t, "warm-up session volume_kg", out.Sessions[0].VolumeKg, 0)
	if out.Sessions[0].BestWeightKg != nil {
		t.Errorf("warm-up session best_weight_kg = %v, want nil (warm-up never counts)", *out.Sessions[0].BestWeightKg)
	}
	if len(out.Estimated1RMTrend) != 1 || out.Estimated1RMTrend[0].WorkoutID != workingID.String() {
		t.Errorf("estimated_1rm_trend = %+v, want only the working session", out.Estimated1RMTrend)
	}
	for _, pr := range out.PersonalRecords {
		if pr.Metric == "max_weight_kg" && pr.Value == 40 {
			t.Errorf("personal_records = %+v, want no record from the warm-up set", out.PersonalRecords)
		}
	}
}

type mcpReadinessLogOut struct {
	Days     int64  `json:"days"`
	FromDate string `json:"from_date"`
	ToDate   string `json:"to_date"`
	Count    int64  `json:"count"`
	Checkins []struct {
		Date         string   `json:"date"`
		BodyweightKg *float64 `json:"bodyweight_kg"`
		SleepHours   *float64 `json:"sleep_hours"`
		Soreness15   *int64   `json:"soreness_1_5"`
		Energy15     *int64   `json:"energy_1_5"`
	} `json:"checkins"`
}

func TestMCPGetReadinessLogAgainstSeededData(t *testing.T) {
	ctx, cancel, baseURL, token, seedCtx, session := mcpReadSession(t)
	defer cancel()
	seedMCPReadScenario(t, seedCtx, baseURL, token)

	result := callMCPTool(t, ctx, session, "get_readiness_log", map[string]any{"days": 7})
	if result.IsError {
		t.Fatalf("get_readiness_log returned a tool error: %s", mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpReadinessLogOut](t, result)
	if out.Count != 2 || len(out.Checkins) != 2 {
		t.Fatalf("get_readiness_log 7d = count %d, %d entries, want 2 (T-1 and today)", out.Count, len(out.Checkins))
	}
	if out.Checkins[0].Date != mcpReadDayStr(-1) || out.Checkins[1].Date != mcpReadDayStr(0) {
		t.Errorf("checkin dates = %s, %s, want oldest first %s, %s", out.Checkins[0].Date, out.Checkins[1].Date, mcpReadDayStr(-1), mcpReadDayStr(0))
	}
	today := out.Checkins[1]
	if today.BodyweightKg == nil || *today.BodyweightKg != 80 {
		t.Errorf("today bodyweight_kg = %v, want 80", today.BodyweightKg)
	}
	if today.SleepHours == nil || *today.SleepHours != 7.5 {
		t.Errorf("today sleep_hours = %v, want 7.5", today.SleepHours)
	}
	if today.Energy15 == nil || *today.Energy15 != 4 || today.Soreness15 == nil || *today.Soreness15 != 2 {
		t.Errorf("today energy/soreness = %v/%v, want 4/2", today.Energy15, today.Soreness15)
	}

	bad := callMCPTool(t, ctx, session, "get_readiness_log", map[string]any{"days": 0})
	if text := mcpToolErrorText(t, bad); !strings.Contains(text, "invalid days") {
		t.Errorf("get_readiness_log days=0 error = %q, want an invalid-days tool error", text)
	}
}

func TestMCPReadToolDescriptionsStateUnits(t *testing.T) {
	ctx, cancel, _, _, _, session := mcpReadSession(t)
	defer cancel()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	byName := map[string]string{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool.Description
	}
	for _, name := range []string{"get_training_summary", "get_plan", "get_workout_detail", "get_exercise_history", "get_readiness_log"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("tools %v missing %q", byName, name)
		}
	}
	if !strings.Contains(byName["get_training_summary"], "km") {
		t.Errorf("get_training_summary description = %q, want it to state km", byName["get_training_summary"])
	}
	if !strings.Contains(byName["get_workout_detail"], "kg") || !strings.Contains(byName["get_workout_detail"], "sec/km") {
		t.Errorf("get_workout_detail description = %q, want kg and sec/km", byName["get_workout_detail"])
	}
	if !strings.Contains(byName["get_exercise_history"], "kg") {
		t.Errorf("get_exercise_history description = %q, want kg", byName["get_exercise_history"])
	}
	if !strings.Contains(byName["get_readiness_log"], "kg") {
		t.Errorf("get_readiness_log description = %q, want kg", byName["get_readiness_log"])
	}
	if !strings.Contains(byName["get_plan"], "YYYY-MM-DD") {
		t.Errorf("get_plan description = %q, want YYYY-MM-DD", byName["get_plan"])
	}
}
