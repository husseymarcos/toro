package workouts

import (
	"fmt"

	"go.laravel.com/date"
	"uuid"

	workoutsvc "app/services/workouts"
)

// Conversion from validated forms to service inputs. UUID and date
// parsing failures collect into the returned fields map; the
// validation rules have already checked formats, so these are a
// safety net with the same messages handlers use elsewhere.

func parseUUID(raw, field string, fields map[string][]string) uuid.UUID {
	id, err := uuid.Parse(raw)
	if err != nil {
		fields[field] = []string{"The " + field + " field must be a valid UUID."}
	}

	return id
}

func parseOptionalUUID(raw *string, field string, fields map[string][]string) *uuid.UUID {
	if raw == nil {
		return nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		fields[field] = []string{"The " + field + " field must be a valid UUID."}

		return nil
	}

	return &id
}

func parseOptionalDate(raw *string, field string, fields map[string][]string) *date.Date {
	if raw == nil {
		return nil
	}
	parsed, err := date.Parse(*raw)
	if err != nil {
		fields[field] = []string{"The " + field + " field must be a valid date in YYYY-MM-DD format."}

		return nil
	}

	return &parsed
}

func int64Value(v *int64) int64 {
	if v == nil {
		return 0
	}

	return *v
}

func float64Value(v *float64) float64 {
	if v == nil {
		return 0
	}

	return *v
}

func stringValue(v *string) string {
	if v == nil {
		return ""
	}

	return *v
}

func setInput(f setForm, fieldPrefix string, fields map[string][]string) workoutsvc.SetInput {
	return workoutsvc.SetInput{
		ID:                parseUUID(f.ID, fieldPrefix+"id", fields),
		WorkoutExerciseID: parseUUID(f.WorkoutExerciseID, fieldPrefix+"workout_exercise_id", fields),
		SetIndex:          int64Value(f.SetIndex),
		SetType:           f.SetType,
		WeightKg:          f.WeightKg,
		Reps:              f.Reps,
		RIR:               f.RIR,
		CompletedAt:       f.CompletedAt,
		ClientUpdatedAt:   f.ClientUpdatedAt,
	}
}

func exerciseInput(f exerciseForm, fieldPrefix string, fields map[string][]string) workoutsvc.ExerciseInput {
	sets := []workoutsvc.SetInput{}
	if f.WorkoutSets != nil {
		for j, set := range *f.WorkoutSets {
			sets = append(sets, setInput(set, fmt.Sprintf("%sworkout_sets.%d.", fieldPrefix, j), fields))
		}
	}

	return workoutsvc.ExerciseInput{
		ID:              parseUUID(f.ID, fieldPrefix+"id", fields),
		WorkoutID:       parseUUID(f.WorkoutID, fieldPrefix+"workout_id", fields),
		ExerciseID:      parseUUID(f.ExerciseID, fieldPrefix+"exercise_id", fields),
		OrderIndex:      int64Value(f.OrderIndex),
		SupersetGroup:   f.SupersetGroup,
		TargetSets:      f.TargetSets,
		TargetRepMin:    f.TargetRepMin,
		TargetRepMax:    f.TargetRepMax,
		TargetRIR:       f.TargetRIR,
		RestSec:         f.RestSec,
		ClientUpdatedAt: f.ClientUpdatedAt,
		Sets:            sets,
		OverrideReason:  stringValue(f.OverrideReason),
	}
}

func stepInput(f stepForm, fieldPrefix string, fields map[string][]string) workoutsvc.StepInput {
	return workoutsvc.StepInput{
		ID:              parseUUID(f.ID, fieldPrefix+"id", fields),
		WorkoutID:       parseUUID(f.WorkoutID, fieldPrefix+"workout_id", fields),
		StepIndex:       int64Value(f.StepIndex),
		StepType:        f.StepType,
		TargetType:      f.TargetType,
		TargetValue:     float64Value(f.TargetValue),
		PaceMinSecKm:    f.PaceMinSecKm,
		PaceMaxSecKm:    f.PaceMaxSecKm,
		HRZone:          f.HRZone,
		ClientUpdatedAt: f.ClientUpdatedAt,
		OverrideReason:  stringValue(f.OverrideReason),
	}
}

func legInput(f legForm, fieldPrefix string, fields map[string][]string) workoutsvc.LegInput {
	return workoutsvc.LegInput{
		ID:                parseUUID(f.ID, fieldPrefix+"id", fields),
		WorkoutID:         parseUUID(f.WorkoutID, fieldPrefix+"workout_id", fields),
		LegIndex:          int64Value(f.LegIndex),
		Discipline:        f.Discipline,
		TransitionTimeSec: f.TransitionTimeSec,
		ClientUpdatedAt:   f.ClientUpdatedAt,
	}
}

func workoutInput(f workoutForm) (workoutsvc.WorkoutInput, map[string][]string) {
	fields := map[string][]string{}

	exercises := []workoutsvc.ExerciseInput{}
	if f.WorkoutExercises != nil {
		for i, ex := range *f.WorkoutExercises {
			exercises = append(exercises, exerciseInput(ex, fmt.Sprintf("workout_exercises.%d.", i), fields))
		}
	}
	steps := []workoutsvc.StepInput{}
	if f.EnduranceSteps != nil {
		for i, step := range *f.EnduranceSteps {
			steps = append(steps, stepInput(step, fmt.Sprintf("endurance_steps.%d.", i), fields))
		}
	}
	legs := []workoutsvc.LegInput{}
	if f.BrickLegs != nil {
		for i, leg := range *f.BrickLegs {
			legs = append(legs, legInput(leg, fmt.Sprintf("brick_legs.%d.", i), fields))
		}
	}

	in := workoutsvc.WorkoutInput{
		ID:             parseUUID(f.ID, "id", fields),
		BlockID:        parseOptionalUUID(f.BlockID, "block_id", fields),
		Discipline:     f.Discipline,
		Title:          f.Title,
		ScheduledDate:  parseOptionalDate(f.ScheduledDate, "scheduled_date", fields),
		Status:         f.Status,
		StartedAt:      f.StartedAt,
		EndedAt:        f.EndedAt,
		DurationSec:    f.DurationSec,
		RPE:            f.RPE,
		Notes:          f.Notes,
		FuelingNotes:   f.FuelingNotes,
		ExternalSource: f.ExternalSource,
		ExternalID:     f.ExternalID,
		ShoeID:         parseOptionalUUID(f.ShoeID, "shoe_id", fields),

		SwimPoolLengthM:      f.SwimPoolLengthM,
		SwimEnvironment:      f.SwimEnvironment,
		SwimPaceSecPer100m:   f.SwimPaceSecPer100m,
		BikeAvgPowerW:        f.BikeAvgPowerW,
		BikeNormalizedPowerW: f.BikeNormalizedPowerW,
		BikeAvgCadenceRpm:    f.BikeAvgCadenceRpm,
		BikeEnvironment:      f.BikeEnvironment,
		BikeTSS:              f.BikeTSS,

		ClientUpdatedAt: f.ClientUpdatedAt,
		Exercises:       exercises,
		Steps:           steps,
		Legs:            legs,
		LegsPresent:     f.BrickLegs != nil,
		OverrideReason:  stringValue(f.OverrideReason),
	}

	return in, fields
}
