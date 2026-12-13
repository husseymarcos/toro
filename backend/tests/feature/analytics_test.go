package feature_test

import (
	"testing"
	"time"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
)

type analyticsBody struct {
	From               string               `json:"from"`
	To                 string               `json:"to"`
	Weeks              []string             `json:"weeks"`
	WeeklySetsByMuscle []analyticsMuscleObs `json:"weekly_sets_by_muscle"`
	WeeklyRunningKm    []float64            `json:"weekly_running_km"`
	WeeklyLoad         []analyticsLoadObs   `json:"weekly_load"`
	E1RMExerciseID     *string              `json:"e1rm_exercise_id"`
	E1RMExerciseName   *string              `json:"e1rm_exercise_name"`
	E1RMTrend          []analyticsE1RMObs   `json:"e1rm_trend"`
	Exercises          []analyticsExObs     `json:"exercises"`
	EasyRunPaceTrend   []analyticsPaceObs   `json:"easy_run_pace_trend"`
	DailyTrainingLoad  []analyticsDailyObs  `json:"daily_training_load"`
}

type analyticsDailyObs struct {
	Date   string  `json:"date"`
	Stress float64 `json:"stress"`
	ATL    float64 `json:"atl"`
	CTL    float64 `json:"ctl"`
	TSB    float64 `json:"tsb"`
}

type analyticsMuscleObs struct {
	Muscle string    `json:"muscle"`
	Sets   []float64 `json:"sets"`
}

type analyticsLoadObs struct {
	Week         string             `json:"week"`
	Total        float64            `json:"total"`
	ByDiscipline map[string]float64 `json:"by_discipline"`
}

type analyticsE1RMObs struct {
	Date           string  `json:"date"`
	WorkoutID      string  `json:"workout_id"`
	Estimated1RMKg float64 `json:"estimated_1rm_kg"`
}

type analyticsExObs struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type analyticsPaceObs struct {
	Date         string   `json:"date"`
	WorkoutID    string   `json:"workout_id"`
	AvgPaceSecKm float64  `json:"avg_pace_sec_km"`
	DistanceM    *float64 `json:"distance_m"`
}

