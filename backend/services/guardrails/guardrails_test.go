package guardrails_test

import (
	"testing"

	"go.laravel.com/date"
	"uuid"

	"app/services/guardrails"
)

func mustDate(t *testing.T, s string) *date.Date {
	t.Helper()
	parsed, err := date.Parse(s)
	if err != nil {
		t.Fatalf("parse date %q: %v", s, err)
	}

	return &parsed
}

func mustID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatalf("parse uuid %q: %v", s, err)
	}

	return id
}

// Deterministic workout IDs. The last byte varies per row.
func wid(t *testing.T, n int) uuid.UUID {
	t.Helper()

	return mustID(t, "00000000-0000-4000-8000-0000000000"+string(rune('0'+n/10))+string(rune('0'+n%10)))
}

func int64p(v int64) *int64 { return &v }

// runKm builds a run workout with one distance-target step.
func runKm(t *testing.T, id uuid.UUID, scheduled string, km float64, blockID *uuid.UUID) guardrails.Workout {
	t.Helper()

	return guardrails.Workout{
		ID:            id,
		BlockID:       blockID,
		Discipline:    "run",
		ScheduledDate: mustDate(t, scheduled),
		Steps: []guardrails.Step{{
			StepType:     "steady",
			TargetType:   "distance",
			TargetValue:  km * 1000,
			PaceMinSecKm: int64p(400),
			PaceMaxSecKm: int64p(420),
		}},
	}
}

func liftLowerBody(t *testing.T, id uuid.UUID, scheduled string, blockID *uuid.UUID) guardrails.Workout {
	t.Helper()

	return guardrails.Workout{
		ID:            id,
		BlockID:       blockID,
		Discipline:    "lift",
		ScheduledDate: mustDate(t, scheduled),
		Exercises: []guardrails.Exercise{{
			PrimaryMuscle: "Quadriceps",
			TargetSets:    int64p(16),
		}},
	}
}

// Mondays: 2026-01-05, 01-12, 01-19, 01-26, 02-02, 02-09, 02-16,
// 02-23, 03-02, 03-09.

