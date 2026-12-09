package feature_test

import (
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func f64(v float64) *float64 { return &v }
func i64(v int64) *int64     { return &v }
func str(v string) *string   { return &v }

func TestEnduranceTablesExistAfterMigrate(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	for _, table := range []string{"endurance_steps", "endurance_telemetry"} {
		exists, err := schema.HasTable(ctx, table)
		if err != nil {
			t.Fatalf("HasTable(%s): %v", table, err)
		}
		if !exists {
			t.Errorf("table %s missing after migrate", table)
		}
		for _, column := range []string{"id", "workout_id", "created_at", "updated_at", "deleted_at", "client_updated_at"} {
			has, err := schema.HasColumn(ctx, table, column)
			if err != nil {
				t.Fatalf("HasColumn(%s.%s): %v", table, column, err)
			}
			if !has {
				t.Errorf("table %s missing sync column %s", table, column)
			}
		}
	}
	for _, column := range []string{"step_index", "step_type", "target_type", "target_value", "pace_min_sec_km", "pace_max_sec_km", "hr_zone"} {
		has, err := schema.HasColumn(ctx, "endurance_steps", column)
		if err != nil {
			t.Fatalf("HasColumn(endurance_steps.%s): %v", column, err)
		}
		if !has {
			t.Errorf("endurance_steps missing column %s", column)
		}
	}
	for _, column := range []string{"distance_m", "avg_pace_sec_km", "elevation_gain_m", "avg_hr", "splits_json", "route_polyline"} {
		has, err := schema.HasColumn(ctx, "endurance_telemetry", column)
		if err != nil {
			t.Fatalf("HasColumn(endurance_telemetry.%s): %v", column, err)
		}
		if !has {
			t.Errorf("endurance_telemetry missing column %s", column)
		}
	}
}

func TestFiveStepIntervalRunReadsStepsInOrder(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineRun
	})

	want := []models.EnduranceStep{
		{StepIndex: 0, StepType: models.StepTypeWarmup, TargetType: models.TargetTypeTime, TargetValue: 600, PaceMinSecKm: i64(330), PaceMaxSecKm: i64(360), HRZone: str("Z2")},
		{StepIndex: 1, StepType: models.StepTypeInterval, TargetType: models.TargetTypeDistance, TargetValue: 1000, PaceMinSecKm: i64(240), PaceMaxSecKm: i64(255)},
		{StepIndex: 2, StepType: models.StepTypeRecovery, TargetType: models.TargetTypeTime, TargetValue: 120},
		{StepIndex: 3, StepType: models.StepTypeInterval, TargetType: models.TargetTypeDistance, TargetValue: 1000, PaceMinSecKm: i64(240), PaceMaxSecKm: i64(255)},
		{StepIndex: 4, StepType: models.StepTypeCooldown, TargetType: models.TargetTypeTime, TargetValue: 600, PaceMinSecKm: i64(330), PaceMaxSecKm: i64(360)},
	}
	// Insert out of order so the read order can only come from step_index.
	for _, i := range []int{3, 0, 4, 1, 2} {
		step := want[i]
		step.WorkoutID = workout.ID
		step.ClientUpdatedAt = workout.ClientUpdatedAt
		if err := model.Create(ctx, &step); err != nil {
			t.Fatalf("Create(EnduranceStep %d): %v", step.StepIndex, err)
		}
	}

	found, err := model.Query[models.Workout]().With("steps").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout with steps: %v", err)
	}
	if len(found.Steps) != len(want) {
		t.Fatalf("workout.Steps = %d rows, want %d", len(found.Steps), len(want))
	}
	for i, step := range found.Steps {
		w := want[i]
		if step.StepIndex != w.StepIndex || step.StepType != w.StepType || step.TargetType != w.TargetType || step.TargetValue != w.TargetValue {
			t.Errorf("step %d = {index:%d type:%s target:%s/%v}, want {index:%d type:%s target:%s/%v}",
				i, step.StepIndex, step.StepType, step.TargetType, step.TargetValue,
				w.StepIndex, w.StepType, w.TargetType, w.TargetValue)
		}
		if step.WorkoutID != workout.ID {
			t.Errorf("step %d workout_id = %v, want %v", i, step.WorkoutID, workout.ID)
		}
	}
	if found.Steps[0].PaceMinSecKm == nil || *found.Steps[0].PaceMinSecKm != 330 {
		t.Errorf("warmup pace_min = %v, want 330", found.Steps[0].PaceMinSecKm)
	}
	if found.Steps[0].HRZone == nil || *found.Steps[0].HRZone != "Z2" {
		t.Errorf("warmup hr_zone = %v, want Z2", found.Steps[0].HRZone)
	}
	if found.Steps[2].PaceMinSecKm != nil || found.Steps[2].HRZone != nil {
		t.Errorf("recovery pace/hr = %v/%v, want both nil", found.Steps[2].PaceMinSecKm, found.Steps[2].HRZone)
	}
}