const (
	analyticsBenchID  = "f1111111-1111-4111-8111-111111111111"
	analyticsSquatID  = "f2222222-2222-4222-8222-222222222222"
	analyticsLiftW1   = "f3333333-3333-4333-8333-333333333333"
	analyticsLiftW2   = "f4444444-4444-4444-8444-444444444444"
	analyticsLiftPlan = "f5555555-5555-4555-8555-555555555555"
	analyticsLiftOld  = "f6666666-6666-4666-8666-666666666666"
	analyticsRunEasy  = "f7777777-7777-4777-8777-777777777777"
	analyticsRunHard  = "f8888888-8888-4888-8888-888888888888"
	analyticsRunFree  = "f9999999-9999-4999-8999-999999999999"
	analyticsBike     = "faaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func analyticsFloat(v float64) *float64 { return &v }
func analyticsInt(v int64) *int64       { return &v }

func analyticsDate(s string) *date.Date {
	parsed, err := date.Parse(s)
	if err != nil {
		panic(err)
	}

	return &parsed
}

func analyticsCreate[T any](t *testing.T, client *laraveltest.Client, row *T) {
	t.Helper()
	if err := model.Create(client.Context(), row); err != nil {
		t.Fatalf("create %T: %v", row, err)
	}
}

func analyticsWorkout(t *testing.T, client *laraveltest.Client, id, discipline, status, scheduled string, durationSec *int64, rpe *float64, span ...time.Time) {
	t.Helper()
	workout := models.Workout{
		ID:              uuid.MustParse(id),
		Discipline:      discipline,
		Title:           "Analytics " + discipline + " " + id[:8],
		ScheduledDate:   analyticsDate(scheduled),
		Status:          status,
		DurationSec:     durationSec,
		RPE:             rpe,
		ClientUpdatedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
	}
	if len(span) == 2 {
		workout.StartedAt = &span[0]
		workout.EndedAt = &span[1]
	}
	analyticsCreate(t, client, &workout)
}

func analyticsSlot(t *testing.T, client *laraveltest.Client, workoutID, exerciseID string, sets []models.WorkoutSet) {
	t.Helper()
	slotID := uuid.New()
	analyticsCreate(t, client, &models.WorkoutExercise{
		ID:              slotID,
		WorkoutID:       uuid.MustParse(workoutID),
		ExerciseID:      uuid.MustParse(exerciseID),
		OrderIndex:      0,
		ClientUpdatedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
	})
	for i := range sets {
		set := sets[i]
		set.ID = uuid.New()
		set.WorkoutExerciseID = slotID
		set.SetIndex = int64(i)
		set.ClientUpdatedAt = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
		analyticsCreate(t, client, &set)
	}
}

func analyticsPerformedSet(setType string, weight float64, reps int64) models.WorkoutSet {
	completed := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	return models.WorkoutSet{
		SetType:     setType,
		WeightKg:    analyticsFloat(weight),
		Reps:        analyticsInt(reps),
		CompletedAt: &completed,
	}
}

// seedAnalyticsFixtures writes two training weeks (Mondays
// 2026-11-30 and 2026-12-07) of lifts and runs plus planned and
// out-of-range decoys the snapshot must exclude.
func seedAnalyticsFixtures(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	createSummaryExercise(t, client, analyticsBenchID, "Bench Press", "Chest", []string{"Triceps"})
	createSummaryExercise(t, client, analyticsSquatID, "Squat", "Quadriceps", nil)

	// Week of 2026-11-30: lift (60 min x RPE 8 = 480 load) with
	// a warm-up set that must not count toward sets or e1RM.
	analyticsWorkout(t, client, analyticsLiftW1, models.DisciplineLift, models.WorkoutStatusCompleted, "2026-11-30", analyticsInt(3600), analyticsFloat(8))
	analyticsSlot(t, client, analyticsLiftW1, analyticsBenchID, []models.WorkoutSet{
		analyticsPerformedSet(models.SetTypeWarmup, 40, 8),
		analyticsPerformedSet(models.SetTypeWorking, 60, 8),   // e1RM 76
		analyticsPerformedSet(models.SetTypeWorking, 62.5, 6), // e1RM 75
	})

	// Week of 2026-12-07: lift with no stored duration (90 min
	// by timestamps x RPE 7 = 630 load).
	analyticsWorkout(t, client, analyticsLiftW2, models.DisciplineLift, models.WorkoutStatusCompleted, "2026-12-09", nil, analyticsFloat(7),
		time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC))
	analyticsSlot(t, client, analyticsLiftW2, analyticsBenchID, []models.WorkoutSet{
		analyticsPerformedSet(models.SetTypeWorking, 65, 5), // e1RM 75.8333
	})
	analyticsSlot(t, client, analyticsLiftW2, analyticsSquatID, []models.WorkoutSet{
		analyticsPerformedSet(models.SetTypeWorking, 100, 5), // e1RM 116.6667
	})

	// Decoys: a planned lift with a performed set, and a
	// completed lift before the queried range.
	analyticsWorkout(t, client, analyticsLiftPlan, models.DisciplineLift, models.WorkoutStatusPlanned, "2026-12-10", analyticsInt(3600), analyticsFloat(9))
	analyticsSlot(t, client, analyticsLiftPlan, analyticsBenchID, []models.WorkoutSet{
		analyticsPerformedSet(models.SetTypeWorking, 80, 5),
	})
	analyticsWorkout(t, client, analyticsLiftOld, models.DisciplineLift, models.WorkoutStatusCompleted, "2026-10-01", analyticsInt(3600), analyticsFloat(9))
	analyticsSlot(t, client, analyticsLiftOld, analyticsSquatID, []models.WorkoutSet{
		analyticsPerformedSet(models.SetTypeWorking, 90, 5),
	})

	// Runs: an easy Sunday run (steady target slower than the
	// guardrail threshold), a hard interval run, and an
	// unstructured run with no steps (easy by definition).
	analyticsWorkout(t, client, analyticsRunEasy, models.DisciplineRun, models.WorkoutStatusCompleted, "2026-12-06", analyticsInt(3300), analyticsFloat(5))
	analyticsStep(t, client, analyticsRunEasy, models.StepTypeSteady, analyticsInt(400))
	analyticsTelemetry(t, client, analyticsRunEasy, 10000, 330)

	analyticsWorkout(t, client, analyticsRunHard, models.DisciplineRun, models.WorkoutStatusCompleted, "2026-12-08", analyticsInt(2400), analyticsFloat(6))
	analyticsStep(t, client, analyticsRunHard, models.StepTypeInterval, nil)
	analyticsTelemetry(t, client, analyticsRunHard, 8000, 300)

	analyticsWorkout(t, client, analyticsRunFree, models.DisciplineRun, models.WorkoutStatusCompleted, "2026-12-10", analyticsInt(1500), analyticsFloat(4))
	analyticsTelemetry(t, client, analyticsRunFree, 5000, 320)

	analyticsWorkout(t, client, analyticsBike, models.DisciplineBike, models.WorkoutStatusCompleted, "2026-12-09", analyticsInt(3600), analyticsFloat(6))
}

