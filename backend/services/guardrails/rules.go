// The three guardrails rules. Each takes the combined plan+history
// list from Check (plus options) and returns its violations in
// deterministic order. Helpers IsHardRun and IsHeavyLowerBodyLift
// are exported for callers and tests that need the classifications
// on their own.
package guardrails

import (
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/date"
	"uuid"
)

// lowerBodyMuscles is the normalized primary-muscle vocabulary that
// counts as heavy lower-body work. Tags are normalized by
// normalizeMuscle (lowercase, underscores and hyphens become
// spaces), so seeded-library values such as "Lower Back" and custom
// values such as "quads" both land here. "Lower back" is included
// because the seeded deadlift family tags it as the primary muscle.
var lowerBodyMuscles = map[string]bool{
	"quadriceps":      true,
	"quad":            true,
	"quads":           true,
	"hamstrings":      true,
	"hamstring":       true,
	"glutes":          true,
	"glute":           true,
	"gluteus maximus": true,
	"calves":          true,
	"calf":            true,
	"adductors":       true,
	"adductor":        true,
	"abductors":       true,
	"abductor":        true,
	"lower back":      true,
	"lowerback":       true,
	"legs":            true,
	"leg":             true,
	"thighs":          true,
	"thigh":           true,
}

// IsHeavyLowerBodyLift reports whether w is a lift workout holding
// at least one exercise slot whose primary muscle is lower-body.
// Secondary muscles alone do not count.
func IsHeavyLowerBodyLift(w Workout) bool {
	if !equalFold(w.Discipline, "lift") {
		return false
	}
	for _, ex := range w.Exercises {
		if lowerBodyMuscles[normalizeMuscle(ex.PrimaryMuscle)] {
			return true
		}
	}

	return false
}

// IsHardRun reports whether w is a hard run: a run workout with an
// interval step, or a steady step whose fastest target pace beats
// the threshold pace (sec/km; values <= 0 use the default). A pace
// exactly equal to the threshold is not faster, so it is not hard.
// Steps without a pace can only qualify through the interval arm.
func IsHardRun(w Workout, thresholdPaceSecKm int64) bool {
	if !equalFold(w.Discipline, "run") {
		return false
	}
	threshold := thresholdPaceSecKm
	if threshold <= 0 {
		threshold = DefaultThresholdPaceSecKm
	}
	for _, step := range w.Steps {
		switch {
		case equalFold(step.StepType, "interval"):
			return true
		case equalFold(step.StepType, "steady"):
			if pace := fastestPace(step); pace != nil && *pace < threshold {
				return true
			}
		}
	}

	return false
}

func fastestPace(step Step) *int64 {
	if step.PaceMinSecKm != nil {
		return step.PaceMinSecKm
	}

	return step.PaceMaxSecKm
}

func normalizeMuscle(muscle string) string {
	replaced := strings.NewReplacer("_", " ", "-", " ")

	return strings.Join(strings.Fields(strings.ToLower(replaced.Replace(muscle))), " ")
}

// touchedWeeks returns the Monday-weeks the plan touches: the
// week each plan workout is scheduled in, plus the week its
// stored (history) version was scheduled in when it moves.
func touchedWeeks(plan Plan, history []Workout) map[date.Date]bool {
	historyByID := make(map[uuid.UUID]Workout, len(history))
	for _, w := range history {
		historyByID[w.ID] = w
	}

	weeks := map[date.Date]bool{}
	for _, w := range plan.Workouts {
		if w.ScheduledDate != nil {
			weeks[weekMonday(*w.ScheduledDate)] = true
		}
		if old, ok := historyByID[w.ID]; ok && old.ScheduledDate != nil {
			weeks[weekMonday(*old.ScheduledDate)] = true
		}
	}

	return weeks
}

// checkRamp flags each week whose running kilometres rise more
// than the configured cap over the immediately preceding week,
// when the plan touches either week (see the package doc).
func checkRamp(workouts []Workout, affectedWeeks map[date.Date]bool, opts Options) []Violation {
	type weekLoad struct {
		km  float64
		ids []uuid.UUID
	}
	weeks := map[date.Date]*weekLoad{}
	for _, w := range workouts {
		if w.ScheduledDate == nil || !equalFold(w.Discipline, "run") {
			continue
		}
		km := DistanceKm(w)
		if km <= 0 {
			continue
		}
		monday := weekMonday(*w.ScheduledDate)
		load := weeks[monday]
		if load == nil {
			load = &weekLoad{}
			weeks[monday] = load
		}
		load.km += km
		load.ids = append(load.ids, w.ID)
	}

	mondays := make([]date.Date, 0, len(weeks))
	for monday := range weeks {
		mondays = append(mondays, monday)
	}
	slices.SortFunc(mondays, func(a, b date.Date) int {
		switch {
		case a.Before(b):
			return -1
		case b.Before(a):
			return 1
		}

		return 0
	})

	cap := opts.maxRampPercent()
	var violations []Violation
	for _, monday := range mondays {
		current := weeks[monday]
		previous := weeks[monday.AddDays(-7)]
		if previous == nil || previous.km <= 0 {
			continue
		}
		if !affectedWeeks[monday] && !affectedWeeks[monday.AddDays(-7)] {
			continue
		}
		rise := (current.km - previous.km) / previous.km * 100
		if rise > cap+1e-6 {
			ids := slices.Clone(current.ids)
			sortIDs(ids)
			violations = append(violations, Violation{
				Rule:     RuleWeeklyRamp,
				Severity: SeverityError,
				Message: fmt.Sprintf(
					"Weekly running distance rose %.1f%% (%.1f km to %.1f km), above the %.1f%% ramp limit for the week of %s.",
					rise, previous.km, current.km, cap, monday.String()),
				WorkoutIDs: ids,
			})
		}
	}

	return violations
}

