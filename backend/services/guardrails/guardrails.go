// Package guardrails is the pure coaching-guardrails service shared
// by the REST plan endpoints today and the MCP write tools later
// (issue #50). Check is deterministic and side-effect free: it takes
// a proposed plan, the existing history, and options, and returns
// the violations the plan would introduce. It performs no database
// access and reads no clock; load.go holds the database-facing
// helpers that turn stored rows into the DTOs defined here.
//
// Rules (SPEC.md section 3.5):
//
//   - Weekly running ramp (error): planned running kilometres for a
//     week may rise at most MaxRampPercent (default 10, hard ceiling
//     15) over the immediately preceding week. Only distance-target
//     steps on run workouts count toward a week's kilometres, and a
//     week is compared only when the preceding week also has runs.
//     A ramp violation is reported only when the violating week or
//     its preceding week is touched by the plan — where touched
//     means a plan workout sits in that week in either its stored
//     (history) or proposed state. Tracking both states matters:
//     editing a run down to a time-only session removes its
//     kilometres from the totals, and the spike that creates in
//     the following week must still be caught. Scoping to touched
//     weeks also means a spike already overridden (or predating
//     the plan) does not block every later write forever.
//   - Heavy lower-body lift plus hard run (warning): a lift workout
//     with a lower-body primary-muscle exercise on the same or an
//     adjacent day as a hard run. A hard run is any run workout with
//     an interval step, or a steady step whose fastest target pace
//     is faster than the configured threshold pace. Warnings never
//     block a write.
//   - Deload cadence (error): a training block spanning at least
//     4 weeks must contain a deload week (volume at most 60% of the
//     previous week) at least every 6 weeks — at most 5 consecutive
//     weeks without one. Weeks are calendar weeks starting on
//     Monday. When the block declares start and end dates and its
//     workouts fall inside them, the declared span drives the
//     cadence (weeks with no workouts have zero volume and count
//     as reduced); otherwise the span runs from the first to the
//     last week holding block workouts. A block with no workouts
//     yet is not flagged. Volume is planned endurance distance
//     (km, all disciplines) plus planned lift sets.
//
// Error-severity violations block a write unless the caller passes
// a non-empty Options.OverrideReason; Check then drops errors from
// its result (warnings always pass through). Callers that need the
// blocking set for an error response use Errors on a Check result
// computed without an override, or read Error.Violations from the
// services, which compute that way.
package guardrails

import (
	"slices"
	"strings"

	"go.laravel.com/date"
	"uuid"
)

// Severity values for Violation.Severity.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Rule identifiers for Violation.Rule.
const (
	RuleWeeklyRamp       = "weekly_running_ramp"
	RuleLowerBodyHardRun = "lower_body_hard_run"
	RuleDeloadCadence    = "deload_cadence"
)

// Defaults and the hard ceiling for the configurable ramp cap: the
// cap is configurable up to 15%; anything higher is clamped to 15.
const (
	DefaultMaxRampPercent      = 10.0
	MaxRampCeilingPercent      = 15.0
	DefaultThresholdPaceSecKm  = 360
	DefaultDeloadMaxGapWeeks   = 6
	DefaultDeloadMinBlockWeeks = 4
	DefaultDeloadVolumeRatio   = 0.6
)

// Violation is one guardrails finding against a proposed plan.
type Violation struct {
	Rule       string      `json:"rule"`
	Severity   string      `json:"severity"`
	Message    string      `json:"message"`
	WorkoutIDs []uuid.UUID `json:"workout_ids"`
}

// Error reports that a plan produced error-severity violations. The
// workout and training-block services return it before writing so
// handlers render it as the 422 guardrail_violation response.
type Error struct {
	Violations []Violation
}

func (e *Error) Error() string {
	return "guardrails: plan violates coaching guardrails"
}

// Options configures Check. Zero fields take the defaults above.
type Options struct {
	// MaxRampPercent caps week-over-week running growth. Values
	// above MaxRampCeilingPercent are clamped to the ceiling.
	MaxRampPercent float64
	// ThresholdPaceSecKm is the pace (sec/km) a steady step must
	// beat to count as hard. Interval steps are always hard.
	ThresholdPaceSecKm int64
	// OverrideReason, when non-empty after trimming, suppresses
	// error-severity violations: the write is allowed through.
	OverrideReason string
	// DeloadMaxGapWeeks is the longest run of weeks without a
	// deload week a block may span after its last deload.
	DeloadMaxGapWeeks int
	// DeloadMinBlockWeeks is the shortest block span (in weeks)
	// the deload rule applies to.
	DeloadMinBlockWeeks int
	// DeloadVolumeRatio is the fraction of the previous week's
	// volume at or below which a week counts as a deload.
	DeloadVolumeRatio float64
}

// DefaultOptions returns the documented defaults.
func DefaultOptions() Options {
	return Options{
		MaxRampPercent:      DefaultMaxRampPercent,
		ThresholdPaceSecKm:  DefaultThresholdPaceSecKm,
		DeloadMaxGapWeeks:   DefaultDeloadMaxGapWeeks,
		DeloadMinBlockWeeks: DefaultDeloadMinBlockWeeks,
		DeloadVolumeRatio:   DefaultDeloadVolumeRatio,
	}
}

func (o Options) maxRampPercent() float64 {
	if o.MaxRampPercent <= 0 {
		return DefaultMaxRampPercent
	}
	if o.MaxRampPercent > MaxRampCeilingPercent {
		return MaxRampCeilingPercent
	}

	return o.MaxRampPercent
}

func (o Options) thresholdPaceSecKm() int64 {
	if o.ThresholdPaceSecKm <= 0 {
		return DefaultThresholdPaceSecKm
	}

	return o.ThresholdPaceSecKm
}

