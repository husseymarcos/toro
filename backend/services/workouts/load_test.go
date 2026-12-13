package workouts

import (
	"testing"
	"time"

	"go.laravel.com/date"

	"app/models"
)

func loadFloat(v float64) *float64 { return &v }
func loadInt(v int64) *int64       { return &v }

func TestWorkoutStressPriority(t *testing.T) {
	pace300 := &models.EnduranceTelemetry{AvgPaceSecKm: loadFloat(300)}
	started := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	ended := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)

	cases := []struct {
		label     string
		workout   models.Workout
		telemetry *models.EnduranceTelemetry
		threshold int64
		want      float64
		wantOK    bool
	}{
		{
			label: "recorded bike TSS wins over pace and RPE decoys",
			workout: models.Workout{
				Discipline: models.DisciplineBike, DurationSec: loadInt(3600),
				RPE: loadFloat(8), BikeTSS: loadFloat(142.5),
			},
			telemetry: pace300, threshold: 360, want: 142.5, wantOK: true,
		},
		{
			label: "recorded TSS also scores a brick",
			workout: models.Workout{
				Discipline: models.DisciplineBrick, DurationSec: loadInt(3600), BikeTSS: loadFloat(90),
			},
			want: 90, wantOK: true,
		},
		{
			label: "bike_tss on a lift is ignored for the RPE fallback",
			workout: models.Workout{
				Discipline: models.DisciplineLift, DurationSec: loadInt(3600),
				RPE: loadFloat(8), BikeTSS: loadFloat(100),
			},
			want: 80, wantOK: true,
		},
		{
			label: "pace TSS: 1h at 300 sec/km against 360 threshold",
			workout: models.Workout{
				Discipline: models.DisciplineRun, DurationSec: loadInt(3600), RPE: loadFloat(5),
			},
			telemetry: pace300, threshold: 360, want: 144, wantOK: true,
		},
		{
			label: "pace TSS falls back to the default threshold pace",
			workout: models.Workout{
				Discipline: models.DisciplineRun, DurationSec: loadInt(3600),
			},
			telemetry: pace300, threshold: 0, want: 144, wantOK: true,
		},
		{
			label: "pace TSS scales with duration: 30 min at threshold pace",
			workout: models.Workout{
				Discipline: models.DisciplineRun, DurationSec: loadInt(1800),
			},
			telemetry: &models.EnduranceTelemetry{AvgPaceSecKm: loadFloat(360)},
			threshold: 360, want: 50, wantOK: true,
		},
		{
			label: "normalized session RPE: 60 min x RPE 8 / 6",
			workout: models.Workout{
				Discipline: models.DisciplineLift, DurationSec: loadInt(3600), RPE: loadFloat(8),
			},
			want: 80, wantOK: true,
		},
		{
			label: "session RPE duration falls back to timestamps: 90 min x RPE 7 / 6",
			workout: models.Workout{
				Discipline: models.DisciplineLift, StartedAt: &started, EndedAt: &ended, RPE: loadFloat(7),
			},
			want: 105, wantOK: true,
		},
		{
			label:   "no RPE and no pace or TSS scores nothing",
			workout: models.Workout{Discipline: models.DisciplineLift, DurationSec: loadInt(3600)},
			wantOK:  false,
		},
		{
			label:     "pace without a duration scores nothing",
			workout:   models.Workout{Discipline: models.DisciplineRun},
			telemetry: pace300, threshold: 360, wantOK: false,
		},
		{
			label: "recorded zero TSS is a scored zero, not a fallback",
			workout: models.Workout{
				Discipline: models.DisciplineBike, DurationSec: loadInt(3600),
				RPE: loadFloat(8), BikeTSS: loadFloat(0),
			},
			want: 0, wantOK: true,
		},
	}
	for _, tc := range cases {
		got, ok := workoutStress(tc.workout, tc.telemetry, tc.threshold)
		if ok != tc.wantOK {
			t.Errorf("%s: workoutStress ok = %v, want %v (value %v)", tc.label, ok, tc.wantOK, got)
			continue
		}
		if tc.wantOK {
			analyticsClose(t, tc.label, got, tc.want)
		}
	}
}

