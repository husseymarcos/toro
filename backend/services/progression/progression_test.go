package progression_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"app/services/progression"
)

// sharedFixturePath is the case table shared with the iOS port
// (issue #37): the same JSON drives this test and ToroKit's
// ProgressionTests, so a rule change that only lands on one side
// fails the other side's gate. Edit the fixture, not a Go literal.
const sharedFixturePath = "../../../ios/ToroKit/Tests/ToroKitTests/Fixtures/progression-cases.json"

type fixtureSet struct {
	SetType  string   `json:"set_type"`
	WeightKg *float64 `json:"weight_kg"`
	Reps     *int64   `json:"reps"`
	RIR      *float64 `json:"rir"`
}

type fixturePrescription struct {
	RepMin    int64    `json:"rep_min"`
	RepMax    int64    `json:"rep_max"`
	TargetRIR *float64 `json:"target_rir"`
	Equipment string   `json:"equipment"`
}

type fixtureExpected struct {
	WeightKg        *float64 `json:"weight_kg"`
	RepMin          int64    `json:"rep_min"`
	RepMax          int64    `json:"rep_max"`
	TargetRIR       float64  `json:"target_rir"`
	CurrentWeightKg *float64 `json:"current_weight_kg"`
	CurrentReps     *int64   `json:"current_reps"`
	HasHistory      bool     `json:"has_history"`
	Reason          string   `json:"reason"`
}

type fixtureCase struct {
	Name         string              `json:"name"`
	Prescription fixturePrescription `json:"prescription"`
	History      []fixtureSet        `json:"history"`
	Expected     fixtureExpected     `json:"expected"`
}

type suggestionCase struct {
	name         string
	history      []progression.HistorySet
	prescription progression.Prescription
	expected     fixtureExpected
}

func loadSuggestionCases(t *testing.T) []suggestionCase {
	t.Helper()

	data, err := os.ReadFile(sharedFixturePath)
	if err != nil {
		t.Fatalf("read shared progression fixture: %v", err)
	}
	var decoded struct {
		Cases []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode shared progression fixture: %v", err)
	}
	if len(decoded.Cases) == 0 {
		t.Fatal("shared progression fixture has no cases")
	}

	cases := make([]suggestionCase, 0, len(decoded.Cases))
	for _, raw := range decoded.Cases {
		prescription := progression.Prescription{
			RepMin:    raw.Prescription.RepMin,
			RepMax:    raw.Prescription.RepMax,
			Equipment: raw.Prescription.Equipment,
		}
		if raw.Prescription.TargetRIR != nil {
			prescription.TargetRIR = *raw.Prescription.TargetRIR
			prescription.HasTargetRIR = true
		}
		history := make([]progression.HistorySet, 0, len(raw.History))
		for _, set := range raw.History {
			history = append(history, progression.HistorySet{
				SetType:  set.SetType,
				WeightKg: set.WeightKg,
				Reps:     set.Reps,
				RIR:      set.RIR,
			})
		}
		cases = append(cases, suggestionCase{
			name:         raw.Name,
			history:      history,
			prescription: prescription,
			expected:     raw.Expected,
		})
	}

	return cases
}

func floatEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

func intEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

