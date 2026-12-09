package workouts

import (
	"math"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
)

func TestEstimatedOneRMEpley(t *testing.T) {
	cases := []struct {
		weight float64
		reps   int64
		want   float64
	}{
		{100, 1, 100 * (1 + 1.0/30)},
		{60, 8, 76},
		{62.5, 6, 75},
		{50, 5, 50 * (1 + 5.0/30)},
		{140, 3, 154},
	}
	for _, tc := range cases {
		got, ok := estimatedOneRM(tc.weight, tc.reps)
		if !ok {
			t.Errorf("estimatedOneRM(%v, %d) = _, false; want %v", tc.weight, tc.reps, tc.want)
			continue
		}
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("estimatedOneRM(%v, %d) = %v, want %v", tc.weight, tc.reps, got, tc.want)
		}
	}
}

func TestEstimatedOneRMRejectsDegenerateSets(t *testing.T) {
	for _, tc := range []struct {
		weight float64
		reps   int64
	}{
		{0, 5},
		{-10, 5},
		{60, 0},
		{60, -1},
	} {
		if got, ok := estimatedOneRM(tc.weight, tc.reps); ok {
			t.Errorf("estimatedOneRM(%v, %d) = %v, true; want false", tc.weight, tc.reps, got)
		}
	}
}

func TestCountableSetExcludesWarmupAndUnperformed(t *testing.T) {
	completed := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	if countableSet(models.WorkoutSet{SetType: models.SetTypeWarmup, CompletedAt: &completed}) {
		t.Error("performed warmup set counted, want excluded")
	}
	for _, setType := range []string{models.SetTypeWorking, models.SetTypeDrop, models.SetTypePartial} {
		if !countableSet(models.WorkoutSet{SetType: setType, CompletedAt: &completed}) {
			t.Errorf("performed set type %q excluded, want counted", setType)
		}
		if countableSet(models.WorkoutSet{SetType: setType}) {
			t.Errorf("unperformed (completed_at null) set type %q counted, want excluded", setType)
		}
	}
}

func TestSecondaryMusclesCleansLibraryTags(t *testing.T) {
	json := db.NewJSON([]string{"Triceps", "Triceps", " Chest ", "", "Anterior Deltoid"})
	exercise := models.Exercise{PrimaryMuscle: "Chest", SecondaryMuscles: &json}
	got := secondaryMuscles(exercise)
	want := []string{"Triceps", "Anterior Deltoid"}
	if len(got) != len(want) {
		t.Fatalf("secondaryMuscles = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("secondaryMuscles[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	if got := secondaryMuscles(models.Exercise{PrimaryMuscle: "Chest"}); len(got) != 0 {
		t.Errorf("secondaryMuscles with null column = %v, want empty", got)
	}
}

func TestAddWeightedSetsCountsSecondaryAtHalf(t *testing.T) {
	acc := map[string]float64{}
	addWeightedSets(acc, "Chest", []string{"Triceps", "Anterior Deltoid"}, 2)
	addWeightedSets(acc, "Chest", []string{"Triceps"}, 1)
	want := map[string]float64{"Chest": 3, "Triceps": 1.5, "Anterior Deltoid": 1}
	if len(acc) != len(want) {
		t.Fatalf("weighted sets = %v, want %v", acc, want)
	}
	for muscle, value := range want {
		if acc[muscle] != value {
			t.Errorf("sets[%q] = %v, want %v (all: %v)", muscle, acc[muscle], value, acc)
		}
	}

	// Zero countable sets and a blank primary credit nothing.
	addWeightedSets(acc, "Back", nil, 0)
	addWeightedSets(acc, "", []string{"Biceps"}, 4)
	if len(acc) != len(want) {
		t.Errorf("weighted sets after no-ops = %v, want %v", acc, want)
	}
}

func TestWorkoutAnchorDatePrefersScheduledDate(t *testing.T) {
	scheduled := date.Date{Year: 2026, Month: 12, Day: 9}
	started := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	workout := models.Workout{
		ScheduledDate: &scheduled,
		StartedAt:     &started,
		CreatedAt:     time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
	}
	if got := workoutAnchorDate(workout); got != scheduled {
		t.Errorf("anchor with scheduled date = %v, want %v", got, scheduled)
	}

	workout.ScheduledDate = nil
	wantStarted := date.Date{Year: 2026, Month: 12, Day: 8}
	if got := workoutAnchorDate(workout); got != wantStarted {
		t.Errorf("anchor with start only = %v, want %v", got, wantStarted)
	}
}

func TestWorkoutInstantOrdering(t *testing.T) {
	scheduled := date.Date{Year: 2026, Month: 12, Day: 9}
	started := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	ended := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	created := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	workout := models.Workout{
		ScheduledDate: &scheduled, StartedAt: &started, EndedAt: &ended, CreatedAt: created,
	}
	if got := workoutInstant(workout); !got.Equal(started) {
		t.Errorf("instant with start = %v, want started_at %v", got, started)
	}

	// Without a start, the end outranks the scheduled midnight:
	// two lifts on one scheduled day order by when they ended.
	workout.StartedAt = nil
	if got := workoutInstant(workout); !got.Equal(ended) {
		t.Errorf("instant with end+scheduled = %v, want ended_at %v", got, ended)
	}

	workout.EndedAt = nil
	wantScheduled := scheduled.In(time.UTC)
	if got := workoutInstant(workout); !got.Equal(wantScheduled) {
		t.Errorf("instant with scheduled only = %v, want %v", got, wantScheduled)
	}

	workout.ScheduledDate = nil
	if got := workoutInstant(workout); !got.Equal(created) {
		t.Errorf("instant with timestamps only = %v, want created_at %v", got, created)
	}
}

func TestSameISOWeekBoundaries(t *testing.T) {
	// 2026-12-06 is the Sunday of ISO week 49; Monday 2026-12-07
	// opens week 50, which Sunday 2026-12-13 closes.
	mon := date.Date{Year: 2026, Month: 12, Day: 7}
	wed := date.Date{Year: 2026, Month: 12, Day: 9}
	sunDay := date.Date{Year: 2026, Month: 12, Day: 13}
	prevSun := date.Date{Year: 2026, Month: 12, Day: 6}

	if !sameISOWeek(mon, wed) || !sameISOWeek(wed, sunDay) || !sameISOWeek(mon, sunDay) {
		t.Error("week 50 days reported in different ISO weeks")
	}
	if sameISOWeek(prevSun, mon) {
		t.Error("Sunday of week 49 and Monday of week 50 reported in the same ISO week")
	}
}