func TestWeekMonday(t *testing.T) {
	// Checked indirectly through ramp behavior below; here the
	// exported classifications get their boundary tables.
	cases := []struct {
		name string
		run  guardrails.Workout
		thr  int64
		want bool
	}{
		{"interval without pace is hard", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "interval", TargetType: "time", TargetValue: 60}},
		}, 0, true},
		{"steady faster than threshold is hard", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "steady", PaceMinSecKm: int64p(359)}},
		}, 360, true},
		{"steady at threshold is not hard", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "steady", PaceMinSecKm: int64p(360)}},
		}, 360, false},
		{"steady slower than threshold is not hard", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "steady", PaceMinSecKm: int64p(400)}},
		}, 360, false},
		{"steady without pace is not hard", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "steady"}},
		}, 360, false},
		{"custom threshold applies", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "steady", PaceMinSecKm: int64p(330)}},
		}, 320, false},
		{"warmup faster pace does not count", guardrails.Workout{
			Discipline: "run",
			Steps:      []guardrails.Step{{StepType: "warmup", PaceMinSecKm: int64p(300)}},
		}, 360, false},
		{"interval on a lift is not a hard run", guardrails.Workout{
			Discipline: "lift",
			Steps:      []guardrails.Step{{StepType: "interval"}},
		}, 360, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := guardrails.IsHardRun(tc.run, tc.thr); got != tc.want {
				t.Errorf("IsHardRun = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsHeavyLowerBodyLift(t *testing.T) {
	cases := []struct {
		name    string
		primary string
		want    bool
	}{
		{"quadriceps", "Quadriceps", true},
		{"seeded lower back deadlift primary", "Lower Back", true},
		{"custom quads synonym", "quads", true},
		{"snake_case lower_back", "lower_back", true},
		{"hamstrings", "Hamstrings", true},
		{"chest is upper body", "Chest", false},
		{"shoulders is upper body", "Shoulders", false},
		{"empty primary", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := guardrails.Workout{
				Discipline: "lift",
				Exercises:  []guardrails.Exercise{{PrimaryMuscle: tc.primary}},
			}
			if got := guardrails.IsHeavyLowerBodyLift(w); got != tc.want {
				t.Errorf("IsHeavyLowerBodyLift(%q) = %v, want %v", tc.primary, got, tc.want)
			}
		})
	}

	t.Run("secondary muscles alone do not count", func(t *testing.T) {
		w := guardrails.Workout{
			Discipline: "lift",
			Exercises: []guardrails.Exercise{{
				PrimaryMuscle:    "Shoulders",
				SecondaryMuscles: []string{"Quadriceps"},
			}},
		}
		if guardrails.IsHeavyLowerBodyLift(w) {
			t.Errorf("secondary-only lower-body = true, want false")
		}
	})

	t.Run("run discipline never counts", func(t *testing.T) {
		w := guardrails.Workout{
			Discipline: "run",
			Exercises:  []guardrails.Exercise{{PrimaryMuscle: "Quadriceps"}},
		}
		if guardrails.IsHeavyLowerBodyLift(w) {
			t.Errorf("run discipline = true, want false")
		}
	})
}

func rampViolations(t *testing.T, plan guardrails.Plan, history []guardrails.Workout, opts guardrails.Options) []guardrails.Violation {
	t.Helper()

	var out []guardrails.Violation
	for _, v := range guardrails.Check(plan, history, opts) {
		if v.Rule == guardrails.RuleWeeklyRamp {
			out = append(out, v)
		}
	}

	return out
}

func TestCheckRamp(t *testing.T) {
	prev := runKm(t, wid(t, 1), "2026-01-05", 10, nil) // Monday week 1

	cases := []struct {
		name    string
		history []guardrails.Workout
		plan    guardrails.Workout
		opts    guardrails.Options
		want    int
	}{
		{"exactly 10 percent rise passes", []guardrails.Workout{prev},
			runKm(t, wid(t, 2), "2026-01-12", 11, nil), guardrails.Options{}, 0},
		{"11 percent rise fails at default cap", []guardrails.Workout{prev},
			runKm(t, wid(t, 2), "2026-01-12", 11.1, nil), guardrails.Options{}, 1},
		{"14 percent rise passes with cap configured to 15", []guardrails.Workout{prev},
			runKm(t, wid(t, 2), "2026-01-12", 11.4, nil),
			guardrails.Options{MaxRampPercent: 15}, 0},
		{"16 percent rise fails even when 20 requested", []guardrails.Workout{prev},
			runKm(t, wid(t, 2), "2026-01-12", 11.6, nil),
			guardrails.Options{MaxRampPercent: 20}, 1},
		{"decrease passes", []guardrails.Workout{prev},
			runKm(t, wid(t, 2), "2026-01-12", 5, nil), guardrails.Options{}, 0},
		{"no previous week passes", nil,
			runKm(t, wid(t, 2), "2026-01-12", 50, nil), guardrails.Options{}, 0},
		{"skipped week breaks the comparison", []guardrails.Workout{prev},
			runKm(t, wid(t, 2), "2026-01-19", 20, nil), guardrails.Options{}, 0},
		{"multiple runs in a week sum together", []guardrails.Workout{
			runKm(t, wid(t, 1), "2026-01-05", 5, nil),
			runKm(t, wid(t, 3), "2026-01-07", 5, nil),
		}, runKm(t, wid(t, 2), "2026-01-12", 11.1, nil), guardrails.Options{}, 1},
		{"sunday and monday fall in different weeks", []guardrails.Workout{
			runKm(t, wid(t, 1), "2026-01-11", 10, nil), // Sunday of week 1.
		}, runKm(t, wid(t, 2), "2026-01-12", 11.1, nil), guardrails.Options{}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rampViolations(t, guardrails.Plan{Workouts: []guardrails.Workout{tc.plan}}, tc.history, tc.opts)
			if len(got) != tc.want {
				t.Fatalf("ramp violations = %d (%v), want %d", len(got), got, tc.want)
			}
			if tc.want == 1 {
				v := got[0]
				if v.Severity != guardrails.SeverityError {
					t.Errorf("severity = %q, want error", v.Severity)
				}
				if len(v.WorkoutIDs) != 1 || v.WorkoutIDs[0] != tc.plan.ID {
					t.Errorf("workout_ids = %v, want plan workout %s", v.WorkoutIDs, tc.plan.ID)
				}
				if v.Message == "" {
					t.Errorf("message is empty")
				}
			}
		})
	}

	t.Run("time-target runs do not count as kilometres", func(t *testing.T) {
		timeRun := prev
		timeRun.Steps = []guardrails.Step{{StepType: "steady", TargetType: "time", TargetValue: 3600}}
		got := rampViolations(t,
			guardrails.Plan{Workouts: []guardrails.Workout{runKm(t, wid(t, 2), "2026-01-12", 30, nil)}},
			[]guardrails.Workout{timeRun}, guardrails.Options{})
		if len(got) != 0 {
			t.Errorf("ramp violations = %v, want none (previous week has no distance)", got)
		}
	})

	t.Run("untouched history spike is not re-reported", func(t *testing.T) {
		// Weeks 1-2 already contain a +100% spike (accepted earlier,
		// e.g. with an override). A compliant week-3 write (+5%)
		// must pass: the violating week is not one the plan touches.
		history := []guardrails.Workout{
			runKm(t, wid(t, 1), "2026-01-05", 10, nil),
			runKm(t, wid(t, 2), "2026-01-12", 20, nil),
		}
		got := rampViolations(t,
			guardrails.Plan{Workouts: []guardrails.Workout{runKm(t, wid(t, 3), "2026-01-19", 21, nil)}},
			history, guardrails.Options{})
		if len(got) != 0 {
			t.Errorf("ramp violations = %v, want none for untouched history spike", got)
		}
	})

	t.Run("editing the baseline week reports the spike it creates", func(t *testing.T) {
		// The plan rewrites week 1 down to 5 km; the stored week-2
		// 20 km is now +300% over its preceding (plan-touched)
		// week, so the violation is reported against week 2.
		history := []guardrails.Workout{
			runKm(t, wid(t, 1), "2026-01-05", 10, nil),
			runKm(t, wid(t, 2), "2026-01-12", 20, nil),
		}
		got := rampViolations(t,
			guardrails.Plan{Workouts: []guardrails.Workout{runKm(t, wid(t, 1), "2026-01-05", 5, nil)}},
			history, guardrails.Options{})
		if len(got) != 1 {
			t.Fatalf("ramp violations = %v, want 1", got)
		}
		if len(got[0].WorkoutIDs) != 1 || got[0].WorkoutIDs[0] != wid(t, 2) {
			t.Errorf("workout_ids = %v, want week-2 workout", got[0].WorkoutIDs)
		}
	})

	t.Run("editing a run away from distance reports the spike it creates", func(t *testing.T) {
		// Week 1 has two 5 km runs; the plan turns one into a
		// time-only session, leaving 5 km. Week 2's stored 11 km
		// is now +120%. Neither remaining distance contributor is
		// in the plan, but the edited workout's week is touched
		// in both its old and new states, so it must be caught.
		runA := runKm(t, wid(t, 1), "2026-01-05", 5, nil)
		history := []guardrails.Workout{
			runA,
			runKm(t, wid(t, 2), "2026-01-05", 5, nil),
			runKm(t, wid(t, 3), "2026-01-12", 11, nil),
		}
		edited := runA
		edited.Steps = []guardrails.Step{{
			StepType:     "steady",
			TargetType:   "time",
			TargetValue:  1800,
			PaceMinSecKm: int64p(400),
		}}
		got := rampViolations(t,
			guardrails.Plan{Workouts: []guardrails.Workout{edited}},
			history, guardrails.Options{})
		if len(got) != 1 {
			t.Fatalf("ramp violations = %v, want 1", got)
		}
		if len(got[0].WorkoutIDs) != 1 || got[0].WorkoutIDs[0] != wid(t, 3) {
			t.Errorf("workout_ids = %v, want week-2 workout", got[0].WorkoutIDs)
		}
	})

	t.Run("plan version wins over history for the same workout", func(t *testing.T) {
		// History holds the same workout at 20 km (a spike over the
		// prior week); the plan rewrites it down to 10.5 km, which
		// is within the cap over 10 km, so no violation remains.
		prior := runKm(t, wid(t, 1), "2026-01-05", 10, nil)
		historyVersion := runKm(t, wid(t, 2), "2026-01-12", 20, nil)
		planVersion := runKm(t, wid(t, 2), "2026-01-12", 10.5, nil)
		got := rampViolations(t,
			guardrails.Plan{Workouts: []guardrails.Workout{planVersion}},
			[]guardrails.Workout{prior, historyVersion}, guardrails.Options{})
		if len(got) != 0 {
			t.Errorf("ramp violations = %v, want none after plan rewrite", got)
		}
	})
}

