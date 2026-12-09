package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func ptrTo[T any](v T) *T { return &v }

func ptrJSON(v []string) *db.JSON[[]string] { return ptrTo(db.NewJSON(v)) }

func TestStrengthTablesExistAfterMigrate(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	for _, table := range []string{"exercises", "gym_profiles", "workout_exercises", "workout_sets"} {
		exists, err := schema.HasTable(ctx, table)
		if err != nil {
			t.Fatalf("HasTable(%s): %v", table, err)
		}
		if !exists {
			t.Errorf("table %s missing after migrate", table)
		}
		for _, column := range []string{"id", "created_at", "updated_at", "deleted_at", "client_updated_at"} {
			has, err := schema.HasColumn(ctx, table, column)
			if err != nil {
				t.Fatalf("HasColumn(%s.%s): %v", table, column, err)
			}
			if !has {
				t.Errorf("table %s missing sync column %s", table, column)
			}
		}
	}
	for table, column := range map[string]string{
		"exercises":         "secondary_muscles_json",
		"gym_profiles":      "equipment_json",
		"workout_exercises": "superset_group",
		"workout_sets":      "set_type",
	} {
		has, err := schema.HasColumn(ctx, table, column)
		if err != nil {
			t.Fatalf("HasColumn(%s.%s): %v", table, column, err)
		}
		if !has {
			t.Errorf("table %s missing column %s", table, column)
		}
	}
}

func TestStrengthFactoriesCreateEveryModel(t *testing.T) {
	client := tests.New(t)

	exercise := client.Create(factories.Exercise)
	client.AssertModelExists(&exercise).AssertDatabaseCount("exercises", 1)

	profile := client.Create(factories.GymProfile)
	client.AssertModelExists(&profile).AssertDatabaseCount("gym_profiles", 1)

	workout := client.Create(factories.Workout)
	slot := client.Create(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = exercise.ID
	})
	client.AssertModelExists(&slot).AssertDatabaseCount("workout_exercises", 1)

	set := client.Create(factories.WorkoutSet, func(s *models.WorkoutSet) {
		s.WorkoutExerciseID = slot.ID
	})
	client.AssertModelExists(&set).AssertDatabaseCount("workout_sets", 1)
}

func TestStrengthCallerSuppliedUUIDPrimaryKeysAreKept(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	exerciseID := uuid.New()
	exercise := client.Make(factories.Exercise, func(e *models.Exercise) { e.ID = exerciseID })
	if err := model.Create(ctx, &exercise); err != nil {
		t.Fatalf("Create(Exercise): %v", err)
	}
	if exercise.ID != exerciseID {
		t.Errorf("caller UUID overwritten: got %v, want %v", exercise.ID, exerciseID)
	}

	profileID := uuid.New()
	profile := client.Make(factories.GymProfile, func(p *models.GymProfile) { p.ID = profileID })
	if err := model.Create(ctx, &profile); err != nil {
		t.Fatalf("Create(GymProfile): %v", err)
	}
	if profile.ID != profileID {
		t.Errorf("caller UUID overwritten: got %v, want %v", profile.ID, profileID)
	}
}

// buildFullLiftWorkout persists one complete lift: a workout with
// two supersetted exercise slots and logged sets, mirroring the
// OpenAPI WorkoutExercise example. It returns the workout and the
// slot ids in order_index order.
func buildFullLiftWorkout(t *testing.T, client *laraveltest.Client) (models.Workout, []uuid.UUID) {
	t.Helper()

	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.Discipline = models.DisciplineLift
		w.Title = "Upper Body Strength"
		w.Status = models.WorkoutStatusCompleted
	})

	bench := client.Create(factories.Exercise, func(e *models.Exercise) {
		e.Name = "Bench Press"
		e.PrimaryMuscle = "Chest"
		e.SecondaryMuscles = ptrJSON([]string{"Triceps", "Anterior Deltoid"})
		e.Equipment = ptrTo("Barbell")
		e.IsCustom = false
	})
	incline := client.Create(factories.Exercise, func(e *models.Exercise) {
		e.Name = "Incline Dumbbell Press"
		e.PrimaryMuscle = "Chest"
		e.SecondaryMuscles = ptrJSON([]string{"Anterior Deltoid"})
		e.Equipment = ptrTo("Dumbbell")
	})

	superset := "A"
	slotIDs := []uuid.UUID{}
	benchSlot := client.Create(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = bench.ID
		s.OrderIndex = 0
		s.SupersetGroup = &superset
		s.TargetSets = ptrTo(int64(4))
		s.TargetRepMin = ptrTo(int64(6))
		s.TargetRepMax = ptrTo(int64(8))
		s.TargetRIR = ptrTo(1.0)
		s.RestSec = ptrTo(int64(180))
	})
	slotIDs = append(slotIDs, benchSlot.ID)
	inclineSlot := client.Create(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = incline.ID
		s.OrderIndex = 1
		s.SupersetGroup = &superset
		s.RestSec = ptrTo(int64(90))
	})
	slotIDs = append(slotIDs, inclineSlot.ID)

	started := time.Date(2026, 12, 9, 8, 10, 0, 0, time.UTC)
	specs := []struct {
		setType  string
		weightKg float64
		reps     int64
		rir      *float64
	}{
		{models.SetTypeWarmup, 20, 10, nil},
		{models.SetTypeWorking, 60, 8, ptrTo(2.0)},
		{models.SetTypeWorking, 60, 8, ptrTo(1.0)},
		{models.SetTypeWorking, 62.5, 6, ptrTo(0.0)},
	}
	// Insert sets out of set_index order, as an offline sync can:
	// eager loading must still return them in set_index order.
	for _, idx := range []int64{2, 0, 3, 1} {
		setSpec := specs[idx]
		completed := started.Add(time.Duration(idx) * 5 * time.Minute)
		client.Create(factories.WorkoutSet, func(s *models.WorkoutSet) {
			s.WorkoutExerciseID = benchSlot.ID
			s.SetIndex = idx
			s.SetType = setSpec.setType
			s.WeightKg = ptrTo(setSpec.weightKg)
			s.Reps = ptrTo(setSpec.reps)
			s.RIR = setSpec.rir
			s.CompletedAt = &completed
		})
	}

	return workout, slotIDs
}

