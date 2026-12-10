package workouts

import (
	"time"

	"go.laravel.com/web"
	"uuid"

	"app/services"
	workoutsvc "app/services/workouts"
)

// Summary returns the derived post-workout summary for one workout
// (GET /api/workouts/{id}/summary): muscle-group volume, weighted
// muscle sets, personal records, per-exercise 1RM estimates, and
// ISO-week muscle sets. Computed on read; nothing is stored.
func Summary(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	summary, err := services.From(r).Workouts.Summary(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(summaryDTO(summary))
}

// summaryResponse mirrors openapi.yaml's WorkoutSummary plus the
// issue #32 brief fields (muscle_sets, e1rm, week_muscle_sets).
// Arrays and maps are always present, never null.
type summaryResponse struct {
	WorkoutID         uuid.UUID               `json:"workout_id"`
	Discipline        string                  `json:"discipline"`
	Title             string                  `json:"title"`
	StartedAt         *time.Time              `json:"started_at"`
	EndedAt           *time.Time              `json:"ended_at"`
	DurationSec       *int64                  `json:"duration_sec"`
	TotalVolumeKg     *float64                `json:"total_volume_kg"`
	MuscleGroupVolume []muscleGroupVolumeResp `json:"muscle_group_volume"`
	MuscleSets        map[string]float64      `json:"muscle_sets"`
	PersonalRecords   []personalRecordResp    `json:"personal_records"`
	EstimatedOneRM    []estimatedOneRMResp    `json:"estimated_one_rm"`
	E1RM              map[string]float64      `json:"e1rm"`
	WeekMuscleSets    map[string]float64      `json:"week_muscle_sets"`
	TotalDistanceM    *float64                `json:"total_distance_m"`
	AvgPaceSecKm      *float64                `json:"avg_pace_sec_km"`
}

type muscleGroupVolumeResp struct {
	PrimaryMuscle string  `json:"primary_muscle"`
	VolumeKg      float64 `json:"volume_kg"`
	Sets          int64   `json:"sets"`
}

type personalRecordResp struct {
	ExerciseID   uuid.UUID `json:"exercise_id"`
	ExerciseName string    `json:"exercise_name"`
	Metric       string    `json:"metric"`
	Value        float64   `json:"value"`
	WeightKg     *float64  `json:"weight_kg,omitempty"`
}

type estimatedOneRMResp struct {
	ExerciseID     uuid.UUID `json:"exercise_id"`
	ExerciseName   string    `json:"exercise_name"`
	Estimated1RMKg float64   `json:"estimated_1rm_kg"`
}

func summaryDTO(summary workoutsvc.Summary) summaryResponse {
	volumes := make([]muscleGroupVolumeResp, 0, len(summary.MuscleGroupVolume))
	for _, group := range summary.MuscleGroupVolume {
		volumes = append(volumes, muscleGroupVolumeResp{
			PrimaryMuscle: group.PrimaryMuscle,
			VolumeKg:      group.VolumeKg,
			Sets:          group.Sets,
		})
	}

	records := make([]personalRecordResp, 0, len(summary.PRs))
	for _, pr := range summary.PRs {
		records = append(records, personalRecordResp{
			ExerciseID:   pr.ExerciseID,
			ExerciseName: pr.ExerciseName,
			Metric:       pr.Metric,
			Value:        pr.Value,
			WeightKg:     pr.WeightKg,
		})
	}

	estimates := make([]estimatedOneRMResp, 0, len(summary.EstimatedOneRM))
	for _, estimate := range summary.EstimatedOneRM {
		estimates = append(estimates, estimatedOneRMResp{
			ExerciseID:     estimate.ExerciseID,
			ExerciseName:   estimate.ExerciseName,
			Estimated1RMKg: estimate.Estimated1RMKg,
		})
	}

	e1rm := make(map[string]float64, len(summary.E1RM))
	for exerciseID, value := range summary.E1RM {
		e1rm[exerciseID.String()] = value
	}

	muscleSets := summary.MuscleSets
	if muscleSets == nil {
		muscleSets = map[string]float64{}
	}
	weekSets := summary.WeekMuscleSets
	if weekSets == nil {
		weekSets = map[string]float64{}
	}

	return summaryResponse{
		WorkoutID:         summary.WorkoutID,
		Discipline:        summary.Discipline,
		Title:             summary.Title,
		StartedAt:         summary.StartedAt,
		EndedAt:           summary.EndedAt,
		DurationSec:       summary.DurationSec,
		TotalVolumeKg:     summary.TotalVolumeKg,
		MuscleGroupVolume: volumes,
		MuscleSets:        muscleSets,
		PersonalRecords:   records,
		EstimatedOneRM:    estimates,
		E1RM:              e1rm,
		WeekMuscleSets:    weekSets,
		TotalDistanceM:    summary.TotalDistanceM,
		AvgPaceSecKm:      summary.AvgPaceSecKm,
	}
}