func TestCheckLowerBodyHardRun(t *testing.T) {
	hardRun := func(id uuid.UUID, scheduled string) guardrails.Workout {
		return guardrails.Workout{
			ID:            id,
			Discipline:    "run",
			ScheduledDate: mustDate(t, scheduled),
			Steps: []guardrails.Step{{
				StepType:    "interval",
				TargetType:  "distance",
				TargetValue: 1000,
			}},
		}
	}

	cases := []struct {
		name string
		lift guardrails.Workout
		run  guardrails.Workout
		want int
	}{
		{"same day warns", liftLowerBody(t, wid(t, 1), "2026-01-05", nil),
			hardRun(wid(t, 2), "2026-01-05"), 1},
		{"next day warns", liftLowerBody(t, wid(t, 1), "2026-01-05", nil),
			hardRun(wid(t, 2), "2026-01-06"), 1},
		{"run day before lift warns", liftLowerBody(t, wid(t, 1), "2026-01-06", nil),
			hardRun(wid(t, 2), "2026-01-05"), 1},
		{"two days apart is fine", liftLowerBody(t, wid(t, 1), "2026-01-05", nil),
			hardRun(wid(t, 2), "2026-01-07"), 0},
		{"upper-body lift is fine", guardrails.Workout{
			ID:            wid(t, 1),
			Discipline:    "lift",
			ScheduledDate: mustDate(t, "2026-01-05"),
			Exercises:     []guardrails.Exercise{{PrimaryMuscle: "Chest"}},
		}, hardRun(wid(t, 2), "2026-01-05"), 0},
		{"easy run is fine", liftLowerBody(t, wid(t, 1), "2026-01-05", nil),
			runKm(t, wid(t, 2), "2026-01-05", 8, nil), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := guardrails.Check(
				guardrails.Plan{Workouts: []guardrails.Workout{tc.run}},
				[]guardrails.Workout{tc.lift}, guardrails.Options{})
			var warnings []guardrails.Violation
			for _, v := range got {
				if v.Rule == guardrails.RuleLowerBodyHardRun {
					warnings = append(warnings, v)
				}
			}
			if len(warnings) != tc.want {
				t.Fatalf("warnings = %v, want %d", warnings, tc.want)
			}
			if tc.want == 1 {
				if warnings[0].Severity != guardrails.SeverityWarning {
					t.Errorf("severity = %q, want warning", warnings[0].Severity)
				}
				if len(warnings[0].WorkoutIDs) != 2 {
					t.Errorf("workout_ids = %v, want lift and run ids", warnings[0].WorkoutIDs)
				}
			}
		})
	}
}