func analyticsStep(t *testing.T, client *laraveltest.Client, workoutID, stepType string, paceMin *int64) {
	t.Helper()
	analyticsCreate(t, client, &models.EnduranceStep{
		ID:              uuid.New(),
		WorkoutID:       uuid.MustParse(workoutID),
		StepIndex:       0,
		StepType:        stepType,
		TargetType:      models.TargetTypeDistance,
		TargetValue:     3000,
		PaceMinSecKm:    paceMin,
		ClientUpdatedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
	})
}

func analyticsTelemetry(t *testing.T, client *laraveltest.Client, workoutID string, distanceM, paceSecKm float64) {
	t.Helper()
	analyticsCreate(t, client, &models.EnduranceTelemetry{
		ID:              uuid.New(),
		WorkoutID:       uuid.MustParse(workoutID),
		DistanceM:       analyticsFloat(distanceM),
		AvgPaceSecKm:    analyticsFloat(paceSecKm),
		ClientUpdatedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
	})
}

func analyticsGet(t *testing.T, client *laraveltest.Client, token, query string) analyticsBody {
	t.Helper()

	return client.WithToken(token).GetJSON("/api/analytics?" + query).AssertOK().JSON[analyticsBody]()
}

func analyticsMuscle(t *testing.T, body analyticsBody, muscle string) []float64 {
	t.Helper()
	for _, series := range body.WeeklySetsByMuscle {
		if series.Muscle == muscle {
			return series.Sets
		}
	}

	return nil
}

