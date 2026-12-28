package planauthoring

import (
	"fmt"
	"slices"

	"uuid"

	"app/models"
	workoutsvc "app/services/workouts"
)

// Canonical structural validation of a workout aggregate: the
// checks no single-field form rule can express. Every adapter
// (web plan editor, REST workouts, MCP patches) funnels through
// here so duplicate-id, parent-agreement, inverted-range, brick
// ordering, enum, and range semantics exist exactly once.
// Messages match the wording the handlers historically produced;
// field paths are the caller's prefix plus the nested path.
//
// Presence-of-key wire rules (a required array must be sent even
// when empty) stay in the transport adapters, which are the only
// layer that can still see the raw payload.

const (
	msgDuplicated   = "The id field is duplicated."
	msgParentMatch  = "The workout id field must match the parent workout id."
	msgSetParent    = "The workout exercise id field must match the parent exercise id."
	msgBlockMatch   = "The block id field must match the block being saved."
	msgRepRange     = "The target rep max field must be greater than or equal to the target rep min field."
	msgPaceRange    = "The pace max sec km field must be greater than or equal to the pace min sec km field."
	msgLegIndexBike = "The discipline field must be bike for leg_index 0."
	msgLegIndexRun  = "The discipline field must be run for leg_index 1."
	msgLegIndexMax  = "The leg index field must be 0 or 1 for a brick."
)

func atLeastMsg(leaf string) string {
	return "The " + leaf + " field must be at least 0."
}

func greaterThanZeroMsg(leaf string) string {
	return "The " + leaf + " field must be greater than 0."
}

func checkEnum(allowed []string, value, key, label string, fields map[string][]string) {
	if !slices.Contains(allowed, value) {
		fields[key] = []string{"The selected " + label + " is invalid."}
	}
}

func checkMinInt64(value *int64, key, leaf string, fields map[string][]string) {
	if value != nil && *value < 0 {
		fields[key] = []string{atLeastMsg(leaf)}
	}
}

func checkMinFloat64(value *float64, key, leaf string, fields map[string][]string) {
	if value != nil && *value < 0 {
		fields[key] = []string{atLeastMsg(leaf)}
	}
}

func checkPositiveFloat64(value *float64, key, leaf string, fields map[string][]string) {
	if value != nil && *value <= 0 {
		fields[key] = []string{greaterThanZeroMsg(leaf)}
	}
}

// ValidateWorkoutAggregate reports the structural problems in one
// workout aggregate: enum membership and numeric ranges on the
// workout row, then per-child duplicate ids, parent agreement,
// ranges, and (for brick legs) leg ordering. prefix roots every
// field path ("" for a REST workout, "workouts.{i}." inside a
// block save, "workout." inside an MCP patch).
func ValidateWorkoutAggregate(in workoutsvc.WorkoutInput, prefix string) map[string][]string {
	fields := map[string][]string{}

	checkEnum(disciplines, in.Discipline, prefix+"discipline", "discipline", fields)
	checkEnum(workoutStatuses, in.Status, prefix+"status", "status", fields)
	checkMinInt64(in.DurationSec, prefix+"duration_sec", "duration_sec", fields)
	if in.RPE != nil && (*in.RPE < 1 || *in.RPE > 10) {
		fields[prefix+"rpe"] = []string{"The rpe field must be between 1 and 10."}
	}
	checkPositiveFloat64(in.SwimPoolLengthM, prefix+"swim_pool_length_m", "swim_pool_length_m", fields)
	if in.SwimEnvironment != nil {
		checkEnum(swimEnvironments, *in.SwimEnvironment, prefix+"swim_environment", "swim environment", fields)
	}
	checkPositiveFloat64(in.SwimPaceSecPer100m, prefix+"swim_pace_sec_per_100m", "swim_pace_sec_per_100m", fields)
	checkMinFloat64(in.BikeAvgPowerW, prefix+"bike_avg_power_w", "bike_avg_power_w", fields)
	checkMinFloat64(in.BikeNormalizedPowerW, prefix+"bike_normalized_power_w", "bike_normalized_power_w", fields)
	checkMinFloat64(in.BikeAvgCadenceRpm, prefix+"bike_avg_cadence_rpm", "bike_avg_cadence_rpm", fields)
	if in.BikeEnvironment != nil {
		checkEnum(bikeEnvironments, *in.BikeEnvironment, prefix+"bike_environment", "bike environment", fields)
	}
	checkMinFloat64(in.BikeTSS, prefix+"bike_tss", "bike_tss", fields)

	seenSets := map[uuid.UUID]bool{}
	seenExercises := map[uuid.UUID]bool{}
	for i, ex := range in.Exercises {
		exPrefix := fmt.Sprintf("%sworkout_exercises.%d.", prefix, i)
		if seenExercises[ex.ID] {
			fields[exPrefix+"id"] = []string{msgDuplicated}
		}
		seenExercises[ex.ID] = true
		validateExercise(ex, exPrefix, in.ID, seenSets, fields)
	}

	seenSteps := map[uuid.UUID]bool{}
	for i, step := range in.Steps {
		stepPrefix := fmt.Sprintf("%sendurance_steps.%d.", prefix, i)
		if seenSteps[step.ID] {
			fields[stepPrefix+"id"] = []string{msgDuplicated}
		}
		seenSteps[step.ID] = true
		validateStep(step, stepPrefix, in.ID, fields)
	}

	seenLegs := map[uuid.UUID]bool{}
	for i, leg := range in.Legs {
		legPrefix := fmt.Sprintf("%sbrick_legs.%d.", prefix, i)
		if seenLegs[leg.ID] {
			fields[legPrefix+"id"] = []string{msgDuplicated}
		}
		seenLegs[leg.ID] = true
		validateLeg(leg, legPrefix, in.ID, fields)
	}

	return fields
}