// checkLowerBodyHardRun warns once per lift/run pair scheduled on
// the same or consecutive days, when the plan contains at least
// one side of the pair (a stored warning pair should not re-warn
// on unrelated writes).
func checkLowerBodyHardRun(workouts []Workout, planIDs map[uuid.UUID]bool, opts Options) []Violation {
	var lifts, runs []Workout
	for _, w := range workouts {
		if w.ScheduledDate == nil || w.ID == (uuid.UUID{}) {
			continue
		}
		if IsHeavyLowerBodyLift(w) {
			lifts = append(lifts, w)
		}
		if IsHardRun(w, opts.thresholdPaceSecKm()) {
			runs = append(runs, w)
		}
	}

	var violations []Violation
	for _, lift := range lifts {
		for _, run := range runs {
			if lift.ID == run.ID {
				continue
			}
			if !planIDs[lift.ID] && !planIDs[run.ID] {
				continue
			}
			gap := lift.ScheduledDate.DaysUntil(*run.ScheduledDate)
			if gap < 0 {
				gap = -gap
			}
			if gap > 1 {
				continue
			}
			violations = append(violations, Violation{
				Rule:     RuleLowerBodyHardRun,
				Severity: SeverityWarning,
				Message: fmt.Sprintf(
					"Heavy lower-body lift on %s and hard run on %s fall on the same or consecutive days.",
					lift.ScheduledDate.String(), run.ScheduledDate.String()),
				WorkoutIDs: []uuid.UUID{lift.ID, run.ID},
			})
		}
	}

	return violations
}

// checkDeload flags blocks spanning at least the minimum weeks
// with no deload week, or with more consecutive non-deload weeks
// than the cadence period allows (period 6 means at most 5 in a
// row, so deloads land at least every 6th week). A week is a
// deload when its volume is at most the configured ratio of the
// previous week's volume and the previous week had volume. The
// span is the block's declared dates when both are set and at
// least one block workout falls inside them; otherwise it is the
// first-to-last workout weeks.
func checkDeload(plan Plan, workouts []Workout, opts Options) []Violation {
	if plan.Block == nil {
		return nil
	}
	var blockWorkouts []Workout
	for _, w := range workouts {
		if w.BlockID != nil && *w.BlockID == plan.Block.ID && w.ScheduledDate != nil {
			blockWorkouts = append(blockWorkouts, w)
		}
	}
	if len(blockWorkouts) == 0 {
		return nil
	}

	var first, last date.Date
	for i, w := range blockWorkouts {
		monday := weekMonday(*w.ScheduledDate)
		if i == 0 || monday.Before(first) {
			first = monday
		}
		if i == 0 || last.Before(monday) {
			last = monday
		}
	}
	if plan.Block.StartDate != nil && plan.Block.EndDate != nil {
		startMonday := weekMonday(*plan.Block.StartDate)
		endMonday := weekMonday(*plan.Block.EndDate)
		if !endMonday.Before(startMonday) {
			for _, w := range blockWorkouts {
				// Qualification compares actual scheduled dates
				// to the inclusive declared dates, not Monday
				// buckets: a workout on the Monday before a
				// Wednesday start date is outside the block.
				if !w.ScheduledDate.Before(*plan.Block.StartDate) &&
					!plan.Block.EndDate.Before(*w.ScheduledDate) {
					first, last = startMonday, endMonday

					break
				}
			}
		}
	}

	volumes := map[date.Date]float64{}
	for _, w := range blockWorkouts {
		monday := weekMonday(*w.ScheduledDate)
		if monday.Before(first) || last.Before(monday) {
			continue
		}
		volumes[monday] += weeklyVolume(w)
	}

	weekCount := first.DaysUntil(last)/7 + 1
	if weekCount < opts.deloadMinBlockWeeks() {
		return nil
	}

	ratio := opts.deloadVolumeRatio()
	maxGap := opts.deloadMaxGapWeeks()
	anyDeload := false
	run := 0
	overdue := false
	for i := 0; i < weekCount; i++ {
		monday := first.AddDays(7 * i)
		isDeload := false
		if i > 0 {
			previous := volumes[first.AddDays(7*(i-1))]
			if previous > 1e-9 && volumes[monday] <= ratio*previous+1e-9 {
				isDeload = true
			}
		}
		if isDeload {
			anyDeload = true
			run = 0
		} else {
			run++
			if run > maxGap-1 {
				overdue = true
			}
		}
	}

	if anyDeload && !overdue {
		return nil
	}

	ids := make([]uuid.UUID, 0, len(blockWorkouts))
	for _, w := range blockWorkouts {
		ids = append(ids, w.ID)
	}
	sortIDs(ids)

	return []Violation{{
		Rule:     RuleDeloadCadence,
		Severity: SeverityError,
		Message: fmt.Sprintf(
			"Training block spans %d weeks without a deload week at least every %d weeks.",
			weekCount, maxGap),
		WorkoutIDs: ids,
	}}
}

// weeklyVolume is one workout's contribution to a deload week's
// volume: planned endurance distance (km) plus planned lift sets
// (target sets, falling back to the slot's set count).
func weeklyVolume(w Workout) float64 {
	volume := DistanceKm(w)
	for _, ex := range w.Exercises {
		if ex.TargetSets != nil {
			if *ex.TargetSets > 0 {
				volume += float64(*ex.TargetSets)
			}
		} else if ex.SetCount > 0 {
			volume += float64(ex.SetCount)
		}
	}

	return volume
}

func sortIDs(ids []uuid.UUID) {
	slices.SortFunc(ids, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})
}