func TestAnalyticsSnapshotSeriesAgainstFixtures(t *testing.T) {
	client, token := workoutsClient(t)
	seedAnalyticsFixtures(t, client)

	body := analyticsGet(t, client, token, "from=2026-11-30&to=2026-12-13")

	if body.From != "2026-11-30" || body.To != "2026-12-13" {
		t.Errorf("range = %s..%s, want 2026-11-30..2026-12-13", body.From, body.To)
	}
	wantWeeks := []string{"2026-11-30", "2026-12-07"}
	if len(body.Weeks) != len(wantWeeks) {
		t.Fatalf("weeks = %v, want %v", body.Weeks, wantWeeks)
	}
	for i, want := range wantWeeks {
		if body.Weeks[i] != want {
			t.Errorf("weeks[%d] = %s, want %s", i, body.Weeks[i], want)
		}
	}

	// Weighted sets: the warm-up set and both decoy lifts
	// (planned in-range, completed out-of-range) never count.
	if got := analyticsMuscle(t, body, "Chest"); len(got) != 2 || got[0] != 2 || got[1] != 1 {
		t.Errorf("Chest sets = %v, want [2 1]", got)
	}
	if got := analyticsMuscle(t, body, "Triceps"); len(got) != 2 || got[0] != 1 || got[1] != 0.5 {
		t.Errorf("Triceps sets = %v, want [1 0.5]", got)
	}
	if got := analyticsMuscle(t, body, "Quadriceps"); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Errorf("Quadriceps sets = %v, want [0 1]", got)
	}

	if len(body.WeeklyRunningKm) != 2 || body.WeeklyRunningKm[0] != 10 || body.WeeklyRunningKm[1] != 13 {
		t.Errorf("weekly_running_km = %v, want [10 13]", body.WeeklyRunningKm)
	}

	if len(body.WeeklyLoad) != 2 {
		t.Fatalf("weekly_load = %v, want 2 weeks", body.WeeklyLoad)
	}
	// Week 1: lift 480 + easy run 55x5=275.
	if body.WeeklyLoad[0].Total != 755 || body.WeeklyLoad[0].ByDiscipline["lift"] != 480 || body.WeeklyLoad[0].ByDiscipline["run"] != 275 {
		t.Errorf("weekly_load[0] = %+v, want total 755 (lift 480, run 275)", body.WeeklyLoad[0])
	}
	// Week 2: lift falls back to timestamps (90x7=630), bike
	// 360, hard run 40x6=240, free run 25x4=100.
	if body.WeeklyLoad[1].Total != 1330 || body.WeeklyLoad[1].ByDiscipline["lift"] != 630 || body.WeeklyLoad[1].ByDiscipline["bike"] != 360 || body.WeeklyLoad[1].ByDiscipline["run"] != 340 {
		t.Errorf("weekly_load[1] = %+v, want total 1330 (lift 630, bike 360, run 340)", body.WeeklyLoad[1])
	}

	// Default exercise: Bench Press has the most points.
	if body.E1RMExerciseID == nil || *body.E1RMExerciseID != analyticsBenchID {
		t.Fatalf("e1rm_exercise_id = %v, want default Bench Press %s", body.E1RMExerciseID, analyticsBenchID)
	}
	if body.E1RMExerciseName == nil || *body.E1RMExerciseName != "Bench Press" {
		t.Errorf("e1rm_exercise_name = %v, want Bench Press", body.E1RMExerciseName)
	}
	if len(body.E1RMTrend) != 2 {
		t.Fatalf("e1rm_trend = %+v, want 2 Bench points", body.E1RMTrend)
	}
	if body.E1RMTrend[0].Date != "2026-11-30" || body.E1RMTrend[0].WorkoutID != analyticsLiftW1 {
		t.Errorf("e1rm_trend[0] = %+v, want %s on 2026-11-30", body.E1RMTrend[0], analyticsLiftW1)
	}
	summaryClose(t, "e1rm_trend[0] (60x8)", body.E1RMTrend[0].Estimated1RMKg, 76)
	if body.E1RMTrend[1].Date != "2026-12-09" || body.E1RMTrend[1].WorkoutID != analyticsLiftW2 {
		t.Errorf("e1rm_trend[1] = %+v, want %s on 2026-12-09", body.E1RMTrend[1], analyticsLiftW2)
	}
	summaryClose(t, "e1rm_trend[1] (65x5)", body.E1RMTrend[1].Estimated1RMKg, 65*(1+5.0/30))

	if len(body.Exercises) != 2 || body.Exercises[0].Name != "Bench Press" || body.Exercises[1].Name != "Squat" {
		t.Errorf("exercises = %+v, want [Bench Press Squat]", body.Exercises)
	}

	// Easy pace trend: the steady-target and unstructured runs
	// count; the interval run does not.
	if len(body.EasyRunPaceTrend) != 2 {
		t.Fatalf("easy_run_pace_trend = %+v, want 2 points", body.EasyRunPaceTrend)
	}
	if body.EasyRunPaceTrend[0].WorkoutID != analyticsRunEasy || body.EasyRunPaceTrend[0].AvgPaceSecKm != 330 {
		t.Errorf("easy_run_pace_trend[0] = %+v, want easy run at 330", body.EasyRunPaceTrend[0])
	}
	if body.EasyRunPaceTrend[1].WorkoutID != analyticsRunFree || body.EasyRunPaceTrend[1].AvgPaceSecKm != 320 {
		t.Errorf("easy_run_pace_trend[1] = %+v, want free run at 320", body.EasyRunPaceTrend[1])
	}
}