func TestTelemetrySplitsJSONRoundTripsUnchanged(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineRun
	})

	// Start from a raw recorder payload: whitespace, omitted fields,
	// and keys outside the Split shape must all survive unchanged.
	splitsJSON := models.RawJSON(`[ { "index": 0, "distance_m": 1000, "duration_sec": 250, "avg_pace_sec_km": 250, "avg_hr": 158 }, { "index": 1, "distance_m": 1000 }, { "index": 2, "duration_sec": 61, "avg_hr": 165, "cadence_spm": 90 } ]`)
	polyline := "_p~iF~ps|U_ulLnnqC_mqNvxq`X"
	telemetry := client.Create(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = workout.ID
		m.DistanceM = f64(10042)
		m.AvgPaceSecKm = f64(312)
		m.ElevationGainM = f64(85)
		m.AvgHR = f64(152)
		m.Splits = &splitsJSON
		m.RoutePolyline = &polyline
	})

	found, err := model.Find[models.EnduranceTelemetry](ctx, telemetry.ID)
	if err != nil {
		t.Fatalf("Find(EnduranceTelemetry): %v", err)
	}
	if found.Splits == nil {
		t.Fatal("splits read back nil, want the stored JSON array")
	}
	if string(*found.Splits) != string(splitsJSON) {
		t.Errorf("splits JSON = %s, want %s (unchanged)", *found.Splits, splitsJSON)
	}
	if found.DistanceM == nil || *found.DistanceM != 10042 {
		t.Errorf("distance_m = %v, want 10042", found.DistanceM)
	}
	if found.RoutePolyline == nil || *found.RoutePolyline != polyline {
		t.Errorf("route_polyline = %v, want encoding round-trip", found.RoutePolyline)
	}

	// Eager-loaded has_one resolves the same record.
	withTelemetry, err := model.Query[models.Workout]().With("telemetry").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout with telemetry: %v", err)
	}
	if withTelemetry.Telemetry == nil || withTelemetry.Telemetry.ID != telemetry.ID {
		t.Errorf("workout.Telemetry = %+v, want telemetry %v", withTelemetry.Telemetry, telemetry.ID)
	}

	// Null splits stay null.
	plain := client.Create(factories.Workout)
	bare := client.Create(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = plain.ID
		m.Splits = nil
		m.RoutePolyline = nil
	})
	foundBare, err := model.Find[models.EnduranceTelemetry](ctx, bare.ID)
	if err != nil {
		t.Fatalf("Find(bare EnduranceTelemetry): %v", err)
	}
	if foundBare.Splits != nil {
		t.Errorf("splits = %+v, want nil for a null splits_json", foundBare.Splits)
	}
}

func TestEnduranceFactoriesAndCallerUUIDs(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout)

	stepID := uuid.New()
	step := client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.ID = stepID
		s.WorkoutID = workout.ID
		s.StepIndex = 0
	})
	if err := model.Create(ctx, &step); err != nil {
		t.Fatalf("Create(EnduranceStep): %v", err)
	}
	if step.ID != stepID {
		t.Errorf("caller UUID overwritten: got %v, want %v", step.ID, stepID)
	}
	client.AssertModelExists(&step).AssertDatabaseCount("endurance_steps", 1)

	telemetryID := uuid.New()
	telemetry := client.Make(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.ID = telemetryID
		m.WorkoutID = workout.ID
	})
	if err := model.Create(ctx, &telemetry); err != nil {
		t.Fatalf("Create(EnduranceTelemetry): %v", err)
	}
	if telemetry.ID != telemetryID {
		t.Errorf("caller UUID overwritten: got %v, want %v", telemetry.ID, telemetryID)
	}
	client.AssertModelExists(&telemetry).AssertDatabaseCount("endurance_telemetry", 1)
}

func TestEnduranceEnumsRejectInvalidValues(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workout := client.Create(factories.Workout)

	step := client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.StepType = "sprint"
	})
	if err := model.Create(ctx, &step); err == nil {
		t.Error("endurance_steps accepted step_type=sprint")
	}

	step = client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.TargetType = "reps"
	})
	if err := model.Create(ctx, &step); err == nil {
		t.Error("endurance_steps accepted target_type=reps")
	}
}