func TestFullLiftWorkoutRelationsLoad(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workout, slotIDs := buildFullLiftWorkout(t, client)

	found, err := model.Query[models.Workout]().With("workout_exercises.workout_sets").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout with nested sets: %v", err)
	}
	if len(found.WorkoutExercises) != 2 {
		t.Fatalf("workout.WorkoutExercises = %d slots, want 2", len(found.WorkoutExercises))
	}
	for i, slot := range found.WorkoutExercises {
		if slot.OrderIndex != int64(i) {
			t.Errorf("workout_exercises[%d].order_index = %d, want slots in order_index order", i, slot.OrderIndex)
		}
	}
	slotsByOrder := map[int64]models.WorkoutExercise{}
	for _, slot := range found.WorkoutExercises {
		slotsByOrder[slot.OrderIndex] = slot
	}
	benchSlot, ok := slotsByOrder[0]
	if !ok {
		t.Fatalf("no slot at order_index 0 in %+v", slotsByOrder)
	}
	if benchSlot.SupersetGroup == nil || *benchSlot.SupersetGroup != "A" {
		t.Errorf("bench slot superset_group = %v, want A", benchSlot.SupersetGroup)
	}
	if benchSlot.TargetSets == nil || *benchSlot.TargetSets != 4 {
		t.Errorf("bench slot target_sets = %v, want 4", benchSlot.TargetSets)
	}
	if benchSlot.TargetRepMin == nil || *benchSlot.TargetRepMin != 6 || benchSlot.TargetRepMax == nil || *benchSlot.TargetRepMax != 8 {
		t.Errorf("bench slot rep range = %v-%v, want 6-8", benchSlot.TargetRepMin, benchSlot.TargetRepMax)
	}
	if benchSlot.TargetRIR == nil || *benchSlot.TargetRIR != 1 {
		t.Errorf("bench slot target_rir = %v, want 1", benchSlot.TargetRIR)
	}
	if benchSlot.RestSec == nil || *benchSlot.RestSec != 180 {
		t.Errorf("bench slot rest_sec = %v, want 180", benchSlot.RestSec)
	}
	if len(benchSlot.WorkoutSets) != 4 {
		t.Fatalf("bench slot sets = %d, want 4", len(benchSlot.WorkoutSets))
	}
	for i, set := range benchSlot.WorkoutSets {
		if set.SetIndex != int64(i) {
			t.Errorf("workout_sets[%d].set_index = %d, want sets in set_index order", i, set.SetIndex)
		}
	}
	setsByIndex := map[int64]models.WorkoutSet{}
	for _, set := range benchSlot.WorkoutSets {
		setsByIndex[set.SetIndex] = set
	}
	if got := setsByIndex[0].SetType; got != models.SetTypeWarmup {
		t.Errorf("set 0 type = %q, want %q", got, models.SetTypeWarmup)
	}
	if got := setsByIndex[1]; got.WeightKg == nil || *got.WeightKg != 60 || got.Reps == nil || *got.Reps != 8 {
		t.Errorf("set 1 = %+v, want 60kg x 8", got)
	}
	if got := setsByIndex[3]; got.RIR == nil || *got.RIR != 0 {
		t.Errorf("set 3 rir = %v, want 0", got.RIR)
	}

	// The slot loads its parents and sets together.
	slot, err := model.Query[models.WorkoutExercise]().With("workout", "exercise", "workout_sets").WhereEq("id", slotIDs[0]).First(ctx)
	if err != nil {
		t.Fatalf("query slot with relations: %v", err)
	}
	if slot.Workout == nil || slot.Workout.ID != workout.ID {
		t.Errorf("slot.Workout = %+v, want workout %v", slot.Workout, workout.ID)
	}
	if slot.Exercise == nil || slot.Exercise.Name != "Bench Press" {
		t.Fatalf("slot.Exercise = %+v, want Bench Press", slot.Exercise)
	}
	if slot.Exercise.SecondaryMuscles == nil {
		t.Fatal("exercise secondary_muscles read back nil, want stored JSON array")
	}
	if got := (*slot.Exercise.SecondaryMuscles).V; len(got) != 2 || got[0] != "Triceps" || got[1] != "Anterior Deltoid" {
		t.Errorf("exercise secondary_muscles = %v, want [Triceps Anterior Deltoid]", got)
	}
	if len(slot.WorkoutSets) != 4 {
		t.Errorf("slot.WorkoutSets = %d sets, want 4", len(slot.WorkoutSets))
	}

	// The exercise loads the slots it appears in.
	withSlots, err := model.Query[models.Exercise]().With("workout_exercises").WhereEq("id", slot.Exercise.ID).First(ctx)
	if err != nil {
		t.Fatalf("query exercise with slots: %v", err)
	}
	if len(withSlots.WorkoutExercises) != 1 || withSlots.WorkoutExercises[0].ID != slot.ID {
		t.Errorf("exercise.WorkoutExercises = %+v, want the bench slot %v", withSlots.WorkoutExercises, slot.ID)
	}
}

