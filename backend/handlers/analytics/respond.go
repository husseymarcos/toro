package analytics

import (
	"go.laravel.com/date"
	"uuid"

	workoutsvc "app/services/workouts"
)

// Response DTOs mirror the AnalyticsSnapshot schema in
// openapi.yaml: series arrays are always present (empty when
// nothing was logged), per-week arrays align to Weeks, and the
// estimated-1RM exercise ids are null when no exercise has
// countable sets in range.

// Response is the AnalyticsSnapshot wire shape served by the
// API and passed to the web Analytics page as an Inertia prop.
type Response struct {
	From               date.Date            `json:"from"`
	To                 date.Date            `json:"to"`
	Weeks              []date.Date          `json:"weeks"`
	WeeklySetsByMuscle []muscleSetsWeekResp `json:"weekly_sets_by_muscle"`
	WeeklyRunningKm    []float64            `json:"weekly_running_km"`
	WeeklyLoad         []weeklyLoadResp     `json:"weekly_load"`
	E1RMExerciseID     *uuid.UUID           `json:"e1rm_exercise_id"`
	E1RMExerciseName   *string              `json:"e1rm_exercise_name"`
	E1RMTrend          []e1rmTrendPointResp `json:"e1rm_trend"`
	Exercises          []exerciseOptionResp `json:"exercises"`
	EasyRunPaceTrend   []easyPacePointResp  `json:"easy_run_pace_trend"`
	DailyTrainingLoad  []dailyLoadResp      `json:"daily_training_load"`
}

type dailyLoadResp struct {
	Date   date.Date `json:"date"`
	Stress float64   `json:"stress"`
	ATL    float64   `json:"atl"`
	CTL    float64   `json:"ctl"`
	TSB    float64   `json:"tsb"`
}

type muscleSetsWeekResp struct {
	Muscle string    `json:"muscle"`
	Sets   []float64 `json:"sets"`
}

type weeklyLoadResp struct {
	Week         date.Date          `json:"week"`
	Total        float64            `json:"total"`
	ByDiscipline map[string]float64 `json:"by_discipline"`
}

type e1rmTrendPointResp struct {
	Date           date.Date `json:"date"`
	WorkoutID      uuid.UUID `json:"workout_id"`
	Estimated1RMKg float64   `json:"estimated_1rm_kg"`
}

type exerciseOptionResp struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type easyPacePointResp struct {
	Date         date.Date `json:"date"`
	WorkoutID    uuid.UUID `json:"workout_id"`
	AvgPaceSecKm float64   `json:"avg_pace_sec_km"`
	DistanceM    *float64  `json:"distance_m"`
}

// DTO maps a service snapshot to its wire shape.
func DTO(snapshot workoutsvc.Analytics) Response {
	setsByMuscle := make([]muscleSetsWeekResp, 0, len(snapshot.WeeklySetsByMuscle))
	for _, series := range snapshot.WeeklySetsByMuscle {
		sets := series.Sets
		if sets == nil {
			sets = []float64{}
		}
		setsByMuscle = append(setsByMuscle, muscleSetsWeekResp{
			Muscle: series.Muscle,
			Sets:   sets,
		})
	}

	runningKm := snapshot.WeeklyRunningKm
	if runningKm == nil {
		runningKm = []float64{}
	}

	loads := make([]weeklyLoadResp, 0, len(snapshot.WeeklyLoad))
	for _, week := range snapshot.WeeklyLoad {
		byDiscipline := week.ByDiscipline
		if byDiscipline == nil {
			byDiscipline = map[string]float64{}
		}
		loads = append(loads, weeklyLoadResp{
			Week:         week.Week,
			Total:        week.Total,
			ByDiscipline: byDiscipline,
		})
	}

	trend := make([]e1rmTrendPointResp, 0, len(snapshot.E1RMTrend))
	for _, point := range snapshot.E1RMTrend {
		trend = append(trend, e1rmTrendPointResp{
			Date:           point.Date,
			WorkoutID:      point.WorkoutID,
			Estimated1RMKg: point.Estimated1RMKg,
		})
	}

	exercises := make([]exerciseOptionResp, 0, len(snapshot.Exercises))
	for _, exercise := range snapshot.Exercises {
		exercises = append(exercises, exerciseOptionResp{
			ID:   exercise.ID,
			Name: exercise.Name,
		})
	}

	easyPace := make([]easyPacePointResp, 0, len(snapshot.EasyRunPaceTrend))
	for _, point := range snapshot.EasyRunPaceTrend {
		easyPace = append(easyPace, easyPacePointResp{
			Date:         point.Date,
			WorkoutID:    point.WorkoutID,
			AvgPaceSecKm: point.AvgPaceSecKm,
			DistanceM:    point.DistanceM,
		})
	}

	dailyLoad := make([]dailyLoadResp, 0, len(snapshot.DailyTrainingLoad))
	for _, day := range snapshot.DailyTrainingLoad {
		dailyLoad = append(dailyLoad, dailyLoadResp{
			Date:   day.Date,
			Stress: day.Stress,
			ATL:    day.ATL,
			CTL:    day.CTL,
			TSB:    day.TSB,
		})
	}

	weeks := snapshot.Weeks
	if weeks == nil {
		weeks = []date.Date{}
	}

	return Response{
		From:               snapshot.From,
		To:                 snapshot.To,
		Weeks:              weeks,
		WeeklySetsByMuscle: setsByMuscle,
		WeeklyRunningKm:    runningKm,
		WeeklyLoad:         loads,
		E1RMExerciseID:     snapshot.E1RMExerciseID,
		E1RMExerciseName:   snapshot.E1RMExerciseName,
		E1RMTrend:          trend,
		Exercises:          exercises,
		EasyRunPaceTrend:   easyPace,
		DailyTrainingLoad:  dailyLoad,
	}
}
