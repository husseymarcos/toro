// Package exercises holds the REST handlers for the exercise
// library. The progression handler is a derived read: it stays
// thin, calls the shared progression service, and renders the
// OpenAPI ProgressionSuggestion shape.
package exercises

import (
	"go.laravel.com/web"
	"uuid"

	"app/services"
	"app/services/progression"
)

// Progression returns the computed next-session targets for
// one exercise (double progression with RIR targets, SPEC
// §3.1). Computed on read; nothing is stored. A missing
// exercise is a 404 in the contract error shape.
func Progression(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	result, err := services.From(r).Progression.ForExercise(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(toProgressionDTO(result))
}

// progressionDTO is the OpenAPI ProgressionSuggestion body.
type progressionDTO struct {
	ExerciseID        uuid.UUID `json:"exercise_id"`
	ExerciseName      string    `json:"exercise_name"`
	CurrentWeightKg   *float64  `json:"current_weight_kg"`
	CurrentReps       *int64    `json:"current_reps"`
	SuggestedWeightKg *float64  `json:"suggested_weight_kg"`
	SuggestedRepMin   int64     `json:"suggested_rep_min"`
	SuggestedRepMax   int64     `json:"suggested_rep_max"`
	SuggestedRIR      float64   `json:"suggested_rir"`
	Rationale         string    `json:"rationale"`
}

func toProgressionDTO(result progression.Result) progressionDTO {
	suggestion := result.Suggestion

	return progressionDTO{
		ExerciseID:        result.ExerciseID,
		ExerciseName:      result.ExerciseName,
		CurrentWeightKg:   suggestion.CurrentWeightKg,
		CurrentReps:       suggestion.CurrentReps,
		SuggestedWeightKg: suggestion.WeightKg,
		SuggestedRepMin:   suggestion.RepMin,
		SuggestedRepMax:   suggestion.RepMax,
		SuggestedRIR:      suggestion.TargetRIR,
		Rationale:         suggestion.Reason,
	}
}
