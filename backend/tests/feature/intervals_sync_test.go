package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"uuid"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/services/intervalsicu"
	"app/tests"
)

// fakeIntervalsClient stands in for the Intervals.icu API. It
// returns recorded activities and records every event post,
// upserting by UID like the real calendar (same UID, same event).
type fakeIntervalsClient struct {
	activities []intervalsicu.Activity
	events     []intervalsicu.EventRequest
	byUID      map[string]string
	err        error
}

func (f *fakeIntervalsClient) ListActivities(_ context.Context, _, _ time.Time) ([]intervalsicu.Activity, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.activities, nil
}

func (f *fakeIntervalsClient) CreateEvent(_ context.Context, req intervalsicu.EventRequest) (intervalsicu.Event, error) {
	if f.err != nil {
		return intervalsicu.Event{}, f.err
	}
	f.events = append(f.events, req)
	if f.byUID == nil {
		f.byUID = map[string]string{}
	}
	id, ok := f.byUID[req.UID]
	if !ok {
		id = fmt.Sprintf("%d", 900001+len(f.byUID))
		f.byUID[req.UID] = id
	}

	return intervalsicu.Event{ID: id, UID: req.UID, Type: req.Type, Name: req.Name}, nil
}

// recordedActivities mirrors testdata/activities.json in
// services/intervalsicu: a run, a ride, a swim, and a strength
// session the import must skip.
func recordedActivities() []intervalsicu.Activity {
	return []intervalsicu.Activity{
		{
			ID: "987654321", Name: "Morning Tempo", Type: "Run",
			StartDateLocal:    time.Date(2026, 12, 8, 7, 30, 0, 0, time.UTC),
			Description:       ptrTo("Felt strong on the rise."),
			Distance:          ptrTo(10042.0),
			MovingTime:        ptrTo(int64(3012)),
			ElevationGainM:    ptrTo(85.0),
			AverageHR:         ptrTo(152.0),
			PerceivedExertion: ptrTo(7.0),
		},
		{
			ID: "987654322", Name: "Lunch Ride", Type: "Ride",
			StartDateLocal:    time.Date(2026, 12, 8, 12, 15, 0, 0, time.UTC),
			Distance:          ptrTo(40210.0),
			MovingTime:        ptrTo(int64(5400)),
			ElevationGainM:    ptrTo(320.0),
			AverageHR:         ptrTo(138.0),
			PerceivedExertion: ptrTo(6.0),
		},
		{
			ID: "987654323", Name: "Pool Session", Type: "Swim",
			StartDateLocal:    time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC),
			Distance:          ptrTo(2000.0),
			MovingTime:        ptrTo(int64(2400)),
			PerceivedExertion: ptrTo(5.0),
		},
		{
			ID: "987654324", Name: "Strength Circuit", Type: "WeightTraining",
			StartDateLocal: time.Date(2026, 12, 9, 18, 0, 0, 0, time.UTC),
			MovingTime:     ptrTo(int64(3600)),
		},
	}
}

func intervalsWindow() (time.Time, time.Time) {
	return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
}

func countIntervalsWorkouts(t *testing.T, ctx context.Context) int {
	t.Helper()

	count, err := models.Query[models.Workout]().
		WhereEq("external_source", intervalsicu.Source).Count(ctx)
	if err != nil {
		t.Fatalf("count intervals workouts: %v", err)
	}

	return count
}

