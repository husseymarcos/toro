// Package progression computes next-session load and rep targets
// for one exercise (SPEC §3.1 smart auto-progression).
//
// The core is the pure function SuggestProgression: it takes the
// working sets of the most recent performed session plus the
// prescription those sets were performed under, and returns the
// next targets. It touches no database, so the REST endpoint and
// the MCP suggest_progression tool (#50) share exactly one
// decision procedure. The Service in store.go only loads history
// and prescription rows and calls it.
//
// Rules, in precedence order:
//
//  1. RIR adjustment. When the mean actual RIR over the
//     session's working sets deviates from the target RIR by
//     at least 2, the load moves by one equipment increment
//     (up when the sets were too easy, down when too hard).
//     Loading up resets the rep target to the bottom of the
//     range; loading down keeps the range.
//  2. Double progression. When every working set reached the
//     top of the rep range with a logged RIR at or under the
//     target, add one increment and reset the rep target to
//     the bottom of the range.
//  3. Otherwise hold the load and aim one rep above the last
//     reps at the current load, clamped inside the range.
//
// Suggested rep targets are derived from the decision, not
// echoed: RepMin equals RepMax at the aim point, except when
// loading down (range kept) and with no history (full range).
//
// Bodyweight work (no logged load) never suggests a weight: the
// load stays null and progression is expressed in reps only.
// Every decision carries a one-sentence Reason.
package progression

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrNotFound means no exercise exists with the given id.
var ErrNotFound = errors.New("progression: no exercise with that id")

// Defaults applied when the prescription leaves a target unset.
const (
	DefaultRepMin    = 8
	DefaultRepMax    = 12
	DefaultTargetRIR = 2.0
)

// Prescription is the planned targets a history session was
// performed under. Zero rep bounds and HasTargetRIR=false mean
// "unset" and resolve to the defaults above. Equipment is the
// exercise library equipment string (normalized seed vocabulary
// such as "barbell", or mentor spellings such as "Barbell"); it
// selects the load increment.
type Prescription struct {
	RepMin       int64
	RepMax       int64
	TargetRIR    float64
	HasTargetRIR bool
	Equipment    string
}

// HistorySet is one performed set from the most recent session.
// Only working sets with reps count as history; warm-up, drop,
// and partial sets are ignored, and a set with no reps was not
// performed. WeightKg is nil for bodyweight sets and RIR is nil
// when the lifter did not log it.
type HistorySet struct {
	SetType  string
	WeightKg *float64
	Reps     *int64
	RIR      *float64
}

// Suggestion is the computed next-session target for one
// exercise. WeightKg is nil when no load should be suggested
// (bodyweight work or no history). CurrentWeightKg and
// CurrentReps describe the most recent working load and the
// reps achieved at it; both are nil with no history, and
// CurrentReps is nil only in that case.
type Suggestion struct {
	WeightKg        *float64 `json:"weight_kg"`
	RepMin          int64    `json:"rep_min"`
	RepMax          int64    `json:"rep_max"`
	TargetRIR       float64  `json:"target_rir"`
	Reason          string   `json:"reason"`
	CurrentWeightKg *float64 `json:"current_weight_kg"`
	CurrentReps     *int64   `json:"current_reps"`
	HasHistory      bool     `json:"has_history"`
}

// SuggestProgression is the pure progression decision: double
// progression plus RIR adjustment over one session of history.
func SuggestProgression(history []HistorySet, prescription Prescription) Suggestion {
	return suggest(history, prescription, nil)
}

// ParseIncrements parses a JSON object of per-equipment load
// increments in kg, as supplied by the PROGRESSION_INCREMENTS
// environment variable, for example {"barbell":5,"dumbbell":1}.
// Empty or malformed input yields nil, meaning the defaults.
func ParseIncrements(raw string) map[string]float64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	increments := map[string]float64{}
	if err := json.Unmarshal([]byte(raw), &increments); err != nil {
		return nil
	}

	return increments
}

// IncrementFor returns the load increment in kg for one
// equipment value. Custom increments (keyed by any spelling of
// the equipment) override the defaults; a zero or negative
// custom value is ignored. Bodyweight equipment has no load
// increment and returns 0.
func IncrementFor(equipment string, custom map[string]float64) float64 {
	key := normalizeEquipment(equipment)
	if custom != nil {
		for name, increment := range custom {
			if increment > 0 && normalizeEquipment(name) == key {
				return increment
			}
		}
	}
	if key == "bodyweight" {
		return 0
	}
	if increment, ok := defaultIncrements[key]; ok {
		return increment
	}

	return defaultIncrement
}

// defaultIncrement is the fallback step for loaded equipment
// with no specific entry.
const defaultIncrement = 2.5

// defaultIncrements keys are normalized equipment names.
// Smith machines and EZ curl bars are barbell-loaded implements,
// so they share the barbell step.
var defaultIncrements = map[string]float64{
	"barbell":       2.5,
	"dumbbell":      2,
	"cable":         5,
	"machine":       5,
	"smith_machine": 2.5,
	"ez_curl_bar":   2.5,
}