// TestDailyLoadSeriesHandComputedFixture folds a week of daily
// stresses through ATL += (stress-ATL)/7 and CTL +=
// (stress-CTL)/42 starting from zero. Hand derivation:
//
//	day 1 (80):  ATL 80/7 = 11.428571428571429
//	             CTL 80/42 = 1.9047619047619047
//	             TSB -9.523809523809524
//	day 2 (0):   ATL 11.428571428571429 x 6/7 = 9.795918367346939
//	             CTL 1.9047619047619047 x 41/42 = 1.8594104308390023
//	             TSB -7.936507936507937
//	day 3 (100): ATL 9.795918367346939 + (100-9.795918367346939)/7
//	             = 22.682215743440235, CTL 4.196091134866645
//	day 4 (144): ATL 40.01332778009163, CTL 7.524755631655535
//	day 5 (0):   ATL 34.2971380972214, CTL 7.345594783282784
//	day 6 (105): ATL 44.39754694047548, CTL 9.670699669395098
//	day 7 (0):   ATL 38.05504023469327, CTL 9.440444915361882
func TestDailyLoadSeriesHandComputedFixture(t *testing.T) {
	start := date.Date{Year: 2026, Month: 1, Day: 5}
	stressByDay := map[date.Date]float64{
		start:            80,
		start.AddDays(2): 100,
		start.AddDays(3): 144,
		start.AddDays(5): 105,
	}

	want := []DailyLoad{
		{Date: start, Stress: 80, ATL: 11.428571428571429, CTL: 1.9047619047619047, TSB: -9.523809523809524},
		{Date: start.AddDays(1), Stress: 0, ATL: 9.795918367346939, CTL: 1.8594104308390023, TSB: -7.936507936507937},
		{Date: start.AddDays(2), Stress: 100, ATL: 22.682215743440235, CTL: 4.196091134866645, TSB: -18.486124608573586},
		{Date: start.AddDays(3), Stress: 144, ATL: 40.01332778009163, CTL: 7.524755631655535, TSB: -32.48857214843609},
		{Date: start.AddDays(4), Stress: 0, ATL: 34.2971380972214, CTL: 7.345594783282784, TSB: -26.95154331393861},
		{Date: start.AddDays(5), Stress: 105, ATL: 44.39754694047548, CTL: 9.670699669395098, TSB: -34.72684727108038},
		{Date: start.AddDays(6), Stress: 0, ATL: 38.05504023469327, CTL: 9.440444915361882, TSB: -28.61459531933139},
	}

	got := dailyLoadSeries(stressByDay, start, start.AddDays(6))
	if len(got) != len(want) {
		t.Fatalf("dailyLoadSeries = %d days, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Date != want[i].Date {
			t.Errorf("day %d date = %v, want %v", i, got[i].Date, want[i].Date)
		}
		analyticsClose(t, "stress", got[i].Stress, want[i].Stress)
		analyticsClose(t, "ATL", got[i].ATL, want[i].ATL)
		analyticsClose(t, "CTL", got[i].CTL, want[i].CTL)
		analyticsClose(t, "TSB", got[i].TSB, want[i].TSB)
	}
}

// TestDailyLoadLiftOnlyHistory proves a lift-only history scores
// load with no endurance data at all: two lifts through the
// session-RPE fallback, then rest-day decay toward zero form
// deficit. One 80-stress lift seeds ATL 80/7 and CTL 80/42; each
// rest day multiplies ATL by 6/7 and CTL by 41/42.
func TestDailyLoadLiftOnlyHistory(t *testing.T) {
	start := date.Date{Year: 2026, Month: 1, Day: 5}
	lift := models.Workout{
		Discipline: models.DisciplineLift, DurationSec: loadInt(3600), RPE: loadFloat(8),
	}
	stress, ok := workoutStress(lift, nil, 360)
	if !ok {
		t.Fatal("lift-only workoutStress = _, false; want scored stress")
	}
	analyticsClose(t, "lift stress (60 min x RPE 8 / 6)", stress, 80)

	got := dailyLoadSeries(map[date.Date]float64{start: stress}, start, start.AddDays(2))
	analyticsClose(t, "day 1 ATL", got[0].ATL, 11.428571428571429)
	analyticsClose(t, "day 1 CTL", got[0].CTL, 1.9047619047619047)
	analyticsClose(t, "day 3 ATL after two rest days", got[2].ATL, 8.396501457725947)
	analyticsClose(t, "day 3 CTL after two rest days", got[2].CTL, 1.815138753914264)
	analyticsClose(t, "day 3 TSB", got[2].TSB, -6.581362703811683)
	if !(got[2].TSB > got[0].TSB && got[2].TSB < 0) {
		t.Errorf("rest-day TSB = %v after %v, want decay toward zero from below", got[2].TSB, got[0].TSB)
	}
}

func TestDailyLoadSeriesEmptyHistoryStaysZero(t *testing.T) {
	start := date.Date{Year: 2026, Month: 1, Day: 5}
	got := dailyLoadSeries(map[date.Date]float64{}, start, start.AddDays(2))
	if len(got) != 3 {
		t.Fatalf("dailyLoadSeries empty = %d days, want 3", len(got))
	}
	for _, day := range got {
		if day.Stress != 0 || day.ATL != 0 || day.CTL != 0 || day.TSB != 0 {
			t.Errorf("empty-history day = %+v, want all zeros", day)
		}
	}
	if reversed := dailyLoadSeries(nil, start.AddDays(2), start); len(reversed) != 0 {
		t.Errorf("dailyLoadSeries reversed range = %d days, want 0", len(reversed))
	}
}
