package workouts

import (
	"math"
	"testing"
	"time"

	"go.laravel.com/date"
	"uuid"

	"app/models"
)

func analyticsClose(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

func TestWeekMondaysCoversRangeInclusive(t *testing.T) {
	// 2026-12-07 is a Monday; the range below spans the end of
	// ISO week 49 (Sunday 2026-12-06) through week 50.
	weeks := weekMondays(
		date.Date{Year: 2026, Month: 12, Day: 6},
		date.Date{Year: 2026, Month: 12, Day: 13},
	)
	want := []date.Date{
		{Year: 2026, Month: 11, Day: 30},
		{Year: 2026, Month: 12, Day: 7},
	}
	if len(weeks) != len(want) {
		t.Fatalf("weekMondays = %v, want %v", weeks, want)
	}
	for i := range want {
		if weeks[i] != want[i] {
			t.Errorf("weekMondays[%d] = %v, want %v", i, weeks[i], want[i])
		}
	}

	// A single day yields exactly its week's Monday.
	single := weekMondays(
		date.Date{Year: 2026, Month: 12, Day: 9},
		date.Date{Year: 2026, Month: 12, Day: 9},
	)
	if len(single) != 1 || single[0] != (date.Date{Year: 2026, Month: 12, Day: 7}) {
		t.Errorf("weekMondays single day = %v, want [2026-12-07]", single)
	}
}

func TestSessionRPELoadUsesDurationAndRPE(t *testing.T) {
	duration := int64(3600)
	rpe := 8.0
	load, ok := sessionRPELoad(models.Workout{DurationSec: &duration, RPE: &rpe})
	if !ok {
		t.Fatal("sessionRPELoad with duration+rpe = _, false; want true")
	}
	analyticsClose(t, "60 min x RPE 8", load, 480)
}

func TestSessionRPELoadFallsBackToTimestamps(t *testing.T) {
	started := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	ended := time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC)
	rpe := 7.0
	load, ok := sessionRPELoad(models.Workout{StartedAt: &started, EndedAt: &ended, RPE: &rpe})
	if !ok {
		t.Fatal("sessionRPELoad with timestamps+rpe = _, false; want true")
	}
	analyticsClose(t, "90 min x RPE 7", load, 630)

	// A stored duration wins over the timestamps when both exist.
	duration := int64(1800)
	load, ok = sessionRPELoad(models.Workout{
		DurationSec: &duration, StartedAt: &started, EndedAt: &ended, RPE: &rpe,
	})
	if !ok {
		t.Fatal("sessionRPELoad with both durations = _, false; want true")
	}
	analyticsClose(t, "stored 30 min x RPE 7", load, 210)
}

func TestSessionRPELoadRejectsMissingInputs(t *testing.T) {
	duration := int64(3600)
	zero := int64(0)
	rpe := 8.0
	cases := []models.Workout{
		{DurationSec: &duration},                // no RPE
		{RPE: &rpe},                             // no duration at all
		{DurationSec: &zero, RPE: &rpe},         // zero duration
		{DurationSec: &duration, RPE: new(float64)}, // RPE present but zero still loads 0 minutes x 0
	}
	// The first three have no load; a present zero RPE computes
	// a zero load and reports true.
	for i, workout := range cases[:3] {
		if load, ok := sessionRPELoad(workout); ok {
			t.Errorf("case %d: sessionRPELoad = %v, true; want _, false", i, load)
		}
	}
	load, ok := sessionRPELoad(cases[3])
	if !ok {
		t.Fatal("sessionRPELoad with zero RPE = _, false; want true with 0")
	}
	analyticsClose(t, "60 min x RPE 0", load, 0)
}

func TestChooseDefaultExerciseMostPointsThenNameThenID(t *testing.T) {
	idA := uuid.MustParse("a1111111-1111-4111-8111-111111111111")
	idB := uuid.MustParse("b2222222-2222-4222-8222-222222222222")
	idC := uuid.MustParse("c3333333-3333-4333-8333-333333333333")

	if got := chooseDefaultExercise(nil); got != nil {
		t.Errorf("chooseDefaultExercise(nil) = %v, want nil", got)
	}

	// Most points wins outright.
	got := chooseDefaultExercise([]e1rmCandidate{
		{id: idA, name: "Squat", points: 2},
		{id: idB, name: "Bench Press", points: 5},
	})
	if got == nil || got.id != idB {
		t.Errorf("most-points choice = %v, want Bench Press", got)
	}

	// Equal points fall to the earlier name.
	got = chooseDefaultExercise([]e1rmCandidate{
		{id: idA, name: "Squat", points: 3},
		{id: idB, name: "Bench Press", points: 3},
	})
	if got == nil || got.id != idB {
		t.Errorf("name tie-break choice = %v, want Bench Press", got)
	}

	// Equal points and names fall to the smaller id.
	got = chooseDefaultExercise([]e1rmCandidate{
		{id: idC, name: "Row", points: 1},
		{id: idA, name: "Row", points: 1},
	})
	if got == nil || got.id != idA {
		t.Errorf("id tie-break choice = %v, want %v", got, idA)
	}
}
