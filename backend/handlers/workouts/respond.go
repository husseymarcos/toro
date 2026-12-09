package workouts

import (
	"time"

	"go.laravel.com/date"
	"uuid"

	"app/models"
)

// Response DTOs mirror the OpenAPI schemas exactly: nested arrays
// are always present (empty when the workout has no such children),
// and relationship objects the contract does not define (the
// training block, the shoe, telemetry) never leak into responses.

type workoutResponse struct {
	ID               uuid.UUID          `json:"id"`
	BlockID          *uuid.UUID         `json:"block_id"`
	Discipline       string             `json:"discipline"`
	Title            string             `json:"title"`
	ScheduledDate    *date.Date         `json:"scheduled_date"`
	Status           string             `json:"status"`
	StartedAt        *time.Time         `json:"started_at"`
	EndedAt          *time.Time         `json:"ended_at"`
	DurationSec      *int64             `json:"duration_sec"`
	RPE              *float64           `json:"rpe"`
	Notes            *string            `json:"notes"`
	ExternalSource   *string            `json:"external_source"`
	ExternalID       *string            `json:"external_id"`
	ShoeID           *uuid.UUID         `json:"shoe_id"`
	WorkoutExercises []exerciseResponse `json:"workout_exercises"`
	EnduranceSteps   []stepResponse     `json:"endurance_steps"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	DeletedAt        *time.Time         `json:"deleted_at"`
	ClientUpdatedAt  time.Time          `json:"client_updated_at"`
}

type exerciseResponse struct {
	ID              uuid.UUID     `json:"id"`
	WorkoutID       uuid.UUID     `json:"workout_id"`
	ExerciseID      uuid.UUID     `json:"exercise_id"`
	OrderIndex      int64         `json:"order_index"`
	SupersetGroup   *string       `json:"superset_group"`
	TargetSets      *int64        `json:"target_sets"`
	TargetRepMin    *int64        `json:"target_rep_min"`
	TargetRepMax    *int64        `json:"target_rep_max"`
	TargetRIR       *float64      `json:"target_rir"`
	RestSec         *int64        `json:"rest_sec"`
	WorkoutSets     []setResponse `json:"workout_sets"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
	DeletedAt       *time.Time    `json:"deleted_at"`
	ClientUpdatedAt time.Time     `json:"client_updated_at"`
}

type setResponse struct {
	ID                uuid.UUID  `json:"id"`
	WorkoutExerciseID uuid.UUID  `json:"workout_exercise_id"`
	SetIndex          int64      `json:"set_index"`
	SetType           string     `json:"set_type"`
	WeightKg          *float64   `json:"weight_kg"`
	Reps              *int64     `json:"reps"`
	RIR               *float64   `json:"rir"`
	CompletedAt       *time.Time `json:"completed_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	DeletedAt         *time.Time `json:"deleted_at"`
	ClientUpdatedAt   time.Time  `json:"client_updated_at"`
}

type stepResponse struct {
	ID              uuid.UUID  `json:"id"`
	WorkoutID       uuid.UUID  `json:"workout_id"`
	StepIndex       int64      `json:"step_index"`
	StepType        string     `json:"step_type"`
	TargetType      string     `json:"target_type"`
	TargetValue     float64    `json:"target_value"`
	PaceMinSecKm    *int64     `json:"pace_min_sec_km"`
	PaceMaxSecKm    *int64     `json:"pace_max_sec_km"`
	HRZone          *string    `json:"hr_zone"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func workoutDTO(row models.Workout) workoutResponse {
	exercises := make([]exerciseResponse, 0, len(row.WorkoutExercises))
	for _, ex := range row.WorkoutExercises {
		exercises = append(exercises, exerciseDTO(ex))
	}
	steps := make([]stepResponse, 0, len(row.Steps))
	for _, step := range row.Steps {
		steps = append(steps, stepDTO(step))
	}

	return workoutResponse{
		ID:               row.ID,
		BlockID:          row.BlockID,
		Discipline:       row.Discipline,
		Title:            row.Title,
		ScheduledDate:    row.ScheduledDate,
		Status:           row.Status,
		StartedAt:        row.StartedAt,
		EndedAt:          row.EndedAt,
		DurationSec:      row.DurationSec,
		RPE:              row.RPE,
		Notes:            row.Notes,
		ExternalSource:   row.ExternalSource,
		ExternalID:       row.ExternalID,
		ShoeID:           row.ShoeID,
		WorkoutExercises: exercises,
		EnduranceSteps:   steps,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
		DeletedAt:        row.DeletedAt,
		ClientUpdatedAt:  row.ClientUpdatedAt,
	}
}

func workoutListDTO(rows []models.Workout) []workoutResponse {
	out := make([]workoutResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, workoutDTO(row))
	}

	return out
}

func exerciseDTO(row models.WorkoutExercise) exerciseResponse {
	sets := make([]setResponse, 0, len(row.WorkoutSets))
	for _, set := range row.WorkoutSets {
		sets = append(sets, setDTO(set))
	}

	return exerciseResponse{
		ID:              row.ID,
		WorkoutID:       row.WorkoutID,
		ExerciseID:      row.ExerciseID,
		OrderIndex:      row.OrderIndex,
		SupersetGroup:   row.SupersetGroup,
		TargetSets:      row.TargetSets,
		TargetRepMin:    row.TargetRepMin,
		TargetRepMax:    row.TargetRepMax,
		TargetRIR:       row.TargetRIR,
		RestSec:         row.RestSec,
		WorkoutSets:     sets,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func exerciseListDTO(rows []models.WorkoutExercise) []exerciseResponse {
	out := make([]exerciseResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, exerciseDTO(row))
	}

	return out
}

func setDTO(row models.WorkoutSet) setResponse {
	return setResponse{
		ID:                row.ID,
		WorkoutExerciseID: row.WorkoutExerciseID,
		SetIndex:          row.SetIndex,
		SetType:           row.SetType,
		WeightKg:          row.WeightKg,
		Reps:              row.Reps,
		RIR:               row.RIR,
		CompletedAt:       row.CompletedAt,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
		DeletedAt:         row.DeletedAt,
		ClientUpdatedAt:   row.ClientUpdatedAt,
	}
}

func setListDTO(rows []models.WorkoutSet) []setResponse {
	out := make([]setResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, setDTO(row))
	}

	return out
}

func stepDTO(row models.EnduranceStep) stepResponse {
	return stepResponse{
		ID:              row.ID,
		WorkoutID:       row.WorkoutID,
		StepIndex:       row.StepIndex,
		StepType:        row.StepType,
		TargetType:      row.TargetType,
		TargetValue:     row.TargetValue,
		PaceMinSecKm:    row.PaceMinSecKm,
		PaceMaxSecKm:    row.PaceMaxSecKm,
		HRZone:          row.HRZone,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func stepListDTO(rows []models.EnduranceStep) []stepResponse {
	out := make([]stepResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, stepDTO(row))
	}

	return out
}