func deloadViolations(t *testing.T, plan guardrails.Plan, history []guardrails.Workout) []guardrails.Violation {
	t.Helper()

	var out []guardrails.Violation
	for _, v := range guardrails.Check(plan, history, guardrails.Options{}) {
		if v.Rule == guardrails.RuleDeloadCadence {
			out = append(out, v)
		}
	}

	return out
}

// blockRuns builds one run per listed Monday with the given
// kilometre volumes, all in the block. IDs increment from startID.
func blockRuns(t *testing.T, blockID *uuid.UUID, startID int, mondays []string, kms []float64) []guardrails.Workout {
	t.Helper()

	out := make([]guardrails.Workout, 0, len(mondays))
	for i, monday := range mondays {
		out = append(out, runKm(t, wid(t, startID+i), monday, kms[i], blockID))
	}

	return out
}

func TestCheckDeload(t *testing.T) {
	blockID := wid(t, 90)
	block := &guardrails.Block{ID: blockID}
	w1, w2, w3, w4 := "2026-01-05", "2026-01-12", "2026-01-19", "2026-01-26"
	w5, w6, w7, w8 := "2026-02-02", "2026-02-09", "2026-02-16", "2026-02-23"
	w9, w10 := "2026-03-02", "2026-03-09"

	cases := []struct {
		name    string
		plan    guardrails.Plan
		history []guardrails.Workout
		want    int
	}{
		{"three week block needs no deload yet", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3}, []float64{10, 10, 10})}, nil, 0},
		{"four week block without a deload fails", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3, w4}, []float64{10, 10, 10, 10})}, nil, 1},
		{"deload at exactly 60 percent of prior week passes", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3, w4}, []float64{10, 10, 10, 6})}, nil, 0},
		{"61 percent week is not a deload", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3, w4}, []float64{10, 10, 10, 6.1})}, nil, 1},
		{"empty week counts as a deload", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w4}, []float64{10, 10, 10})}, nil, 0},
		{"eight weeks with a week-4 deload passes", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1,
				[]string{w1, w2, w3, w4, w5, w6, w7, w8},
				[]float64{10, 10, 10, 5, 10, 10, 10, 10})}, nil, 0},
		{"ten weeks with only an early deload fails", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1,
				[]string{w1, w2, w3, w4, w5, w6, w7, w8, w9, w10},
				[]float64{10, 5, 10, 10, 10, 10, 10, 10, 10, 10})}, nil, 1},
		{"deloads six weeks apart pass", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1,
				[]string{w1, w2, w3, w4, w5, w6, w7, w8},
				[]float64{10, 5, 10, 10, 10, 10, 10, 5})}, nil, 0},
		{"deloads seven weeks apart fail", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1,
				[]string{w1, w2, w3, w4, w5, w6, w7, w8, w9},
				[]float64{10, 5, 10, 10, 10, 10, 10, 10, 5})}, nil, 1},
		{"no block in plan skips the rule", guardrails.Plan{
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3, w4}, []float64{10, 10, 10, 10})}, nil, 0},
		{"block with no workouts is not flagged", guardrails.Plan{Block: block}, nil, 0},
		{"workouts outside the block do not count", guardrails.Plan{Block: block,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2}, []float64{10, 10})},
			blockRuns(t, nil, 10, []string{w3, w4}, []float64{10, 10}), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deloadViolations(t, tc.plan, tc.history)
			if len(got) != tc.want {
				t.Fatalf("deload violations = %v, want %d", got, tc.want)
			}
			if tc.want == 1 && got[0].Severity != guardrails.SeverityError {
				t.Errorf("severity = %q, want error", got[0].Severity)
			}
		})
	}

	t.Run("declared dates drive the span when workouts fall inside them", func(t *testing.T) {
		// Declared 4-week block (Jan 5-29) with workouts only in
		// weeks 2-4 at full volume: declared volumes are
		// [0, 10, 10, 10] with no deload, so it fails even though
		// the workout span alone is only 3 weeks.
		declared := &guardrails.Block{
			ID:        blockID,
			StartDate: mustDate(t, "2026-01-05"),
			EndDate:   mustDate(t, "2026-01-29"),
		}
		plan := guardrails.Plan{Block: declared,
			Workouts: blockRuns(t, &blockID, 1, []string{w2, w3, w4}, []float64{10, 10, 10})}
		if got := deloadViolations(t, plan, nil); len(got) != 1 {
			t.Errorf("deload violations = %v, want 1 for declared 4-week span", got)
		}
	})

	t.Run("declared empty tail weeks count as reduced volume", func(t *testing.T) {
		// Declared 6-week block with workouts in weeks 1-3 only:
		// week 4 is empty (zero <= 60% of week 3), a deload.
		declared := &guardrails.Block{
			ID:        blockID,
			StartDate: mustDate(t, "2026-01-05"),
			EndDate:   mustDate(t, "2026-02-15"),
		}
		plan := guardrails.Plan{Block: declared,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3}, []float64{10, 10, 10})}
		if got := deloadViolations(t, plan, nil); len(got) != 0 {
			t.Errorf("deload violations = %v, want none (empty week 4 is the deload)", got)
		}
	})

	t.Run("declared dates disjoint from workouts fall back to workout span", func(t *testing.T) {
		declared := &guardrails.Block{
			ID:        blockID,
			StartDate: mustDate(t, "2026-12-07"),
			EndDate:   mustDate(t, "2027-02-01"),
		}
		plan := guardrails.Plan{Block: declared,
			Workouts: blockRuns(t, &blockID, 1, []string{w1, w2, w3}, []float64{10, 10, 10})}
		if got := deloadViolations(t, plan, nil); len(got) != 0 {
			t.Errorf("deload violations = %v, want none (3-week workout span)", got)
		}
	})

	t.Run("lift-only block deloads on planned sets", func(t *testing.T) {
		lift := func(id uuid.UUID, scheduled string, sets int64) guardrails.Workout {
			w := liftLowerBody(t, id, scheduled, &blockID)
			w.Exercises[0].TargetSets = int64p(sets)

			return w
		}
		plan := guardrails.Plan{Block: block, Workouts: []guardrails.Workout{
			lift(wid(t, 1), w1, 16), lift(wid(t, 2), w2, 16),
			lift(wid(t, 3), w3, 16), lift(wid(t, 4), w4, 8),
		}}
		if got := deloadViolations(t, plan, nil); len(got) != 0 {
			t.Errorf("deload violations = %v, want none (week 4 at 50 percent)", got)
		}
	})
}