func TestAnalyticsExerciseChoiceAndValidation(t *testing.T) {
	client, token := workoutsClient(t)
	seedAnalyticsFixtures(t, client)

	body := analyticsGet(t, client, token, "from=2026-11-30&to=2026-12-13&exercise_id="+analyticsSquatID)
	if body.E1RMExerciseID == nil || *body.E1RMExerciseID != analyticsSquatID {
		t.Fatalf("e1rm_exercise_id = %v, want Squat", body.E1RMExerciseID)
	}
	if len(body.E1RMTrend) != 1 || body.E1RMTrend[0].WorkoutID != analyticsLiftW2 {
		t.Fatalf("squat trend = %+v, want one point at %s", body.E1RMTrend, analyticsLiftW2)
	}
	summaryClose(t, "squat e1rm (100x5)", body.E1RMTrend[0].Estimated1RMKg, 100*(1+5.0/30))

	badQueries := []struct {
		label, query, field string
	}{
		{"unknown exercise", "from=2026-11-30&to=2026-12-13&exercise_id=99999999-9999-4999-8999-999999999999", "exercise_id"},
		{"malformed exercise", "exercise_id=nope", "exercise_id"},
		{"malformed from", "from=2026-13-40", "from"},
		{"malformed to", "to=soon", "to"},
		{"inverted range", "from=2026-12-13&to=2026-11-30", "from"},
		{"over-wide range", "from=2020-01-01&to=2026-12-13", "from"},
	}
	for _, tc := range badQueries {
		res := client.WithToken(token).GetJSON("/api/analytics?" + tc.query)
		res.AssertStatus(400)
		errBody := res.JSON[workoutsErrorBody]()
		if errBody.Error.Code != "validation_failed" {
			t.Errorf("%s: code = %q, want validation_failed", tc.label, errBody.Error.Code)
		}
		if _, ok := errBody.Error.Fields[tc.field]; !ok {
			t.Errorf("%s: fields = %v, want %q key", tc.label, errBody.Error.Fields, tc.field)
		}
	}
}

func TestAnalyticsDefaultsAndEmptySnapshot(t *testing.T) {
	client, token := workoutsClient(t)
	client.TravelTo(time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC))

	body := analyticsGet(t, client, token, "")

	if body.To != "2026-12-13" {
		t.Errorf("default to = %s, want 2026-12-13 (today)", body.To)
	}
	// Twelve ISO weeks ending this week: Monday 2026-12-07 back
	// eleven weeks opens on 2026-09-21.
	if len(body.Weeks) != 12 || body.Weeks[0] != "2026-09-21" || body.Weeks[11] != "2026-12-07" {
		t.Errorf("default weeks = %v, want 12 Mondays 2026-09-21..2026-12-07", body.Weeks)
	}
	if len(body.WeeklyRunningKm) != 12 {
		t.Errorf("weekly_running_km = %v, want 12 zero weeks", body.WeeklyRunningKm)
	}
	for _, km := range body.WeeklyRunningKm {
		if km != 0 {
			t.Errorf("empty-database km = %v, want all zero", body.WeeklyRunningKm)
			break
		}
	}
	if len(body.WeeklyLoad) != 12 || len(body.WeeklySetsByMuscle) != 0 {
		t.Errorf("empty snapshot load/sets = %v / %v, want 12 zero weeks and no muscles", body.WeeklyLoad, body.WeeklySetsByMuscle)
	}
	if body.E1RMExerciseID != nil || body.E1RMExerciseName != nil {
		t.Errorf("empty snapshot exercise = %v/%v, want nulls", body.E1RMExerciseID, body.E1RMExerciseName)
	}
	if len(body.E1RMTrend) != 0 || len(body.Exercises) != 0 || len(body.EasyRunPaceTrend) != 0 {
		t.Errorf("empty snapshot trends = %v / %v / %v, want all empty", body.E1RMTrend, body.Exercises, body.EasyRunPaceTrend)
	}
}

// trainingLoadWorkout writes one completed (or planned) session
// for the #62 daily-load fixture, with the stress sources each
// discipline carries: recorded TSS for the bike, telemetry pace
// (added separately) for the run, session RPE for the lifts.
func trainingLoadWorkout(t *testing.T, client *laraveltest.Client, id, discipline, status, scheduled string, durationSec *int64, rpe, bikeTSS *float64) {
	t.Helper()
	analyticsCreate(t, client, &models.Workout{
		ID:              uuid.MustParse(id),
		Discipline:      discipline,
		Title:           "Load " + discipline + " " + id[:8],
		ScheduledDate:   analyticsDate(scheduled),
		Status:          status,
		DurationSec:     durationSec,
		RPE:             rpe,
		BikeTSS:         bikeTSS,
		ClientUpdatedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
	})
}