// normalizeEquipment folds the spellings seen across the seed
// library (snake_case), factories and OpenAPI examples
// (capitalized words), and mentor prose (spaces and hyphens)
// onto one vocabulary.
func normalizeEquipment(equipment string) string {
	key := strings.ToLower(strings.TrimSpace(equipment))
	switch key {
	case "body only", "body_only", "bodyweight":
		return "bodyweight"
	case "smith machine":
		return "smith_machine"
	case "e-z curl bar", "ez curl bar":
		return "ez_curl_bar"
	}
	key = strings.ReplaceAll(key, " ", "_")
	key = strings.ReplaceAll(key, "-", "_")

	return key
}

// resolveRange applies the rep-range defaults: an unset lower
// bound defaults independently, an unset upper bound sits four
// reps above the lower bound, and an inverted range collapses
// to a single-rep target at the lower bound.
func resolveRange(prescription Prescription) (repMin, repMax int64) {
	repMin = prescription.RepMin
	if repMin <= 0 {
		repMin = DefaultRepMin
	}
	repMax = prescription.RepMax
	if repMax <= 0 {
		repMax = repMin + 4
	}
	if repMax < repMin {
		repMax = repMin
	}

	return repMin, repMax
}

func resolveTargetRIR(prescription Prescription) float64 {
	if prescription.HasTargetRIR {
		return prescription.TargetRIR
	}

	return DefaultTargetRIR
}

// usableSets keeps working sets with logged reps, in input
// order. An empty set type counts as working so callers that do
// not track set types still feed the rules correctly.
func usableSets(history []HistorySet) []HistorySet {
	sets := make([]HistorySet, 0, len(history))
	for _, set := range history {
		if set.Reps == nil {
			continue
		}
		if set.SetType != "" && set.SetType != "working" {
			continue
		}
		sets = append(sets, set)
	}

	return sets
}

func floatPtr(value float64) *float64 {
	return &value
}

func intPtr(value int64) *int64 {
	return &value
}

// formatKg renders a load or increment without trailing zeros
// (60, 62.5) so reasons read naturally.
func formatKg(value float64) string {
	return fmt.Sprintf("%g", value)
}

// suggest is SuggestProgression with a custom increment table.
func suggest(history []HistorySet, prescription Prescription, custom map[string]float64) Suggestion {
	repMin, repMax := resolveRange(prescription)
	targetRIR := resolveTargetRIR(prescription)
	increment := IncrementFor(prescription.Equipment, custom)

	sets := usableSets(history)
	if len(sets) == 0 {
		return Suggestion{
			RepMin:    repMin,
			RepMax:    repMax,
			TargetRIR: targetRIR,
			Reason: fmt.Sprintf(
				"No working sets logged yet, so start in the %d-%d rep range at a manageable load near RIR %s.",
				repMin, repMax, formatKg(targetRIR)),
		}
	}

	// Weighted bodyweight work (logged load on a bodyweight
	// exercise) still progresses by load at the default step.
	if increment == 0 && hasAnyWeight(sets) {
		increment = defaultIncrement
	}

	// The current load is the heaviest working load; current
	// reps are the last reps achieved at that load.
	loaded := increment > 0
	currentLoad := heaviestLoad(sets, loaded)
	currentReps := repsAtLoad(sets, currentLoad, loaded)

	// RIR adjustment compares the session mean over every
	// working set with a logged RIR against the target.
	avgRIR, hasRIR := meanRIR(sets)

	suggestion := Suggestion{
		RepMin:          repMin,
		RepMax:          repMax,
		TargetRIR:       targetRIR,
		CurrentWeightKg: copyFloat(currentLoad),
		CurrentReps:     intPtr(currentReps),
		HasHistory:      true,
	}

	if hasRIR && avgRIR-targetRIR >= 2 {
		suggestion.WeightKg, suggestion.Reason = loadUp(
			currentLoad, increment, loaded, fmt.Sprintf(
				"Average RIR %s was at least 2 above the target of %s, so add %s kg and reset reps to the bottom of the range.",
				formatKg(avgRIR), formatKg(targetRIR), formatKg(increment)))
		if currentLoad == nil {
			suggestion.Reason = fmt.Sprintf(
				"Average RIR %s was at least 2 above the target of %s, so progress reps toward the top of the range without adding load.",
				formatKg(avgRIR), formatKg(targetRIR))
			suggestion.RepMin, suggestion.RepMax = repMax, repMax
		} else {
			suggestion.RepMin, suggestion.RepMax = repMin, repMin
		}

		return suggestion
	}
	if hasRIR && avgRIR-targetRIR <= -2 {
		if currentLoad != nil {
			next := *currentLoad - increment
			if next < 0 {
				next = 0
			}
			suggestion.WeightKg = floatPtr(next)
			suggestion.Reason = fmt.Sprintf(
				"Average RIR %s was at least 2 below the target of %s, so reduce load by %s kg and stay in the rep range.",
				formatKg(avgRIR), formatKg(targetRIR), formatKg(*currentLoad-next))
		} else {
			suggestion.Reason = fmt.Sprintf(
				"Average RIR %s was at least 2 below the target of %s, so focus on completing the bottom of the rep range.",
				formatKg(avgRIR), formatKg(targetRIR))
			suggestion.RepMin, suggestion.RepMax = repMin, repMin
		}

		return suggestion
	}

	if allAtTop(sets, repMax) && allRIRLoggedAtOrUnder(sets, targetRIR) {
		suggestion.WeightKg, suggestion.Reason = loadUp(
			currentLoad, increment, loaded, fmt.Sprintf(
				"Every working set reached the top of the %d-%d range at or under RIR %s, so add %s kg and reset reps to the bottom of the range.",
				repMin, repMax, formatKg(targetRIR), formatKg(increment)))
		if currentLoad == nil {
			suggestion.Reason = fmt.Sprintf(
				"Every working set reached the top of the %d-%d range at or under RIR %s, so hold at the top of the range until added load is available.",
				repMin, repMax, formatKg(targetRIR))
			suggestion.RepMin, suggestion.RepMax = repMax, repMax
		} else {
			suggestion.RepMin, suggestion.RepMax = repMin, repMin
		}

		return suggestion
	}

	// Build reps: next session aims one rep above the last
	// reps at the current load, clamped inside the range.
	aim := currentReps + 1
	if aim < repMin {
		aim = repMin
	}
	if aim > repMax {
		aim = repMax
	}
	suggestion.RepMin, suggestion.RepMax = aim, aim
	suggestion.WeightKg = copyFloat(currentLoad)
	if allAtTop(sets, repMax) {
		// The ceiling was reached but RIR did not confirm
		// progression (missing or above target on some set).
		if currentLoad == nil {
			suggestion.Reason = fmt.Sprintf(
				"Every working set reached the top of the %d-%d range without confirmed RIR at or under %s on every set, so stay at the ceiling reps without adding load.",
				repMin, repMax, formatKg(targetRIR))
		} else {
			suggestion.Reason = fmt.Sprintf(
				"Every working set reached the top of the %d-%d range without confirmed RIR at or under %s on every set, so hold the load and stay at the ceiling reps.",
				repMin, repMax, formatKg(targetRIR))
		}

		return suggestion
	}
	if currentLoad == nil {
		suggestion.Reason = fmt.Sprintf(
			"Working sets are still short of the top of the %d-%d range, so add reps toward the top of the range at RIR %s.",
			repMin, repMax, formatKg(targetRIR))
	} else {
		suggestion.Reason = fmt.Sprintf(
			"Working sets are still short of the top of the %d-%d range at the target RIR, so hold load and add reps.",
			repMin, repMax)
	}

	return suggestion
}

