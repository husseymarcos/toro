package plans

import (
	"fmt"

	"go.laravel.com/date"
	"uuid"

	workoutsvc "app/services/workouts"
)

// Conversion from validated save forms to service inputs, plus the
// structural cross-checks validation rules cannot see (parent id
// agreement, duplicate ids, inverted ranges). Field paths are
// rooted at the save payload: workouts.{i}.workout_exercises.{j}...

// parseUUID parses a required UUID, recording a field error on
// failure (the rules already checked the format, so this is a
// safety net with the same message the REST handlers use).
func parseUUID(raw, field string, fields map[string][]string) uuid.UUID {
	id, err := uuid.Parse(raw)
	if err != nil {
		fields[field] = []string{"The " + field + " field must be a valid UUID."}
	}

	return id
}

func parseOptionalUUID(raw *string, field string, fields map[string][]string) *uuid.UUID {
	if raw == nil || *raw == "" {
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
	if raw == nil || *raw == "" {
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

// crossCheckPayload reports structural problems across the whole
// save payload. blockID is the path id every workout belongs to.
func crossCheckPayload(form saveForm, blockID uuid.UUID) map[string][]string {
	fields := map[string][]string{}
	seenWorkouts := map[string]bool{}
	seenDeleted := map[string]bool{}

	for _, raw := range form.DeletedWorkoutIDs {
		if _, err := uuid.Parse(raw); err != nil {
			fields["deleted_workout_ids"] = []string{"The deleted workout ids field must contain valid UUIDs."}
		}
		if seenDeleted[raw] {
			fields["deleted_workout_ids"] = []string{"The deleted workout ids field is duplicated."}
		}
		seenDeleted[raw] = true
	}

	for i, w := range form.Workouts {
		prefix := fmt.Sprintf("workouts.%d.", i)
		if seenWorkouts[w.ID] {
			fields[prefix+"id"] = []string{"The id field is duplicated."}
		}
		seenWorkouts[w.ID] = true
		if seenDeleted[w.ID] {
			fields[prefix+"id"] = []string{"The id field is also listed in deleted_workout_ids."}
		}
		if w.BlockID != nil && *w.BlockID != "" {
			if wid, err := uuid.Parse(*w.BlockID); err == nil && wid != blockID {
				fields[prefix+"block_id"] = []string{"The block id field must match the block being saved."}
			}
		}
		// Absent nested arrays reconcile as empty lists in the
		// web save (the editor always sends both, possibly
		// empty); required-ness is not enforced here.
		if w.WorkoutExercises != nil {
			mergeFields(fields, crossCheckExercises(*w.WorkoutExercises, w.ID, prefix+"workout_exercises."))
		}
		if w.EnduranceSteps != nil {
			mergeFields(fields, crossCheckSteps(*w.EnduranceSteps, w.ID, prefix+"endurance_steps."))
		}
		if w.BrickLegs != nil {
			mergeFields(fields, crossCheckLegs(*w.BrickLegs, w.ID, prefix+"brick_legs."))
		}
	}

	return fields
}

func crossCheckExercises(exercises []exerciseForm, workoutRawID string, prefix string) map[string][]string {
	fields := map[string][]string{}
	seenExercises := map[string]bool{}
	seenSets := map[string]bool{}
	workoutID, workoutErr := uuid.Parse(workoutRawID)

	for i, ex := range exercises {
		exPrefix := fmt.Sprintf("%s%d.", prefix, i)
		if seenExercises[ex.ID] {
			fields[exPrefix+"id"] = []string{"The id field is duplicated."}
		}
		seenExercises[ex.ID] = true
		if workoutErr == nil {
			if wid, err := uuid.Parse(ex.WorkoutID); err == nil && wid != workoutID {
				fields[exPrefix+"workout_id"] = []string{"The workout id field must match the parent workout id."}
			}
		}
		if ex.TargetRepMin != nil && ex.TargetRepMax != nil && *ex.TargetRepMax < *ex.TargetRepMin {
			fields[exPrefix+"target_rep_max"] = []string{"The target rep max field must be greater than or equal to the target rep min field."}
		}
		if ex.WorkoutSets != nil {
			for j, set := range *ex.WorkoutSets {
				setPrefix := fmt.Sprintf("%sworkout_sets.%d.", exPrefix, j)
				if seenSets[set.ID] {
					fields[setPrefix+"id"] = []string{"The id field is duplicated."}
				}
				seenSets[set.ID] = true
				if exID, err := uuid.Parse(ex.ID); err == nil {
					if parentID, err := uuid.Parse(set.WorkoutExerciseID); err == nil && parentID != exID {
						fields[setPrefix+"workout_exercise_id"] = []string{"The workout exercise id field must match the parent exercise id."}
					}
				}
			}
		}
	}

	return fields
}

func crossCheckSteps(steps []stepForm, workoutRawID string, prefix string) map[string][]string {
	fields := map[string][]string{}
	seen := map[string]bool{}
	workoutID, workoutErr := uuid.Parse(workoutRawID)

	for i, step := range steps {
		stepPrefix := fmt.Sprintf("%s%d.", prefix, i)
		if seen[step.ID] {
			fields[stepPrefix+"id"] = []string{"The id field is duplicated."}
		}
		seen[step.ID] = true
		if workoutErr == nil {
			if wid, err := uuid.Parse(step.WorkoutID); err == nil && wid != workoutID {
				fields[stepPrefix+"workout_id"] = []string{"The workout id field must match the parent workout id."}
			}
		}
		if step.PaceMinSecKm != nil && step.PaceMaxSecKm != nil && *step.PaceMaxSecKm < *step.PaceMinSecKm {
			fields[stepPrefix+"pace_max_sec_km"] = []string{"The pace max sec km field must be greater than or equal to the pace min sec km field."}
		}
	}

	return fields
}

func crossCheckLegs(legs []legForm, workoutRawID string, prefix string) map[string][]string {
	fields := map[string][]string{}
	seen := map[string]bool{}
	workoutID, workoutErr := uuid.Parse(workoutRawID)

	for i, leg := range legs {
		legPrefix := fmt.Sprintf("%s%d.", prefix, i)
		if seen[leg.ID] {
			fields[legPrefix+"id"] = []string{"The id field is duplicated."}
		}
		seen[leg.ID] = true
		if workoutErr == nil {
			if wid, err := uuid.Parse(leg.WorkoutID); err == nil && wid != workoutID {
				fields[legPrefix+"workout_id"] = []string{"The workout id field must match the parent workout id."}
			}
		}
		if leg.LegIndex != nil {
			switch *leg.LegIndex {
			case 0:
				if leg.Discipline != "bike" {
					fields[legPrefix+"discipline"] = []string{"The discipline field must be bike for leg_index 0."}
				}
			case 1:
				if leg.Discipline != "run" {
					fields[legPrefix+"discipline"] = []string{"The discipline field must be run for leg_index 1."}
				}
			default:
				fields[legPrefix+"leg_index"] = []string{"The leg index field must be 0 or 1 for a brick."}
			}
		}
	}

	return fields
}

func mergeFields(dst, src map[string][]string) {
	for key, messages := range src {
		dst[key] = messages
	}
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

// workoutServiceInput converts one payload workout. The block id
// is forced to the block being saved: the endpoint path owns that
// relationship, whatever the payload carried.
func workoutServiceInput(f workoutForm, prefix string, blockID uuid.UUID, overrideReason string, fields map[string][]string) workoutsvc.WorkoutInput {
	exercises := []workoutsvc.ExerciseInput{}
	if f.WorkoutExercises != nil {
		for i, ex := range *f.WorkoutExercises {
			exercises = append(exercises, exerciseInput(ex, fmt.Sprintf("%sworkout_exercises.%d.", prefix, i), fields))
		}
	}
	steps := []workoutsvc.StepInput{}
	if f.EnduranceSteps != nil {
		for i, step := range *f.EnduranceSteps {
			steps = append(steps, stepInput(step, fmt.Sprintf("%sendurance_steps.%d.", prefix, i), fields))
		}
	}
	legs := []workoutsvc.LegInput{}
	if f.BrickLegs != nil {
		for i, leg := range *f.BrickLegs {
			legs = append(legs, legInput(leg, fmt.Sprintf("%sbrick_legs.%d.", prefix, i), fields))
		}
	}

	id := parseUUID(f.ID, prefix+"id", fields)

	return workoutsvc.WorkoutInput{
		ID:             id,
		BlockID:        &blockID,
		Discipline:     f.Discipline,
		Title:          f.Title,
		ScheduledDate:  parseOptionalDate(f.ScheduledDate, prefix+"scheduled_date", fields),
		Status:         f.Status,
		StartedAt:      f.StartedAt,
		EndedAt:        f.EndedAt,
		DurationSec:    f.DurationSec,
		RPE:            f.RPE,
		Notes:          f.Notes,
		FuelingNotes:   f.FuelingNotes,
		ExternalSource: f.ExternalSource,
		ExternalID:     f.ExternalID,
		ShoeID:         parseOptionalUUID(f.ShoeID, prefix+"shoe_id", fields),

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
		OverrideReason:  overrideReason,
	}
}