func (o Options) deloadMaxGapWeeks() int {
	if o.DeloadMaxGapWeeks <= 0 {
		return DefaultDeloadMaxGapWeeks
	}

	return o.DeloadMaxGapWeeks
}

func (o Options) deloadMinBlockWeeks() int {
	if o.DeloadMinBlockWeeks <= 0 {
		return DefaultDeloadMinBlockWeeks
	}

	return o.DeloadMinBlockWeeks
}

func (o Options) deloadVolumeRatio() float64 {
	if o.DeloadVolumeRatio <= 0 {
		return DefaultDeloadVolumeRatio
	}

	return o.DeloadVolumeRatio
}

// Block identifies the training block a plan belongs to. The deload
// rule needs it to select the block's workouts from the combined
// plan and history; StartDate and EndDate are carried for callers
// and future rules but do not affect the cadence math, which spans
// the weeks that actually hold block workouts.
type Block struct {
	ID        uuid.UUID
	StartDate *date.Date
	EndDate   *date.Date
}

// Plan is the proposed state Check evaluates: the block it belongs
// to (when the write is block-scoped) and the workouts being
// written. Plan workouts win over history rows with the same ID.
type Plan struct {
	Block    *Block
	Workouts []Workout
}

// Workout is a planned or completed session reduced to the fields
// the rules read. IDs must be set; rows sharing an ID across plan
// and history are the same workout (the plan version wins).
type Workout struct {
	ID            uuid.UUID
	BlockID       *uuid.UUID
	Discipline    string
	ScheduledDate *date.Date
	Steps         []Step
	Exercises     []Exercise
}

// Step is one endurance step reduced to its guardrail inputs. ID
// is the stored step's ID (zero for proposed steps without one);
// the rules ignore it, but overlay helpers use it to replace a
// stored step inside a candidate workout.
type Step struct {
	ID           uuid.UUID
	StepType     string
	TargetType   string
	TargetValue  float64
	PaceMinSecKm *int64
	PaceMaxSecKm *int64
}

// Exercise is one lift slot reduced to its muscle tags and planned
// volume. SetCount is the number of sets under the slot, used as
// the planned-volume fallback when TargetSets is nil. SlotID is
// the workout-exercise row ID (zero when unknown); the rules
// ignore it, but overlay helpers use it to replace a stored slot.
type Exercise struct {
	SlotID           uuid.UUID
	PrimaryMuscle    string
	SecondaryMuscles []string
	TargetSets       *int64
	SetCount         int
}

// Check evaluates plan against history and returns every violation
// in deterministic order: ramp violations by week, then same-day
// warnings, then the deload finding. With a non-empty
// opts.OverrideReason, error-severity violations are dropped.
func Check(plan Plan, history []Workout, opts Options) []Violation {
	combined := combine(plan, history)

	planIDs := make(map[uuid.UUID]bool, len(plan.Workouts))
	for _, w := range plan.Workouts {
		planIDs[w.ID] = true
	}
	affectedWeeks := touchedWeeks(plan, history)

	var violations []Violation
	violations = append(violations, checkRamp(combined, affectedWeeks, opts)...)
	violations = append(violations, checkLowerBodyHardRun(combined, planIDs, opts)...)
	violations = append(violations, checkDeload(plan, combined, opts)...)

	if strings.TrimSpace(opts.OverrideReason) != "" {
		violations = filterSeverity(violations, SeverityWarning)
	}

	return violations
}

// Errors returns the error-severity subset of violations.
func Errors(violations []Violation) []Violation {
	return filterSeverity(violations, SeverityError)
}

// HasErrors reports whether violations contains an error.
func HasErrors(violations []Violation) bool {
	return len(Errors(violations)) > 0
}

func filterSeverity(violations []Violation, severity string) []Violation {
	out := make([]Violation, 0, len(violations))
	for _, v := range violations {
		if v.Severity == severity {
			out = append(out, v)
		}
	}

	return out
}

// combine merges history and plan workouts by ID (plan wins) and
// sorts the result by scheduled date, then ID, so every rule sees
// a deterministic order regardless of caller ordering.
func combine(plan Plan, history []Workout) []Workout {
	byID := map[uuid.UUID]Workout{}
	for _, w := range history {
		byID[w.ID] = w
	}
	for _, w := range plan.Workouts {
		byID[w.ID] = w
	}

	out := make([]Workout, 0, len(byID))
	for _, w := range byID {
		out = append(out, w)
	}
	sortWorkouts(out)

	return out
}

func sortWorkouts(workouts []Workout) {
	slices.SortFunc(workouts, func(a, b Workout) int {
		switch {
		case a.ScheduledDate == nil && b.ScheduledDate == nil:
			// Fall through to the ID tiebreak.
		case a.ScheduledDate == nil:
			return 1
		case b.ScheduledDate == nil:
			return -1
		case a.ScheduledDate.Before(*b.ScheduledDate):
			return -1
		case b.ScheduledDate.Before(*a.ScheduledDate):
			return 1
		}

		return strings.Compare(a.ID.String(), b.ID.String())
	})
}

// weekMonday returns the Monday of the calendar week (Monday to
// Sunday) containing d.
func weekMonday(d date.Date) date.Date {
	offset := (int(d.Weekday()) + 6) % 7

	return d.AddDays(-offset)
}

// DistanceKm sums a workout's distance-target steps in kilometres.
func DistanceKm(w Workout) float64 {
	var metres float64
	for _, step := range w.Steps {
		if equalFold(step.TargetType, "distance") && step.TargetValue > 0 {
			metres += step.TargetValue
		}
	}

	return metres / 1000
}

func equalFold(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), b)
}
