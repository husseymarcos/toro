package intervalsicu

import (
	"testing"

	"go.laravel.com/date"
	"uuid"

	"app/models"
)

func mustDate(t *testing.T, value string) date.Date {
	t.Helper()

	parsed, err := date.Parse(value)
	if err != nil {
		t.Fatalf("parse date %q: %v", value, err)
	}

	return parsed
}

func int64Ptr(v int64) *int64 { return &v }

func strPtr(v string) *string { return &v }

func TestBuildEventRunMatchesSteps(t *testing.T) {
	workoutID := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	scheduled := mustDate(t, "2026-12-10")
	workout := models.Workout{
		ID:            workoutID,
		Discipline:    models.DisciplineRun,
		Title:         "5 x 1000m Intervals",
		ScheduledDate: &scheduled,
		Status:        models.WorkoutStatusPlanned,
	}
	steps := []models.EnduranceStep{
		{StepType: models.StepTypeWarmup, TargetType: models.TargetTypeTime, TargetValue: 600, PaceMinSecKm: int64Ptr(330), PaceMaxSecKm: int64Ptr(360), HRZone: strPtr("Z2")},
		{StepType: models.StepTypeInterval, TargetType: models.TargetTypeDistance, TargetValue: 1000, PaceMinSecKm: int64Ptr(240), PaceMaxSecKm: int64Ptr(250)},
		{StepType: models.StepTypeRecovery, TargetType: models.TargetTypeTime, TargetValue: 120, HRZone: strPtr("Z1")},
		{StepType: models.StepTypeInterval, TargetType: models.TargetTypeDistance, TargetValue: 1000, PaceMinSecKm: int64Ptr(245)},
		{StepType: models.StepTypeCooldown, TargetType: models.TargetTypeTime, TargetValue: 5400, HRZone: strPtr("65-83% LTHR")},
	}

	req, err := BuildEvent(workout, steps)
	if err != nil {
		t.Fatalf("BuildEvent: %v", err)
	}

	if req.UID != "toro-workout-11111111-2222-4333-8444-555555555555" {
		t.Errorf("uid = %q, want the Toro workout uid", req.UID)
	}
	if req.Category != "WORKOUT" || req.Type != "Run" || req.Name != "5 x 1000m Intervals" {
		t.Errorf("event = %+v, want a WORKOUT Run with the workout title", req)
	}
	if req.StartDateLocal != "2026-12-10T00:00:00" {
		t.Errorf("start_date_local = %q, want the scheduled date at midnight", req.StartDateLocal)
	}

	wantDescription := "- Warm up 10m 5:30-6:00/km Pace\n" +
		"- Interval 1000mtr 4:00-4:10/km Pace\n" +
		"- Recovery 2m Z1 HR\n" +
		"- Interval 1000mtr 4:05/km Pace\n" +
		"- Cool down 1h30m 65-83% LTHR"
	if req.Description != wantDescription {
		t.Errorf("description =\n%s\nwant:\n%s", req.Description, wantDescription)
	}

	// Moving time sums the time-targeted steps only (600+120+5400);
	// the distance intervals carry no duration.
	if req.MovingTime == nil || *req.MovingTime != 6120 {
		t.Errorf("moving_time = %v, want 6120", req.MovingTime)
	}
}

func TestBuildEventBikeUsesRideTypeAndHRZone(t *testing.T) {
	scheduled := mustDate(t, "2026-12-11")
	workout := models.Workout{
		ID:            uuid.MustParse("22222222-3333-4444-8555-666666666666"),
		Discipline:    models.DisciplineBike,
		Title:         "Sweet Spot Ride",
		ScheduledDate: &scheduled,
		Status:        models.WorkoutStatusPlanned,
	}
	steps := []models.EnduranceStep{
		{StepType: models.StepTypeSteady, TargetType: models.TargetTypeTime, TargetValue: 1200, HRZone: strPtr("Z3")},
		{StepType: models.StepTypeInterval, TargetType: models.TargetTypeTime, TargetValue: 90},
	}

	req, err := BuildEvent(workout, steps)
	if err != nil {
		t.Fatalf("BuildEvent: %v", err)
	}

	if req.Type != "Ride" {
		t.Errorf("type = %q, want Ride", req.Type)
	}
	wantDescription := "- Steady 20m Z3 HR\n- Interval 1m30s"
	if req.Description != wantDescription {
		t.Errorf("description =\n%s\nwant:\n%s", req.Description, wantDescription)
	}
	if req.MovingTime == nil || *req.MovingTime != 1290 {
		t.Errorf("moving_time = %v, want 1290", req.MovingTime)
	}
}

func TestBuildEventRejectsUnpushable(t *testing.T) {
	scheduled := mustDate(t, "2026-12-10")
	step := models.EnduranceStep{StepType: models.StepTypeWarmup, TargetType: models.TargetTypeTime, TargetValue: 600}

	cases := []struct {
		name    string
		workout models.Workout
		steps   []models.EnduranceStep
	}{
		{"lift discipline", models.Workout{ID: uuid.New(), Discipline: models.DisciplineLift, Title: "Lift", ScheduledDate: &scheduled}, []models.EnduranceStep{step}},
		{"no scheduled date", models.Workout{ID: uuid.New(), Discipline: models.DisciplineRun, Title: "Run"}, []models.EnduranceStep{step}},
		{"no steps", models.Workout{ID: uuid.New(), Discipline: models.DisciplineRun, Title: "Run", ScheduledDate: &scheduled}, nil},
	}
	for _, tc := range cases {
		if _, err := BuildEvent(tc.workout, tc.steps); err == nil {
			t.Errorf("%s: BuildEvent returned no error, want refusal", tc.name)
		}
	}
}

func TestFormatDurationAndDistance(t *testing.T) {
	for seconds, want := range map[float64]string{
		0:    "0s",
		45:   "45s",
		90:   "1m30s",
		600:  "10m",
		3661: "1h1m1s",
		5400: "1h30m",
		7200: "2h",
	} {
		if got := formatDuration(seconds); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", seconds, got, want)
		}
	}
	for metres, want := range map[float64]string{
		500:    "500mtr",
		1000:   "1000mtr",
		1500.5: "1500.5mtr",
	} {
		if got := formatDistance(metres); got != want {
			t.Errorf("formatDistance(%v) = %q, want %q", metres, got, want)
		}
	}
}