func TestIntervalsImportCreatesWorkoutsWithTelemetry(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeIntervalsClient{activities: recordedActivities()}
	svc := intervalsicu.New(fake)
	oldest, newest := intervalsWindow()

	result, err := svc.ImportActivities(ctx, oldest, newest)
	if err != nil {
		t.Fatalf("ImportActivities: %v", err)
	}
	if result.Created != 3 || result.Unsupported != 1 || result.Skipped != 0 {
		t.Fatalf("import result = %+v, want 3 created (run, ride, swim), 1 unsupported (strength)", result)
	}
	if got := countIntervalsWorkouts(t, ctx); got != 3 {
		t.Fatalf("stored intervals workouts = %d, want 3", got)
	}

	run, err := models.Query[models.Workout]().
		WhereEq("external_source", intervalsicu.Source).
		WhereEq("external_id", "987654321").First(ctx)
	if err != nil {
		t.Fatalf("find imported run: %v", err)
	}
	if run.Discipline != models.DisciplineRun || run.Status != models.WorkoutStatusCompleted || run.Title != "Morning Tempo" {
		t.Errorf("imported run = %+v, want a completed Morning Tempo run", run)
	}
	if run.DurationSec == nil || *run.DurationSec != 3012 {
		t.Errorf("duration_sec = %v, want 3012", run.DurationSec)
	}
	if run.StartedAt == nil || !run.StartedAt.Equal(time.Date(2026, 12, 8, 7, 30, 0, 0, time.UTC)) {
		t.Errorf("started_at = %v, want 2026-12-08T07:30:00Z", run.StartedAt)
	}
	if run.RPE == nil || *run.RPE != 7 {
		t.Errorf("rpe = %v, want 7 from perceived exertion", run.RPE)
	}
	if run.ScheduledDate == nil || run.ScheduledDate.String() != "2026-12-08" {
		t.Errorf("scheduled_date = %v, want 2026-12-08", run.ScheduledDate)
	}

	telemetry, err := models.Query[models.EnduranceTelemetry]().
		WhereEq("workout_id", run.ID).First(ctx)
	if err != nil {
		t.Fatalf("find imported telemetry: %v", err)
	}
	if telemetry.DistanceM == nil || *telemetry.DistanceM != 10042 {
		t.Errorf("distance_m = %v, want 10042", telemetry.DistanceM)
	}
	if telemetry.AvgHR == nil || *telemetry.AvgHR != 152 {
		t.Errorf("avg_hr = %v, want 152", telemetry.AvgHR)
	}
	if telemetry.ElevationGainM == nil || *telemetry.ElevationGainM != 85 {
		t.Errorf("elevation_gain_m = %v, want 85", telemetry.ElevationGainM)
	}
	wantPace := 3012.0 / 10042.0 * 1000
	if telemetry.AvgPaceSecKm == nil || math.Abs(*telemetry.AvgPaceSecKm-wantPace) > 0.01 {
		t.Errorf("avg_pace_sec_km = %v, want %v", telemetry.AvgPaceSecKm, wantPace)
	}
}

func TestIntervalsReimportCreatesNoDuplicates(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeIntervalsClient{activities: recordedActivities()}
	svc := intervalsicu.New(fake)
	oldest, newest := intervalsWindow()

	first, err := svc.ImportActivities(ctx, oldest, newest)
	if err != nil {
		t.Fatalf("first ImportActivities: %v", err)
	}
	if first.Created != 3 {
		t.Fatalf("first import created = %d, want 3", first.Created)
	}

	second, err := svc.ImportActivities(ctx, oldest, newest)
	if err != nil {
		t.Fatalf("second ImportActivities: %v", err)
	}
	if second.Created != 0 || second.Skipped != 3 || second.Unsupported != 1 {
		t.Errorf("re-import result = %+v, want 0 created and 3 skipped", second)
	}
	if got := countIntervalsWorkouts(t, ctx); got != 3 {
		t.Errorf("intervals workouts after re-import = %d, want still 3 (no duplicates)", got)
	}
	telemetryCount, err := model.Query[models.EnduranceTelemetry]().Count(ctx)
	if err != nil {
		t.Fatalf("count telemetry: %v", err)
	}
	if telemetryCount != 3 {
		t.Errorf("telemetry rows after re-import = %d, want still 3", telemetryCount)
	}
}

