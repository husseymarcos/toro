package workouts

import (
	"testing"

	"go.laravel.com/date"

	"app/models"
)

// TestPadelStressSessionRPE is the issue #79 acceptance math: a
// completed padel match contributes session RPE x duration to the
// unified training load model (#62), normalized onto the TSS scale
// exactly like a workout scored by session RPE alone.
func TestPadelStressSessionRPE(t *testing.T) {
	cases := []struct {
		label    string
		match    models.PadelMatch
		wantLoad float64
		want     float64
		wantOK   bool
	}{
		{
			label:    "90 min at RPE 8: load 720, stress 120",
			match:    models.PadelMatch{DurationSec: loadInt(5400), RPE: loadFloat(8)},
			wantLoad: 720, want: 120, wantOK: true,
		},
		{
			label:    "60 min at RPE 6: load 360, stress 60",
			match:    models.PadelMatch{DurationSec: loadInt(3600), RPE: loadFloat(6)},
			wantLoad: 360, want: 60, wantOK: true,
		},
		{
			label:  "no RPE scores nothing",
			match:  models.PadelMatch{DurationSec: loadInt(5400)},
			wantOK: false,
		},
		{
			label:  "no duration scores nothing",
			match:  models.PadelMatch{RPE: loadFloat(8)},
			wantOK: false,
		},
		{
			label:  "zero duration scores nothing",
			match:  models.PadelMatch{DurationSec: loadInt(0), RPE: loadFloat(8)},
			wantOK: false,
		},
	}
	for _, tc := range cases {
		load, ok := padelSessionLoad(tc.match)
		if ok != tc.wantOK {
			t.Errorf("%s: padelSessionLoad ok = %v, want %v (value %v)", tc.label, ok, tc.wantOK, load)
			continue
		}
		if tc.wantOK {
			analyticsClose(t, tc.label+" load", load, tc.wantLoad)
		}

		stress, ok := padelStress(tc.match)
		if ok != tc.wantOK {
			t.Errorf("%s: padelStress ok = %v, want %v (value %v)", tc.label, ok, tc.wantOK, stress)
			continue
		}
		if tc.wantOK {
			analyticsClose(t, tc.label+" stress", stress, tc.want)
		}
	}
}

// TestPadelOnlyHistorySeedsLoad proves a padel-only history drives
// the ATL/CTL/TSB series: one 90-minute RPE-8 match scores 120
// stress on its played date, seeding ATL 120/7 and CTL 120/42,
// then rest days decay both toward zero.
func TestPadelOnlyHistorySeedsLoad(t *testing.T) {
	played := date.Date{Year: 2026, Month: 1, Day: 5}
	match := models.PadelMatch{
		PlayedDate:  played,
		Status:      models.PadelMatchStatusCompleted,
		DurationSec: loadInt(5400),
		RPE:         loadFloat(8),
	}
	stress, ok := padelStress(match)
	if !ok {
		t.Fatal("padelStress = _, false; want scored stress")
	}
	analyticsClose(t, "match stress (90 min x RPE 8 / 6)", stress, 120)

	got := dailyLoadSeries(map[date.Date]float64{played: stress}, played, played.AddDays(2))
	analyticsClose(t, "day 1 ATL", got[0].ATL, 17.142857142857142)
	analyticsClose(t, "day 1 CTL", got[0].CTL, 2.857142857142857)
	analyticsClose(t, "day 1 TSB", got[0].TSB, -14.285714285714286)
	analyticsClose(t, "day 3 ATL after two rest days", got[2].ATL, 12.59475218658892)
	analyticsClose(t, "day 3 CTL after two rest days", got[2].CTL, 2.7227081308713963)
}