// loadUp returns the next load and reason for a load increase.
// It is only called with a logged load in the generic path; the
// bodyweight callers replace the reason afterwards.
func loadUp(currentLoad *float64, increment float64, loaded bool, reason string) (*float64, string) {
	if currentLoad == nil || !loaded {
		return nil, reason
	}

	return floatPtr(*currentLoad + increment), reason
}

func hasAnyWeight(sets []HistorySet) bool {
	for _, set := range sets {
		if set.WeightKg != nil {
			return true
		}
	}

	return false
}

func copyFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}

	return floatPtr(*value)
}

// heaviestLoad returns the maximum logged weight, or nil when
// bodyweight work has no load to progress.
func heaviestLoad(sets []HistorySet, loaded bool) *float64 {
	if !loaded {
		return nil
	}
	var heaviest *float64
	for i := range sets {
		if sets[i].WeightKg == nil {
			continue
		}
		if heaviest == nil || *sets[i].WeightKg > *heaviest {
			heaviest = sets[i].WeightKg
		}
	}
	if heaviest == nil {
		return nil
	}

	return floatPtr(*heaviest)
}

// repsAtLoad returns the last reps achieved at the current
// load, or the last set's reps for bodyweight work.
func repsAtLoad(sets []HistorySet, currentLoad *float64, loaded bool) int64 {
	reps := *sets[len(sets)-1].Reps
	if !loaded || currentLoad == nil {
		return reps
	}
	for i := len(sets) - 1; i >= 0; i-- {
		if sets[i].WeightKg != nil && *sets[i].WeightKg == *currentLoad {
			return *sets[i].Reps
		}
	}

	return reps
}

func meanRIR(sets []HistorySet) (float64, bool) {
	sum := 0.0
	count := 0
	for _, set := range sets {
		if set.RIR == nil {
			continue
		}
		sum += *set.RIR
		count++
	}
	if count == 0 {
		return 0, false
	}

	return sum / float64(count), true
}

func allAtTop(sets []HistorySet, repMax int64) bool {
	for _, set := range sets {
		if *set.Reps < repMax {
			return false
		}
	}

	return true
}

// allRIRLoggedAtOrUnder requires every working set to have a
// logged RIR at or under target: an unlogged RIR cannot prove
// the set was pushed hard enough to earn more load.
func allRIRLoggedAtOrUnder(sets []HistorySet, targetRIR float64) bool {
	for _, set := range sets {
		if set.RIR == nil || *set.RIR > targetRIR {
			return false
		}
	}

	return true
}