func TestGymProfileEquipmentJSONRoundTrips(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	profile := client.Create(factories.GymProfile, func(p *models.GymProfile) {
		p.Name = "Commercial Gym"
		p.Equipment = ptrJSON([]string{"Barbell", "Squat rack", "Dumbbells 2.5-50 kg", "Cable station"})
	})
	found, err := model.Find[models.GymProfile](ctx, profile.ID)
	if err != nil {
		t.Fatalf("Find(GymProfile): %v", err)
	}
	if found.Equipment == nil {
		t.Fatal("gym profile equipment read back nil, want stored JSON array")
	}
	want := []string{"Barbell", "Squat rack", "Dumbbells 2.5-50 kg", "Cable station"}
	got := (*found.Equipment).V
	if len(got) != len(want) {
		t.Fatalf("equipment = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("equipment[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	withoutEquipment := client.Create(factories.GymProfile, func(p *models.GymProfile) { p.Equipment = nil })
	found, err = model.Find[models.GymProfile](ctx, withoutEquipment.ID)
	if err != nil {
		t.Fatalf("Find(GymProfile without equipment): %v", err)
	}
	if found.Equipment != nil {
		t.Errorf("equipment = %+v, want nil for a null equipment_json", found.Equipment)
	}
}

func TestSetTypeEnumRejectsInvalidValues(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout)
	exercise := client.Create(factories.Exercise)
	slot := client.Create(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = exercise.ID
	})

	t.Run("invalid set_type", func(t *testing.T) {
		set := client.Make(factories.WorkoutSet, func(s *models.WorkoutSet) {
			s.WorkoutExerciseID = slot.ID
			s.SetType = "failure"
		})
		if err := model.Create(ctx, &set); err == nil {
			t.Error("workout_sets accepted set_type=failure")
		}
	})
	for i, valid := range []string{models.SetTypeWarmup, models.SetTypeWorking, models.SetTypeDrop, models.SetTypePartial} {
		setType := valid
		spec := client.Make(factories.WorkoutSet, func(s *models.WorkoutSet) {
			s.WorkoutExerciseID = slot.ID
			s.SetIndex = int64(10 + i)
			s.SetType = setType
		})
		if err := model.Create(ctx, &spec); err != nil {
			t.Errorf("workout_sets rejected valid set_type=%s: %v", setType, err)
		}
	}
}

func TestOmittedSetTypeIsRejected(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout)
	exercise := client.Create(factories.Exercise)
	slot := client.Create(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = exercise.ID
	})
	// set_type is required on writes (OpenAPI WorkoutSetUpsert), so
	// there is deliberately no database default to fall back to.
	set := client.Make(factories.WorkoutSet, func(s *models.WorkoutSet) {
		s.WorkoutExerciseID = slot.ID
		s.SetType = ""
	})
	if err := model.Create(ctx, &set); err == nil {
		t.Error("workout_sets accepted an omitted set_type")
	}
}