func TestIntervalsImportSkipsTombstonedWorkout(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeIntervalsClient{activities: recordedActivities()[:1]}
	svc := intervalsicu.New(fake)

	existing := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineRun
		w.Title = "Morning Tempo"
		w.Status = models.WorkoutStatusCompleted
		w.ExternalSource = ptrTo(intervalsicu.Source)
		w.ExternalID = ptrTo("987654321")
	})
	trash(t, ctx, &existing)

	oldest, newest := intervalsWindow()
	result, err := svc.ImportActivities(ctx, oldest, newest)
	if err != nil {
		t.Fatalf("ImportActivities: %v", err)
	}
	if result.Created != 0 || result.Skipped != 1 {
		t.Errorf("import result = %+v, want the tombstoned activity skipped", result)
	}
	if got := countIntervalsWorkouts(t, ctx); got != 0 {
		t.Errorf("live intervals workouts = %d, want 0 (deleted workout not resurrected)", got)
	}
	total, err := models.QueryWithTrashed[models.Workout]().
		WhereEq("external_source", intervalsicu.Source).Count(ctx)
	if err != nil {
		t.Fatalf("count with trashed: %v", err)
	}
	if total != 1 {
		t.Errorf("intervals workouts including tombstones = %d, want the single deleted row", total)
	}
}

func TestIntervalsImportIgnoresPlannedPushLink(t *testing.T) {
	// A planned workout pushed to the calendar carries the event
	// id in external_id. An activity arriving with that same id
	// text is a different record (different id space) and must
	// still import.
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeIntervalsClient{activities: recordedActivities()[:1]}
	svc := intervalsicu.New(fake)

	client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineRun
		w.Title = "Pushed Intervals"
		w.Status = models.WorkoutStatusPlanned
		w.ExternalSource = ptrTo(intervalsicu.Source)
		w.ExternalID = ptrTo("987654321")
	})

	oldest, newest := intervalsWindow()
	result, err := svc.ImportActivities(ctx, oldest, newest)
	if err != nil {
		t.Fatalf("ImportActivities: %v", err)
	}
	if result.Created != 1 {
		t.Errorf("import result = %+v, want the activity created despite the planned push link", result)
	}
}

func TestIntervalsPushPlannedWorkoutMatchesSteps(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeIntervalsClient{}
	svc := intervalsicu.New(fake)

	workoutID := uuid.New()
	scheduled := date.Date{Year: 2026, Month: 12, Day: 10}
	client.Create(factories.Workout, func(w *models.Workout) {
		w.ID = workoutID
		w.Discipline = models.DisciplineRun
		w.Title = "5 x 1000m Intervals"
		w.Status = models.WorkoutStatusPlanned
		w.ScheduledDate = &scheduled
		w.StartedAt = nil
		w.EndedAt = nil
		w.DurationSec = nil
	})
	steps := []models.EnduranceStep{
		{StepIndex: 0, StepType: models.StepTypeWarmup, TargetType: models.TargetTypeTime, TargetValue: 600, PaceMinSecKm: ptrTo(int64(330)), PaceMaxSecKm: ptrTo(int64(360)), HRZone: ptrTo("Z2"), ClientUpdatedAt: time.Now().UTC()},
		{StepIndex: 1, StepType: models.StepTypeInterval, TargetType: models.TargetTypeDistance, TargetValue: 1000, PaceMinSecKm: ptrTo(int64(240)), PaceMaxSecKm: ptrTo(int64(250)), ClientUpdatedAt: time.Now().UTC()},
		{StepIndex: 2, StepType: models.StepTypeRecovery, TargetType: models.TargetTypeTime, TargetValue: 120, HRZone: ptrTo("Z1"), ClientUpdatedAt: time.Now().UTC()},
		{StepIndex: 3, StepType: models.StepTypeCooldown, TargetType: models.TargetTypeTime, TargetValue: 900, ClientUpdatedAt: time.Now().UTC()},
	}
	for i := range steps {
		step := steps[i]
		client.Create(factories.EnduranceStep, func(s *models.EnduranceStep) {
			*s = step
			s.WorkoutID = workoutID
			s.ID = uuid.New()
		})
	}

	row, err := svc.PushWorkout(ctx, workoutID)
	if err != nil {
		t.Fatalf("PushWorkout: %v", err)
	}
	if len(fake.events) != 1 {
		t.Fatalf("pushed events = %d, want 1", len(fake.events))
	}

	event := fake.events[0]
	if event.UID != "toro-workout-"+workoutID.String() {
		t.Errorf("event uid = %q, want toro-workout-<workout id>", event.UID)
	}
	if event.Category != "WORKOUT" || event.Type != "Run" || event.Name != "5 x 1000m Intervals" {
		t.Errorf("event = %+v, want a WORKOUT Run named after the workout", event)
	}
	if event.StartDateLocal != "2026-12-10T00:00:00" {
		t.Errorf("event start = %q, want the scheduled date at midnight", event.StartDateLocal)
	}
	wantDescription := "- Warm up 10m 5:30-6:00/km Pace\n" +
		"- Interval 1000mtr 4:00-4:10/km Pace\n" +
		"- Recovery 2m Z1 HR\n" +
		"- Cool down 15m"
	if event.Description != wantDescription {
		t.Errorf("pushed description =\n%s\nwant the step structure:\n%s", event.Description, wantDescription)
	}
	if event.MovingTime == nil || *event.MovingTime != 1620 {
		t.Errorf("event moving_time = %v, want 1620 (600+120+900)", event.MovingTime)
	}

	if row.ExternalSource == nil || *row.ExternalSource != intervalsicu.Source {
		t.Errorf("stored external_source = %v, want %q", row.ExternalSource, intervalsicu.Source)
	}
	if row.ExternalID == nil || *row.ExternalID == "" {
		t.Fatalf("stored external_id = %v, want the event id", row.ExternalID)
	}
	storedID := *row.ExternalID
	stored, err := models.Find[models.Workout](ctx, workoutID)
	if err != nil {
		t.Fatalf("reload pushed workout: %v", err)
	}
	if stored.ExternalID == nil || *stored.ExternalID != storedID {
		t.Errorf("persisted external_id = %v, want %q", stored.ExternalID, storedID)
	}

	// Re-pushing upserts the same event by UID instead of
	// creating a second calendar entry.
	if _, err := svc.PushWorkout(ctx, workoutID); err != nil {
		t.Fatalf("re-push PushWorkout: %v", err)
	}
	if len(fake.events) != 2 {
		t.Fatalf("event posts after re-push = %d, want 2 attempts", len(fake.events))
	}
	if len(fake.byUID) != 1 {
		t.Errorf("distinct events after re-push = %d, want 1 (upsert by UID)", len(fake.byUID))
	}
	again, err := models.Find[models.Workout](ctx, workoutID)
	if err != nil {
		t.Fatalf("reload after re-push: %v", err)
	}
	if again.ExternalID == nil || *again.ExternalID != storedID {
		t.Errorf("external_id after re-push = %v, want unchanged %q", again.ExternalID, storedID)
	}
}