// TestAnalyticsDailyTrainingLoad checks the #62 load series
// against a hand-computed fixture. Stresses by day: 2026-11-23
// lift 60x8/6 = 80 (pre-range warm-up), 2026-11-30 bike recorded
// TSS 100, 2026-12-01 run pace TSS (360/300)^2 x 1h x 100 = 144,
// 2026-12-02 lift 80. Folding ATL += (stress-ATL)/7 and
// CTL += (stress-CTL)/42 from zero over 2026-11-23..29 rest days
// gives, on 2026-11-30, ATL 18.170476309589873 and CTL
// 3.9900509952831458; on 2026-12-02, ATL 42.410962186637455 and
// CTL 9.054011180879234. A planned 500-TSS bike on 2026-12-01
// never counts.
func TestAnalyticsDailyTrainingLoad(t *testing.T) {
	client, token := workoutsClient(t)

	trainingLoadWorkout(t, client, "b1111111-1111-4111-8111-111111111111", models.DisciplineLift, models.WorkoutStatusCompleted, "2026-11-23", analyticsInt(3600), analyticsFloat(8), nil)
	trainingLoadWorkout(t, client, "b2222222-2222-4222-8222-222222222222", models.DisciplineBike, models.WorkoutStatusCompleted, "2026-11-30", analyticsInt(3600), analyticsFloat(6), analyticsFloat(100))
	trainingLoadWorkout(t, client, "b3333333-3333-4333-8333-333333333333", models.DisciplineRun, models.WorkoutStatusCompleted, "2026-12-01", analyticsInt(3600), analyticsFloat(5), nil)
	analyticsTelemetry(t, client, "b3333333-3333-4333-8333-333333333333", 12000, 300)
	trainingLoadWorkout(t, client, "b4444444-4444-4444-8444-444444444444", models.DisciplineLift, models.WorkoutStatusCompleted, "2026-12-02", analyticsInt(3600), analyticsFloat(8), nil)
	trainingLoadWorkout(t, client, "b5555555-5555-4555-8555-555555555555", models.DisciplineBike, models.WorkoutStatusPlanned, "2026-12-01", analyticsInt(3600), analyticsFloat(6), analyticsFloat(500))

	body := analyticsGet(t, client, token, "from=2026-11-30&to=2026-12-02")
	if len(body.DailyTrainingLoad) != 3 {
		t.Fatalf("daily_training_load = %+v, want 3 days", body.DailyTrainingLoad)
	}
	want := []struct {
		date                  string
		stress, atl, ctl, tsb float64
	}{
		{"2026-11-30", 100, 18.170476309589873, 3.9900509952831458, -14.180425314306726},
		{"2026-12-01", 144, 36.146122551077035, 7.323621209681166, -28.822501341395867},
		{"2026-12-02", 80, 42.410962186637455, 9.054011180879234, -33.356951005758226},
	}
	for i, w := range want {
		day := body.DailyTrainingLoad[i]
		if day.Date != w.date {
			t.Errorf("daily_training_load[%d].date = %s, want %s", i, day.Date, w.date)
		}
		summaryClose(t, "stress "+w.date, day.Stress, w.stress)
		summaryClose(t, "atl "+w.date, day.ATL, w.atl)
		summaryClose(t, "ctl "+w.date, day.CTL, w.ctl)
		summaryClose(t, "tsb "+w.date, day.TSB, w.tsb)
	}

	// The same 2026-11-30 values appear when the range starts
	// earlier: pre-range history warms the EWMA up, so a wider
	// window never changes a day's load.
	wide := analyticsGet(t, client, token, "from=2026-11-23&to=2026-12-02")
	if len(wide.DailyTrainingLoad) != 10 {
		t.Fatalf("wide daily_training_load = %d days, want 10", len(wide.DailyTrainingLoad))
	}
	summaryClose(t, "wide-window 2026-11-30 atl", wide.DailyTrainingLoad[7].ATL, 18.170476309589873)
	summaryClose(t, "wide-window 2026-12-02 ctl", wide.DailyTrainingLoad[9].CTL, 9.054011180879234)
}

func TestAnalyticsRequiresAuth(t *testing.T) {
	client, _ := workoutsClient(t)

	res := client.GetJSON("/api/analytics")
	if res.Status == 200 {
		t.Fatalf("unauthenticated analytics = 200 body %s, want rejected", res.Body)
	}
}