func TestStrengthSoftDeletedRowsExcludedByDefaultAndIncludableOnDemand(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	since := time.Now().Add(-time.Hour).UTC()
	_, slotIDs := buildFullLiftWorkout(t, client)

	slot, err := model.Find[models.WorkoutExercise](ctx, slotIDs[0])
	if err != nil {
		t.Fatalf("Find(WorkoutExercise): %v", err)
	}
	sets, err := model.Query[models.WorkoutSet]().WhereEq("workout_exercise_id", slot.ID).Get(ctx)
	if err != nil {
		t.Fatalf("query sets: %v", err)
	}
	if len(sets) != 4 {
		t.Fatalf("sets = %d, want 4", len(sets))
	}
	trashedSet := sets[0]
	trash(t, ctx, &trashedSet)

	rows, err := models.Query[models.WorkoutSet]().WhereEq("workout_exercise_id", slot.ID).Get(ctx)
	if err != nil {
		t.Fatalf("Query(WorkoutSet): %v", err)
	}
	if len(rows) != 3 {
		t.Errorf("default Query sets = %d rows, want 3 (tombstone excluded)", len(rows))
	}

	// Relations exclude the tombstone the same way.
	found, err := model.Query[models.WorkoutExercise]().With("workout_sets").WhereEq("id", slot.ID).First(ctx)
	if err != nil {
		t.Fatalf("query slot with sets: %v", err)
	}
	if len(found.WorkoutSets) != 3 {
		t.Errorf("slot.WorkoutSets = %d sets, want 3 (tombstone excluded)", len(found.WorkoutSets))
	}

	// Delta pulls include the tombstone so clients learn about it.
	rows, err = model.Query[models.WorkoutSet]().WhereGe("updated_at", since).Get(ctx)
	if err != nil {
		t.Fatalf("delta pull (WorkoutSet): %v", err)
	}
	if len(rows) != 4 {
		t.Errorf("delta pull sets = %d rows, want 4 including the tombstone", len(rows))
	}
}

func TestStrengthEagerLoadExcludesSoftDeletedExercise(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	_, slotIDs := buildFullLiftWorkout(t, client)

	slot, err := model.Find[models.WorkoutExercise](ctx, slotIDs[0])
	if err != nil {
		t.Fatalf("Find(WorkoutExercise): %v", err)
	}
	exercise, err := model.Find[models.Exercise](ctx, slot.ExerciseID)
	if err != nil {
		t.Fatalf("Find(Exercise): %v", err)
	}
	trash(t, ctx, &exercise)

	found, err := models.QueryAlive[models.WorkoutExercise]().With("exercise").WhereEq("id", slot.ID).First(ctx)
	if err != nil {
		t.Fatalf("query live slot with trashed exercise: %v", err)
	}
	if found.Exercise != nil {
		t.Errorf("slot.Exercise = %+v, want nil for a soft-deleted exercise", found.Exercise)
	}
}

func TestStrengthForeignKeysRejectUnknownParents(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	missing := uuid.New()
	workout := client.Create(factories.Workout)
	exercise := client.Create(factories.Exercise)

	slot := client.Make(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = missing
		s.ExerciseID = exercise.ID
	})
	if err := model.Create(ctx, &slot); err == nil {
		t.Error("workout_exercises accepted an unknown workout_id")
	}

	slot = client.Make(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = missing
	})
	if err := model.Create(ctx, &slot); err == nil {
		t.Error("workout_exercises accepted an unknown exercise_id")
	}

	set := client.Make(factories.WorkoutSet, func(s *models.WorkoutSet) {
		s.WorkoutExerciseID = missing
	})
	if err := model.Create(ctx, &set); err == nil {
		t.Error("workout_sets accepted an unknown workout_exercise_id")
	}
}

func TestStrengthNumericChecksRejectOutOfRangeValues(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workout := client.Create(factories.Workout)
	exercise := client.Create(factories.Exercise)
	slot := client.Create(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = exercise.ID
	})

	negativeWeight := -1.0
	set := client.Make(factories.WorkoutSet, func(s *models.WorkoutSet) {
		s.WorkoutExerciseID = slot.ID
		s.WeightKg = &negativeWeight
	})
	if err := model.Create(ctx, &set); err == nil {
		t.Error("workout_sets accepted weight_kg=-1")
	}

	badSlot := client.Make(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = exercise.ID
		s.OrderIndex = -1
	})
	if err := model.Create(ctx, &badSlot); err == nil {
		t.Error("workout_exercises accepted order_index=-1")
	}

	reversed := client.Make(factories.WorkoutExercise, func(s *models.WorkoutExercise) {
		s.WorkoutID = workout.ID
		s.ExerciseID = exercise.ID
		s.OrderIndex = 9
		s.TargetRepMin = ptrTo(int64(10))
		s.TargetRepMax = ptrTo(int64(6))
	})
	if err := model.Create(ctx, &reversed); err == nil {
		t.Error("workout_exercises accepted rep range 10-6")
	}
}