// ValidateExerciseInput validates one exercise slot (with its
// sets) as a standalone aggregate rooted at prefix: ranges, enum
// membership, duplicate set ids across the slot, and set parent
// agreement. seenSets is per-workout in the aggregate validator;
// the standalone entry point scopes duplicates to this slot.
func ValidateExerciseInput(ex workoutsvc.ExerciseInput, prefix string) map[string][]string {
	fields := map[string][]string{}
	validateExercise(ex, prefix, ex.WorkoutID, map[uuid.UUID]bool{}, fields)

	return fields
}

func validateExercise(ex workoutsvc.ExerciseInput, prefix string, workoutID uuid.UUID, seenSets map[uuid.UUID]bool, fields map[string][]string) {
	if ex.WorkoutID != workoutID {
		fields[prefix+"workout_id"] = []string{msgParentMatch}
	}
	if ex.OrderIndex < 0 {
		fields[prefix+"order_index"] = []string{atLeastMsg("order_index")}
	}
	checkMinInt64(ex.TargetSets, prefix+"target_sets", "target_sets", fields)
	checkMinInt64(ex.TargetRepMin, prefix+"target_rep_min", "target_rep_min", fields)
	checkMinInt64(ex.TargetRepMax, prefix+"target_rep_max", "target_rep_max", fields)
	if ex.TargetRepMin != nil && ex.TargetRepMax != nil && *ex.TargetRepMax < *ex.TargetRepMin {
		fields[prefix+"target_rep_max"] = []string{msgRepRange}
	}
	checkMinFloat64(ex.TargetRIR, prefix+"target_rir", "target_rir", fields)
	checkMinInt64(ex.RestSec, prefix+"rest_sec", "rest_sec", fields)

	for j, set := range ex.Sets {
		setPrefix := fmt.Sprintf("%sworkout_sets.%d.", prefix, j)
		if seenSets[set.ID] {
			fields[setPrefix+"id"] = []string{msgDuplicated}
		}
		seenSets[set.ID] = true
		if set.WorkoutExerciseID != ex.ID {
			fields[setPrefix+"workout_exercise_id"] = []string{msgSetParent}
		}
		if set.SetIndex < 0 {
			fields[setPrefix+"set_index"] = []string{atLeastMsg("set_index")}
		}
		checkEnum(setTypes, set.SetType, setPrefix+"set_type", "set type", fields)
		checkMinFloat64(set.WeightKg, setPrefix+"weight_kg", "weight_kg", fields)
		checkMinInt64(set.Reps, setPrefix+"reps", "reps", fields)
		checkMinFloat64(set.RIR, setPrefix+"rir", "rir", fields)
	}
}

func validateStep(step workoutsvc.StepInput, prefix string, workoutID uuid.UUID, fields map[string][]string) {
	if step.WorkoutID != workoutID {
		fields[prefix+"workout_id"] = []string{msgParentMatch}
	}
	if step.StepIndex < 0 {
		fields[prefix+"step_index"] = []string{atLeastMsg("step_index")}
	}
	checkEnum(stepTypes, step.StepType, prefix+"step_type", "step type", fields)
	checkEnum(targetTypes, step.TargetType, prefix+"target_type", "target type", fields)
	if step.TargetValue < 0 {
		fields[prefix+"target_value"] = []string{atLeastMsg("target_value")}
	}
	checkMinInt64(step.PaceMinSecKm, prefix+"pace_min_sec_km", "pace_min_sec_km", fields)
	checkMinInt64(step.PaceMaxSecKm, prefix+"pace_max_sec_km", "pace_max_sec_km", fields)
	if step.PaceMinSecKm != nil && step.PaceMaxSecKm != nil && *step.PaceMaxSecKm < *step.PaceMinSecKm {
		fields[prefix+"pace_max_sec_km"] = []string{msgPaceRange}
	}
}

func validateLeg(leg workoutsvc.LegInput, prefix string, workoutID uuid.UUID, fields map[string][]string) {
	if leg.WorkoutID != workoutID {
		fields[prefix+"workout_id"] = []string{msgParentMatch}
	}
	if !slices.Contains(legDisciplines, leg.Discipline) {
		fields[prefix+"discipline"] = []string{"The selected discipline is invalid."}
	} else {
		switch leg.LegIndex {
		case 0:
			if leg.Discipline != models.DisciplineBike {
				fields[prefix+"discipline"] = []string{msgLegIndexBike}
			}
		case 1:
			if leg.Discipline != models.DisciplineRun {
				fields[prefix+"discipline"] = []string{msgLegIndexRun}
			}
		default:
			fields[prefix+"leg_index"] = []string{msgLegIndexMax}
		}
	}
	checkMinInt64(leg.TransitionTimeSec, prefix+"transition_time_sec", "transition_time_sec", fields)
}
