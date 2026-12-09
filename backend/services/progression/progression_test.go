package progression_test

import (
	"strings"
	"testing"

	"app/services/progression"
)

func fptr(value float64) *float64 { return &value }
func iptr(value int64) *int64     { return &value }

// wset is a working set at a logged load.
func wset(weight float64, reps int64, rir float64) progression.HistorySet {
	return progression.HistorySet{
		SetType:  "working",
		WeightKg: fptr(weight),
		Reps:     iptr(reps),
		RIR:      fptr(rir),
	}
}

// wsetNoRIR is a working set with no logged RIR.
func wsetNoRIR(weight float64, reps int64) progression.HistorySet {
	return progression.HistorySet{
		SetType:  "working",
		WeightKg: fptr(weight),
		Reps:     iptr(reps),
	}
}

// bwset is a bodyweight working set (no logged load).
func bwset(reps int64, rir float64) progression.HistorySet {
	return progression.HistorySet{
		SetType: "working",
		Reps:    iptr(reps),
		RIR:     fptr(rir),
	}
}

func prescription(repMin, repMax int64, targetRIR float64, equipment string) progression.Prescription {
	return progression.Prescription{
		RepMin:       repMin,
		RepMax:       repMax,
		TargetRIR:    targetRIR,
		HasTargetRIR: true,
		Equipment:    equipment,
	}
}

type suggestionCase struct {
	name            string
	history         []progression.HistorySet
	prescription    progression.Prescription
	wantWeight      *float64
	wantRepMin      int64
	wantRepMax      int64
	wantTargetRIR   float64
	wantCurrentW    *float64
	wantCurrentReps *int64
	wantHistory     bool
	reasonContains  string
	reasonExcludes  string
}