func TestCheckOverrideReason(t *testing.T) {
	spike := guardrails.Plan{Workouts: []guardrails.Workout{
		runKm(t, wid(t, 2), "2026-01-12", 15, nil),
	}}
	history := []guardrails.Workout{runKm(t, wid(t, 1), "2026-01-05", 10, nil)}

	t.Run("errors block without an override", func(t *testing.T) {
		got := guardrails.Check(spike, history, guardrails.Options{})
		if !guardrails.HasErrors(got) {
			t.Fatalf("violations = %v, want a ramp error", got)
		}
	})

	t.Run("explicit override reason suppresses errors", func(t *testing.T) {
		got := guardrails.Check(spike, history, guardrails.Options{
			OverrideReason: "race week, planned peak",
		})
		if guardrails.HasErrors(got) {
			t.Errorf("violations = %v, want no errors with override", got)
		}
	})

	t.Run("whitespace-only override does not suppress", func(t *testing.T) {
		got := guardrails.Check(spike, history, guardrails.Options{
			OverrideReason: "   ",
		})
		if !guardrails.HasErrors(got) {
			t.Errorf("violations = %v, want error kept for blank override", got)
		}
	})

	t.Run("warnings pass through even with an override", func(t *testing.T) {
		plan := guardrails.Plan{Workouts: []guardrails.Workout{
			runKm(t, wid(t, 2), "2026-01-12", 15, nil),
			{
				ID:            wid(t, 3),
				Discipline:    "run",
				ScheduledDate: mustDate(t, "2026-01-05"),
				Steps: []guardrails.Step{{
					StepType:    "interval",
					TargetType:  "time",
					TargetValue: 60,
				}},
			},
		}}
		hist := append(append([]guardrails.Workout{}, history...),
			liftLowerBody(t, wid(t, 4), "2026-01-05", nil))
		got := guardrails.Check(plan, hist, guardrails.Options{
			OverrideReason: "race week",
		})
		if guardrails.HasErrors(got) {
			t.Fatalf("violations = %v, want no errors after override", got)
		}
		var warnings int
		for _, v := range got {
			if v.Severity == guardrails.SeverityWarning {
				warnings++
			}
		}
		if warnings != 1 {
			t.Errorf("warnings = %d (%v), want 1", warnings, got)
		}
	})
}