func TestEnduranceForeignKeysRejectUnknownWorkouts(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	missing := uuid.New()

	step := client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = missing
	})
	if err := model.Create(ctx, &step); err == nil {
		t.Error("endurance_steps accepted an unknown workout_id")
	}

	telemetry := client.Make(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = missing
	})
	if err := model.Create(ctx, &telemetry); err == nil {
		t.Error("endurance_telemetry accepted an unknown workout_id")
	}
}

func TestEnduranceChecksRejectOutOfRangeValues(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workout := client.Create(factories.Workout)

	step := client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.StepIndex = -1
	})
	if err := model.Create(ctx, &step); err == nil {
		t.Error("endurance_steps accepted step_index=-1")
	}

	step = client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.TargetValue = -5
	})
	if err := model.Create(ctx, &step); err == nil {
		t.Error("endurance_steps accepted target_value=-5")
	}

	step = client.Make(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.PaceMinSecKm = i64(300)
		s.PaceMaxSecKm = i64(240)
	})
	if err := model.Create(ctx, &step); err == nil {
		t.Error("endurance_steps accepted pace_min > pace_max")
	}

	telemetry := client.Make(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = workout.ID
		m.DistanceM = f64(-100)
	})
	if err := model.Create(ctx, &telemetry); err == nil {
		t.Error("endurance_telemetry accepted distance_m=-100")
	}
}

func TestOneTelemetryPerWorkout(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workout := client.Create(factories.Workout)

	client.Create(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = workout.ID
	})

	second := client.Make(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = workout.ID
	})
	if err := model.Create(ctx, &second); err == nil {
		t.Error("endurance_telemetry accepted a second record for the same workout")
	}
}

func TestEnduranceSoftDeletedExcludedFromRelations(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineRun
	})
	aliveStep := client.Create(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.StepIndex = 0
	})
	trashedStep := client.Create(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.StepIndex = 1
	})
	trash(t, ctx, &trashedStep)

	telemetry := client.Create(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = workout.ID
	})
	trash(t, ctx, &telemetry)

	found, err := model.Query[models.Workout]().With("steps", "telemetry").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout with endurance relations: %v", err)
	}
	if len(found.Steps) != 1 || found.Steps[0].ID != aliveStep.ID {
		t.Errorf("workout.Steps = %d rows, want only the live step %v", len(found.Steps), aliveStep.ID)
	}
	if found.Telemetry != nil {
		t.Errorf("workout.Telemetry = %+v, want nil for a soft-deleted record", found.Telemetry)
	}

	// Delta pulls include the tombstones on demand.
	rows, err := models.QueryWithTrashed[models.EnduranceStep]().WhereEq("workout_id", workout.ID).Get(ctx)
	if err != nil {
		t.Fatalf("QueryWithTrashed(EnduranceStep): %v", err)
	}
	if len(rows) != 2 {
		t.Errorf("QueryWithTrashed steps = %d rows, want 2 including the tombstone", len(rows))
	}
	if _, err := models.FindAlive[models.EnduranceTelemetry](ctx, telemetry.ID); err == nil {
		t.Error("FindAlive returned a soft-deleted telemetry record")
	} else if !db.IsNotFound(err) {
		t.Errorf("FindAlive(trashed telemetry) error = %v, want not-found", err)
	}
}

func TestDeletingWorkoutCascadesToEnduranceChildren(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineRun
	})
	client.Create(factories.EnduranceStep, func(s *models.EnduranceStep) {
		s.WorkoutID = workout.ID
		s.StepIndex = 0
	})
	client.Create(factories.EnduranceTelemetry, func(m *models.EnduranceTelemetry) {
		m.WorkoutID = workout.ID
	})

	if err := model.Delete(ctx, &workout); err != nil {
		t.Fatalf("Delete(Workout): %v", err)
	}

	steps, err := model.Query[models.EnduranceStep]().WhereEq("workout_id", workout.ID).Get(ctx)
	if err != nil {
		t.Fatalf("query steps after workout delete: %v", err)
	}
	if len(steps) != 0 {
		t.Errorf("endurance_steps after workout delete = %d rows, want 0 (cascade)", len(steps))
	}
	telemetry, err := model.Query[models.EnduranceTelemetry]().WhereEq("workout_id", workout.ID).Get(ctx)
	if err != nil {
		t.Fatalf("query telemetry after workout delete: %v", err)
	}
	if len(telemetry) != 0 {
		t.Errorf("endurance_telemetry after workout delete = %d rows, want 0 (cascade)", len(telemetry))
	}
}