var suggestionCases = []suggestionCase{
	{
		name:            "under range builds reps at held load",
		history:         []progression.HistorySet{wset(60, 6, 1), wset(60, 7, 1)},
		prescription:    prescription(6, 8, 1, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      8,
		wantRepMax:      8,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(7),
		wantHistory:     true,
		reasonContains:  "hold load and add reps",
	},
	{
		name:            "at top of range on all sets adds load and resets reps",
		history:         []progression.HistorySet{wset(60, 8, 1), wset(60, 8, 1)},
		prescription:    prescription(6, 8, 1, "barbell"),
		wantWeight:      fptr(62.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "add 2.5 kg and reset reps to the bottom of the range",
	},
	{
		name:            "one set short of the top holds load",
		history:         []progression.HistorySet{wset(60, 8, 1), wset(60, 7, 1)},
		prescription:    prescription(6, 8, 1, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      8,
		wantRepMax:      8,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(7),
		wantHistory:     true,
		reasonContains:  "hold load and add reps",
	},
	{
		name:            "RIR too easy beats top-of-range reason",
		history:         []progression.HistorySet{wset(60, 8, 4), wset(60, 8, 4)},
		prescription:    prescription(6, 8, 2, "barbell"),
		wantWeight:      fptr(62.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "at least 2 above the target of 2",
		reasonExcludes:  "Every working set reached the top",
	},
	{
		name:            "RIR too easy mid-range adds load",
		history:         []progression.HistorySet{wset(60, 6, 5)},
		prescription:    prescription(6, 8, 2, "barbell"),
		wantWeight:      fptr(62.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(6),
		wantHistory:     true,
		reasonContains:  "at least 2 above the target of 2",
	},
	{
		name:            "RIR too hard reduces load and keeps the range",
		history:         []progression.HistorySet{wset(60, 6, 0), wset(60, 6, 0)},
		prescription:    prescription(6, 8, 2, "barbell"),
		wantWeight:      fptr(57.5),
		wantRepMin:      6,
		wantRepMax:      8,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(6),
		wantHistory:     true,
		reasonContains:  "at least 2 below the target of 2",
	},
	{
		name:            "RIR deviation just under two holds load",
		history:         []progression.HistorySet{wset(60, 6, 3.9), wset(60, 6, 3.9)},
		prescription:    prescription(6, 8, 2, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      7,
		wantRepMax:      7,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(6),
		wantHistory:     true,
		reasonContains:  "hold load and add reps",
	},
	{
		name:            "RIR above target blocks load-up at the top",
		history:         []progression.HistorySet{wset(60, 8, 3), wset(60, 8, 3)},
		prescription:    prescription(6, 8, 2, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      8,
		wantRepMax:      8,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "without confirmed RIR at or under 2 on every set, so hold the load and stay at the ceiling reps",
		reasonExcludes:  "still short",
	},
	{
		name:           "no history keeps the prescription range",
		history:        nil,
		prescription:   prescription(6, 8, 1, "barbell"),
		wantWeight:     nil,
		wantRepMin:     6,
		wantRepMax:     8,
		wantTargetRIR:  1,
		wantHistory:    false,
		reasonContains: "No working sets logged yet",
	},
	{
		name:           "no history and no prescription uses defaults",
		history:        nil,
		prescription:   progression.Prescription{Equipment: "barbell"},
		wantWeight:     nil,
		wantRepMin:     8,
		wantRepMax:     12,
		wantTargetRIR:  2,
		wantHistory:    false,
		reasonContains: "No working sets logged yet, so start in the 8-12 rep range",
	},
	{
		name:            "bodyweight under range builds reps",
		history:         []progression.HistorySet{bwset(10, 2), bwset(11, 2)},
		prescription:    prescription(8, 12, 2, "bodyweight"),
		wantWeight:      nil,
		wantRepMin:      12,
		wantRepMax:      12,
		wantTargetRIR:   2,
		wantCurrentW:    nil,
		wantCurrentReps: iptr(11),
		wantHistory:     true,
		reasonContains:  "add reps toward the top of the range at RIR 2",
	},
	{
		name:            "bodyweight at top suggests no load",
		history:         []progression.HistorySet{bwset(12, 2), bwset(12, 2)},
		prescription:    prescription(8, 12, 2, "bodyweight"),
		wantWeight:      nil,
		wantRepMin:      12,
		wantRepMax:      12,
		wantTargetRIR:   2,
		wantCurrentW:    nil,
		wantCurrentReps: iptr(12),
		wantHistory:     true,
		reasonContains:  "hold at the top of the range until added load is available",
	},
	{
		name: "bodyweight at ceiling without RIR stays at ceiling",
		history: []progression.HistorySet{
			{SetType: "working", Reps: iptr(12)},
			{SetType: "working", Reps: iptr(12)},
		},
		prescription:    prescription(8, 12, 2, "bodyweight"),
		wantWeight:      nil,
		wantRepMin:      12,
		wantRepMax:      12,
		wantTargetRIR:   2,
		wantCurrentW:    nil,
		wantCurrentReps: iptr(12),
		wantHistory:     true,
		reasonContains:  "without confirmed RIR at or under 2 on every set, so stay at the ceiling reps without adding load",
		reasonExcludes:  "still short",
	},
	{
		name: "warmup and drop sets do not count as history",
		history: []progression.HistorySet{
			{SetType: "warmup", WeightKg: fptr(100), Reps: iptr(12), RIR: fptr(0)},
			wset(60, 8, 1),
			wset(60, 8, 1),
			{SetType: "drop", WeightKg: fptr(30), Reps: iptr(5), RIR: fptr(0)},
		},
		prescription:    prescription(6, 8, 1, "barbell"),
		wantWeight:      fptr(62.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "add 2.5 kg and reset",
	},
	{
		name:            "dumbbell increment is two kilos",
		history:         []progression.HistorySet{wset(20, 8, 1), wset(20, 8, 1)},
		prescription:    prescription(6, 8, 1, "dumbbell"),
		wantWeight:      fptr(22),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(20),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "add 2 kg and reset",
	},
	{
		name:            "machine increment is five kilos",
		history:         []progression.HistorySet{wset(50, 8, 1), wset(50, 8, 1)},
		prescription:    prescription(6, 8, 1, "machine"),
		wantWeight:      fptr(55),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(50),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "add 5 kg and reset",
	},
	{
		name:            "load-down clamps at zero",
		history:         []progression.HistorySet{wset(2, 6, 0)},
		prescription:    prescription(6, 8, 2, "dumbbell"),
		wantWeight:      fptr(0),
		wantRepMin:      6,
		wantRepMax:      8,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(2),
		wantCurrentReps: iptr(6),
		wantHistory:     true,
		reasonContains:  "so reduce load by 2 kg and stay in the rep range",
	},
	{
		name:            "clamped load-down reports the actual reduction",
		history:         []progression.HistorySet{wset(2, 6, 0)},
		prescription:    prescription(6, 8, 2, "cable"),
		wantWeight:      fptr(0),
		wantRepMin:      6,
		wantRepMax:      8,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(2),
		wantCurrentReps: iptr(6),
		wantHistory:     true,
		reasonContains:  "so reduce load by 2 kg and stay in the rep range",
		reasonExcludes:  "reduce load by 5 kg",
	},
	{
		name:            "unlogged RIR at the top holds load",
		history:         []progression.HistorySet{wsetNoRIR(60, 8), wsetNoRIR(60, 8)},
		prescription:    prescription(6, 8, 1, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      8,
		wantRepMax:      8,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "without confirmed RIR at or under 1 on every set, so hold the load and stay at the ceiling reps",
		reasonExcludes:  "still short",
	},
	{
		name:            "one set without RIR holds load at the top",
		history:         []progression.HistorySet{wset(60, 8, 1), wsetNoRIR(60, 8)},
		prescription:    prescription(6, 8, 1, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      8,
		wantRepMax:      8,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "without confirmed RIR at or under 1 on every set, so hold the load and stay at the ceiling reps",
		reasonExcludes:  "still short",
	},
	{
		name:            "RIR mean spans every working load",
		history:         []progression.HistorySet{wset(60, 8, 4), wset(55, 8, 0)},
		prescription:    prescription(6, 8, 2, "barbell"),
		wantWeight:      fptr(60),
		wantRepMin:      8,
		wantRepMax:      8,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "without confirmed RIR at or under 2 on every set, so hold the load and stay at the ceiling reps",
		reasonExcludes:  "at least 2 above",
	},
	{
		name:            "missing prescription parts use defaults",
		history:         []progression.HistorySet{wset(60, 10, 2)},
		prescription:    progression.Prescription{RepMin: 6, Equipment: "barbell"},
		wantWeight:      fptr(62.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   2,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(10),
		wantHistory:     true,
		reasonContains:  "add 2.5 kg and reset",
	},
	{
		name:            "weighted bodyweight uses the default step",
		history:         []progression.HistorySet{wset(10, 8, 1), wset(10, 8, 1)},
		prescription:    prescription(6, 8, 1, "bodyweight"),
		wantWeight:      fptr(12.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(10),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "add 2.5 kg and reset",
	},
	{
		name:            "capitalized equipment spelling still loads up",
		history:         []progression.HistorySet{wset(60, 8, 1), wset(60, 8, 1)},
		prescription:    prescription(6, 8, 1, "Barbell"),
		wantWeight:      fptr(62.5),
		wantRepMin:      6,
		wantRepMax:      6,
		wantTargetRIR:   1,
		wantCurrentW:    fptr(60),
		wantCurrentReps: iptr(8),
		wantHistory:     true,
		reasonContains:  "add 2.5 kg and reset",
	},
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
	for _, tc := range suggestionCases {
		t.Run(tc.name, func(t *testing.T) {
			got := progression.SuggestProgression(tc.history, tc.prescription)

			if !floatEqual(got.WeightKg, tc.wantWeight) {
				t.Errorf("suggested weight = %v, want %v (reason %q)", got.WeightKg, tc.wantWeight, got.Reason)
			}
			if got.RepMin != tc.wantRepMin || got.RepMax != tc.wantRepMax {
				t.Errorf("suggested rep range = %d-%d, want %d-%d", got.RepMin, got.RepMax, tc.wantRepMin, tc.wantRepMax)
			}
			if got.TargetRIR != tc.wantTargetRIR {
				t.Errorf("suggested RIR = %v, want %v", got.TargetRIR, tc.wantTargetRIR)
			}
			if !floatEqual(got.CurrentWeightKg, tc.wantCurrentW) {
				t.Errorf("current weight = %v, want %v", got.CurrentWeightKg, tc.wantCurrentW)
			}
			if !intEqual(got.CurrentReps, tc.wantCurrentReps) {
				t.Errorf("current reps = %v, want %v", got.CurrentReps, tc.wantCurrentReps)
			}
			if got.HasHistory != tc.wantHistory {
				t.Errorf("has history = %v, want %v", got.HasHistory, tc.wantHistory)
			}
			if !strings.Contains(got.Reason, tc.reasonContains) {
				t.Errorf("reason = %q, want it to contain %q", got.Reason, tc.reasonContains)
			}
			if tc.reasonExcludes != "" && strings.Contains(got.Reason, tc.reasonExcludes) {
				t.Errorf("reason = %q, want it not to contain %q", got.Reason, tc.reasonExcludes)
			}
		})
	}
}

func TestSuggestProgressionReasonsAreSingleSentences(t *testing.T) {
	for _, tc := range suggestionCases {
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