func TestIntervalsPushRejectsUnpushableWorkouts(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeIntervalsClient{}
	svc := intervalsicu.New(fake)

	seed := func(discipline, status string, withSteps bool) uuid.UUID {
		id := uuid.New()
		scheduled := date.Date{Year: 2026, Month: 12, Day: 10}
		client.Create(factories.Workout, func(w *models.Workout) {
			w.ID = id
			w.Discipline = discipline
			w.Title = "Push Probe"
			w.Status = status
			w.ScheduledDate = &scheduled
		})
		if withSteps {
			client.Create(factories.EnduranceStep, func(s *models.EnduranceStep) {
				s.ID = uuid.New()
				s.WorkoutID = id
				s.StepIndex = 0
				s.StepType = models.StepTypeWarmup
				s.TargetType = models.TargetTypeTime
				s.TargetValue = 600
			})
		}

		return id
	}

	cases := []struct {
		name string
		id   uuid.UUID
	}{
		{"completed run", seed(models.DisciplineRun, models.WorkoutStatusCompleted, true)},
		{"planned lift", seed(models.DisciplineLift, models.WorkoutStatusPlanned, true)},
		{"planned run without steps", seed(models.DisciplineRun, models.WorkoutStatusPlanned, false)},
	}
	for _, tc := range cases {
		if _, err := svc.PushWorkout(ctx, tc.id); !errors.Is(err, intervalsicu.ErrNotPushable) {
			t.Errorf("%s: err = %v, want ErrNotPushable", tc.name, err)
		}
	}
	if _, err := svc.PushWorkout(ctx, uuid.New()); !errors.Is(err, intervalsicu.ErrNotFound) {
		t.Errorf("missing workout err = %v, want ErrNotFound", err)
	}
	if len(fake.events) != 0 {
		t.Errorf("event posts = %d, want 0 for unpushable workouts", len(fake.events))
	}
}