func TestSuggestProgression(t *testing.T) {
	for _, tc := range loadSuggestionCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			got := progression.SuggestProgression(tc.history, tc.prescription)
			want := tc.expected

			if !floatEqual(got.WeightKg, want.WeightKg) {
				t.Errorf("suggested weight = %v, want %v (reason %q)", got.WeightKg, want.WeightKg, got.Reason)
			}
			if got.RepMin != want.RepMin || got.RepMax != want.RepMax {
				t.Errorf("suggested rep range = %d-%d, want %d-%d", got.RepMin, got.RepMax, want.RepMin, want.RepMax)
			}
			if got.TargetRIR != want.TargetRIR {
				t.Errorf("suggested RIR = %v, want %v", got.TargetRIR, want.TargetRIR)
			}
			if !floatEqual(got.CurrentWeightKg, want.CurrentWeightKg) {
				t.Errorf("current weight = %v, want %v", got.CurrentWeightKg, want.CurrentWeightKg)
			}
			if !intEqual(got.CurrentReps, want.CurrentReps) {
				t.Errorf("current reps = %v, want %v", got.CurrentReps, want.CurrentReps)
			}
			if got.HasHistory != want.HasHistory {
				t.Errorf("has history = %v, want %v", got.HasHistory, want.HasHistory)
			}
			if got.Reason != want.Reason {
				t.Errorf("reason = %q, want %q", got.Reason, want.Reason)
			}
		})
	}
}

func TestSuggestProgressionReasonsAreSingleSentences(t *testing.T) {
	for _, tc := range loadSuggestionCases(t) {
		got := progression.SuggestProgression(tc.history, tc.prescription)
		reason := got.Reason
		if reason == "" {
			t.Errorf("%s: empty reason", tc.name)
			continue
		}
		if !strings.HasSuffix(reason, ".") {
			t.Errorf("%s: reason %q does not end with a period", tc.name, reason)
		}
		// Decimal points in loads (62.5) never precede a space;
		// a period-plus-space inside the reason would start a
		// second sentence.
		if strings.Contains(strings.TrimSuffix(reason, "."), ". ") {
			t.Errorf("%s: reason %q is more than one sentence", tc.name, reason)
		}
	}
}
func TestIncrementForDefaultsAndCustom(t *testing.T) {
	cases := []struct {
		name      string
		equipment string
		custom    map[string]float64
		want      float64
	}{
		{name: "barbell", equipment: "barbell", want: 2.5},
		{name: "capitalized barbell", equipment: "Barbell", want: 2.5},
		{name: "dumbbell", equipment: "dumbbell", want: 2},
		{name: "cable", equipment: "cable", want: 5},
		{name: "capitalized cable", equipment: "Cable", want: 5},
		{name: "machine", equipment: "machine", want: 5},
		{name: "smith machine words", equipment: "smith machine", want: 2.5},
		{name: "smith machine snake", equipment: "smith_machine", want: 2.5},
		{name: "ez curl bar source spelling", equipment: "e-z curl bar", want: 2.5},
		{name: "bodyweight", equipment: "bodyweight", want: 0},
		{name: "body only source spelling", equipment: "body only", want: 0},
		{name: "unknown loaded equipment defaults", equipment: "kettlebell", want: 2.5},
		{name: "empty equipment defaults", equipment: "", want: 2.5},
		{name: "custom override wins", equipment: "barbell", custom: map[string]float64{"Barbell": 5}, want: 5},
		{name: "custom zero is ignored", equipment: "barbell", custom: map[string]float64{"barbell": 0}, want: 2.5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := progression.IncrementFor(tc.equipment, tc.custom); got != tc.want {
				t.Errorf("IncrementFor(%q) = %v, want %v", tc.equipment, got, tc.want)
			}
		})
	}
}

func TestParseIncrements(t *testing.T) {
	got := progression.ParseIncrements(`{"barbell":5,"Dumbbell":1}`)
	if len(got) != 2 || got["barbell"] != 5 || got["Dumbbell"] != 1 {
		t.Errorf("ParseIncrements(valid) = %v, want barbell 5 and Dumbbell 1", got)
	}
	if got := progression.ParseIncrements("not json"); got != nil {
		t.Errorf("ParseIncrements(malformed) = %v, want nil", got)
	}
	if got := progression.ParseIncrements(""); got != nil {
		t.Errorf("ParseIncrements(empty) = %v, want nil", got)
	}
	if got := progression.ParseIncrements(`{"barbell":"five"}`); got != nil {
		t.Errorf("ParseIncrements(wrong types) = %v, want nil", got)
	}
}