func TestIntervalsDisabledWithoutConfig(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	// No client, exactly as services.New leaves it when either
	// INTERVALS_ICU_* var is unset.
	svc := intervalsicu.New(nil)
	if svc.Enabled() {
		t.Fatal("Enabled() = true with no client, want false")
	}

	oldest, newest := intervalsWindow()
	result, err := svc.ImportActivities(ctx, oldest, newest)
	if err != nil {
		t.Fatalf("ImportActivities while disabled: %v, want nil (feature off, not failed)", err)
	}
	if !result.Disabled || result.Created != 0 {
		t.Errorf("import result = %+v, want disabled with nothing created", result)
	}

	push, err := svc.PushPlanned(ctx)
	if err != nil || !push.Disabled {
		t.Errorf("PushPlanned while disabled = %+v, %v, want disabled and nil", push, err)
	}
	if err := svc.Sync(ctx); err != nil {
		t.Errorf("Sync while disabled: %v, want nil", err)
	}
	if _, err := svc.PushWorkout(ctx, uuid.New()); !errors.Is(err, intervalsicu.ErrDisabled) {
		t.Errorf("PushWorkout while disabled err = %v, want ErrDisabled", err)
	}
	if got := countIntervalsWorkouts(t, ctx); got != 0 {
		t.Errorf("intervals workouts = %d, want 0 while disabled", got)
	}
	if out := logs.String(); !strings.Contains(out, "INTERVALS_ICU_API_KEY") || !strings.Contains(out, "disabled") {
		t.Errorf("log output = %q, want a line naming the missing INTERVALS_ICU_API_KEY and the disabled feature", out)
	}
}

func TestIntervalsSyncJobDisabledByDefaultConfig(t *testing.T) {
	// The default test app sets no INTERVALS_ICU_* vars, so
	// services.New wires no client: dispatching the scheduled job
	// succeeds as a no-op and imports nothing.
	client := tests.New(t)
	ctx := client.Context()

	if err := queue.DispatchSync(ctx, jobs.SyncIntervals{}); err != nil {
		t.Fatalf("DispatchSync disabled job: %v, want nil", err)
	}
	if got := countIntervalsWorkouts(t, ctx); got != 0 {
		t.Errorf("intervals workouts after disabled job = %d, want 0", got)
	}
}

func TestIntervalsSyncJobImportsAndPushesWhenConfigured(t *testing.T) {
	fake := &fakeIntervalsClient{activities: recordedActivities()}
	swap := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Services = laravel.BuildServices(func(_ *config.Env, _ *laravel.App) services.Services {
			return services.Services{IntervalsICU: intervalsicu.New(fake)}
		})
	})
	client := tests.New(t, swap)
	ctx := client.Context()

	// A planned run tomorrow (real-clock relative: the push sweep
	// windows on today) with one warmup step.
	workoutID := uuid.New()
	scheduled := date.Of(time.Now().UTC().AddDate(0, 0, 1))
	client.Create(factories.Workout, func(w *models.Workout) {
		w.ID = workoutID
		w.Discipline = models.DisciplineRun
		w.Title = "Tomorrow Intervals"
		w.Status = models.WorkoutStatusPlanned
		w.ScheduledDate = &scheduled
	})
	client.Create(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.ID = uuid.New()
		s.WorkoutID = workoutID
		s.StepIndex = 0
		s.StepType = models.StepTypeWarmup
		s.TargetType = models.TargetTypeTime
		s.TargetValue = 600
	})

	if err := queue.DispatchSync(ctx, jobs.SyncIntervals{}); err != nil {
		t.Fatalf("DispatchSync configured job: %v", err)
	}

	if got := countIntervalsWorkouts(t, ctx); got != 4 {
		t.Errorf("intervals workouts after job = %d, want 3 imported + 1 push-linked", got)
	}
	if len(fake.events) != 1 {
		t.Fatalf("pushed events = %d, want the 1 planned workout pushed", len(fake.events))
	}
	if fake.events[0].UID != "toro-workout-"+workoutID.String() {
		t.Errorf("pushed uid = %q, want the planned workout's uid", fake.events[0].UID)
	}
}
