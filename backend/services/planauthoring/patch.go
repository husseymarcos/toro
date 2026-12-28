package planauthoring

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"uuid"

	"app/models"
	"app/services/guardrails"
	workoutsvc "app/services/workouts"
)

// Partial-workout patch: the typed form of the MCP
// upsert_planned_workout merge semantics. Pointer fields
// distinguish "left out" (keep the stored value when editing)
// from an explicit value; for nullable fields the value is a
// pointer-to-pointer: outer nil keeps the stored value, inner nil
// clears it, inner non-nil replaces it. Text fields use a plain
// *string (nil keeps, non-nil replaces, empty clears to null via
// clearableString), except discipline/title/status where an
// empty string also keeps the stored value, mirroring the tool
// contract. Collections follow the same rule one level up: a nil
// slice pointer keeps the stored children, a non-nil one
// (possibly empty) replaces them, defaulting parent ids, indexes,
// set type, and client timestamps as documented per field.
//
// The merge itself lives here, not in the MCP adapter: adapters
// only parse their wire strings into these typed patches.

type SetPatch struct {
	ID                uuid.UUID
	WorkoutExerciseID *uuid.UUID
	SetIndex          *int64
	SetType           *string
	WeightKg          *float64
	Reps              *int64
	RIR               *float64
	CompletedAt       *time.Time
	ClientUpdatedAt   *time.Time
}

type ExercisePatch struct {
	ID              uuid.UUID
	WorkoutID       *uuid.UUID
	ExerciseID      uuid.UUID
	OrderIndex      *int64
	SupersetGroup   *string
	TargetSets      *int64
	TargetRepMin    *int64
	TargetRepMax    *int64
	TargetRIR       *float64
	RestSec         *int64
	Sets            []SetPatch
	ClientUpdatedAt *time.Time
}

type StepPatch struct {
	ID              uuid.UUID
	WorkoutID       *uuid.UUID
	StepIndex       *int64
	StepType        string
	TargetType      string
	TargetValue     *float64
	PaceMinSecKm    *int64
	PaceMaxSecKm    *int64
	HRZone          *string
	ClientUpdatedAt *time.Time
}

type LegPatch struct {
	ID                uuid.UUID
	WorkoutID         *uuid.UUID
	LegIndex          *int64
	Discipline        string
	TransitionTimeSec *int64
	ClientUpdatedAt   *time.Time
}

// WorkoutPatch is one partial workout write. Now is the call's
// single server receipt time: omitted client timestamps default
// to it, so a block and its workouts share one write time.
// DefaultBlockID (whole-block creates) supplies block_id when the
// patch omits it and rejects a conflicting explicit one.
type WorkoutPatch struct {
	ID            uuid.UUID
	BlockID       **uuid.UUID
	Discipline    *string
	Title         *string
	ScheduledDate **date.Date
	Status        *string

	StartedAt      **time.Time
	EndedAt        **time.Time
	DurationSec    *int64
	RPE            *float64
	Notes          *string
	FuelingNotes   *string
	ExternalSource *string
	ExternalID     *string
	ShoeID         **uuid.UUID

	SwimPoolLengthM      *float64
	SwimEnvironment      *string
	SwimPaceSecPer100m   *float64
	BikeAvgPowerW        *float64
	BikeNormalizedPowerW *float64
	BikeAvgCadenceRpm    *float64
	BikeEnvironment      *string
	BikeTSS              *float64

	Exercises       *[]ExercisePatch
	Steps           *[]StepPatch
	Legs            *[]LegPatch
	ClientUpdatedAt *time.Time
	Now             time.Time

	DefaultBlockID *uuid.UUID
	OverrideReason string
}

// PatchWorkout loads the stored workout (when one exists), merges
// the patch over it, and writes the result through the same
// validated upsert as a full workout write. It reports the stored
// row, whether it was newly created, and the write's guardrail
// warnings, exactly like the workout service minus the merge.
func (s *Service) PatchWorkout(ctx context.Context, in WorkoutPatch) (models.Workout, bool, []guardrails.Violation, error) {
	row, getErr := s.workouts.Get(ctx, in.ID)
	var existing *models.Workout
	switch {
	case getErr == nil:
		existing = &row
	case errors.Is(getErr, workoutsvc.ErrNotFound):
		existing = nil
	default:
		return models.Workout{}, false, nil, getErr
	}

	resolved, err := s.ResolveWorkoutPatch(in, existing)
	if err != nil {
		return models.Workout{}, false, nil, err
	}

	return s.upsertWorkout(ctx, resolved, "workout.")
}

// ResolveWorkoutPatch merges a patch over the stored workout
// (existing nil means the workout is new: discipline and title
// are required and status defaults to planned), applies the
// collection defaults, records any override reason in the notes,
// and runs the canonical aggregate validation under "workout."
// field paths. It returns the full service input ready for the
// workout service, or a *ValidationError.
func (s *Service) ResolveWorkoutPatch(in WorkoutPatch, existing *models.Workout) (workoutsvc.WorkoutInput, error) {
	fields := map[string][]string{}

	out := workoutsvc.WorkoutInput{
		ID:        in.ID,
		Exercises: []workoutsvc.ExerciseInput{},
		Steps:     []workoutsvc.StepInput{},
		Legs:      []workoutsvc.LegInput{},
	}
	if existing != nil {
		out = storedWorkoutInput(*existing)
	}

	if in.BlockID != nil {
		if *in.BlockID == nil {
			out.BlockID = nil
		} else {
			blockID := **in.BlockID
			if in.DefaultBlockID != nil && blockID != *in.DefaultBlockID {
				fields["workout.block_id"] = []string{msgBlockMatch}
			} else {
				out.BlockID = &blockID
			}
		}
	} else if in.DefaultBlockID != nil {
		blockID := *in.DefaultBlockID
		out.BlockID = &blockID
	}
	if in.Discipline != nil && strings.TrimSpace(*in.Discipline) != "" {
		out.Discipline = *in.Discipline
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		out.Title = *in.Title
	}
	if in.ScheduledDate != nil {
		out.ScheduledDate = *in.ScheduledDate
	}
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		out.Status = *in.Status
	}
	if existing == nil {
		if strings.TrimSpace(out.Discipline) == "" {
			fields["workout.discipline"] = []string{"The discipline field is required for a new workout."}
		}
		if strings.TrimSpace(out.Title) == "" {
			fields["workout.title"] = []string{"The title field is required for a new workout."}
		}
		if out.Status == "" {
			out.Status = models.WorkoutStatusPlanned
		}
	}
	if in.StartedAt != nil {
		out.StartedAt = *in.StartedAt
	}
	if in.EndedAt != nil {
		out.EndedAt = *in.EndedAt
	}
	if in.DurationSec != nil {
		out.DurationSec = in.DurationSec
	}
	if in.RPE != nil {
		out.RPE = in.RPE
	}
	if in.Notes != nil {
		out.Notes = clearableString(in.Notes)
	}
	if in.FuelingNotes != nil {
		out.FuelingNotes = clearableString(in.FuelingNotes)
	}
	if in.ExternalSource != nil {
		out.ExternalSource = clearableString(in.ExternalSource)
	}
	if in.ExternalID != nil {
		out.ExternalID = clearableString(in.ExternalID)
	}
	if in.ShoeID != nil {
		out.ShoeID = *in.ShoeID
	}
	if in.SwimPoolLengthM != nil {
		out.SwimPoolLengthM = in.SwimPoolLengthM
	}
	if in.SwimEnvironment != nil {
		out.SwimEnvironment = clearableString(in.SwimEnvironment)
	}
	if in.SwimPaceSecPer100m != nil {
		out.SwimPaceSecPer100m = in.SwimPaceSecPer100m
	}
	if in.BikeAvgPowerW != nil {
		out.BikeAvgPowerW = in.BikeAvgPowerW
	}
	if in.BikeNormalizedPowerW != nil {
		out.BikeNormalizedPowerW = in.BikeNormalizedPowerW
	}
	if in.BikeAvgCadenceRpm != nil {
		out.BikeAvgCadenceRpm = in.BikeAvgCadenceRpm
	}
	if in.BikeEnvironment != nil {
		out.BikeEnvironment = clearableString(in.BikeEnvironment)
	}
	if in.BikeTSS != nil {
		out.BikeTSS = in.BikeTSS
	}

	if in.Exercises != nil {
		out.Exercises = convertExercisePatches(*in.Exercises, in.ID, in.Now)
	}
	if in.Steps != nil {
		steps, stepFields := convertStepPatches(*in.Steps, in.ID, in.Now)
		out.Steps = steps
		for key, messages := range stepFields {
			fields[key] = messages
		}
	}
	if in.Legs != nil {
		out.Legs = convertLegPatches(*in.Legs, in.ID, in.Now)
		out.LegsPresent = true
	}

	if in.ClientUpdatedAt != nil {
		out.ClientUpdatedAt = *in.ClientUpdatedAt
	} else {
		out.ClientUpdatedAt = in.Now
	}

	if reason := strings.TrimSpace(in.OverrideReason); reason != "" {
		out.OverrideReason = reason
		out.Notes = WithOverrideNote(out.Notes, reason)
	}

	for key, messages := range ValidateWorkoutAggregate(out, "workout.") {
		fields[key] = messages
	}
	if len(fields) > 0 {
		return workoutsvc.WorkoutInput{}, &ValidationError{Fields: fields}
	}

	return out, nil
}

func clearableString(raw *string) *string {
	if raw == nil || *raw == "" {
		return nil
	}

	return raw
}

// storedWorkoutInput converts a stored workout (children loaded)
// back into a service input carrying the stored timestamps, so
// the merge overlay can keep any field the caller omitted.
func storedWorkoutInput(row models.Workout) workoutsvc.WorkoutInput {
	in := workoutsvc.WorkoutInput{
		ID:             row.ID,
		BlockID:        row.BlockID,
		Discipline:     row.Discipline,
		Title:          row.Title,
		ScheduledDate:  row.ScheduledDate,
		Status:         row.Status,
		StartedAt:      row.StartedAt,
		EndedAt:        row.EndedAt,
		DurationSec:    row.DurationSec,
		RPE:            row.RPE,
		Notes:          row.Notes,
		FuelingNotes:   row.FuelingNotes,
		ExternalSource: row.ExternalSource,
		ExternalID:     row.ExternalID,
		ShoeID:         row.ShoeID,

		SwimPoolLengthM:      row.SwimPoolLengthM,
		SwimEnvironment:      row.SwimEnvironment,
		SwimPaceSecPer100m:   row.SwimPaceSecPer100m,
		BikeAvgPowerW:        row.BikeAvgPowerW,
		BikeNormalizedPowerW: row.BikeNormalizedPowerW,
		BikeAvgCadenceRpm:    row.BikeAvgCadenceRpm,
		BikeEnvironment:      row.BikeEnvironment,
		BikeTSS:              row.BikeTSS,

		ClientUpdatedAt: row.ClientUpdatedAt,
		Exercises:       []workoutsvc.ExerciseInput{},
		Steps:           []workoutsvc.StepInput{},
		Legs:            []workoutsvc.LegInput{},
		LegsPresent:     true,
	}
	for _, slot := range row.WorkoutExercises {
		ex := workoutsvc.ExerciseInput{
			ID:              slot.ID,
			WorkoutID:       slot.WorkoutID,
			ExerciseID:      slot.ExerciseID,
			OrderIndex:      slot.OrderIndex,
			SupersetGroup:   slot.SupersetGroup,
			TargetSets:      slot.TargetSets,
			TargetRepMin:    slot.TargetRepMin,
			TargetRepMax:    slot.TargetRepMax,
			TargetRIR:       slot.TargetRIR,
			RestSec:         slot.RestSec,
			ClientUpdatedAt: slot.ClientUpdatedAt,
			Sets:            []workoutsvc.SetInput{},
		}
		for _, set := range slot.WorkoutSets {
			ex.Sets = append(ex.Sets, workoutsvc.SetInput{
				ID:                set.ID,
				WorkoutExerciseID: set.WorkoutExerciseID,
				SetIndex:          set.SetIndex,
				SetType:           set.SetType,
				WeightKg:          set.WeightKg,
				Reps:              set.Reps,
				RIR:               set.RIR,
				CompletedAt:       set.CompletedAt,
				ClientUpdatedAt:   set.ClientUpdatedAt,
			})
		}
		in.Exercises = append(in.Exercises, ex)
	}
	for _, step := range row.Steps {
		in.Steps = append(in.Steps, workoutsvc.StepInput{
			ID:              step.ID,
			WorkoutID:       step.WorkoutID,
			StepIndex:       step.StepIndex,
			StepType:        step.StepType,
			TargetType:      step.TargetType,
			TargetValue:     step.TargetValue,
			PaceMinSecKm:    step.PaceMinSecKm,
			PaceMaxSecKm:    step.PaceMaxSecKm,
			HRZone:          step.HRZone,
			ClientUpdatedAt: step.ClientUpdatedAt,
		})
	}
	for _, leg := range row.BrickLegs {
		in.Legs = append(in.Legs, workoutsvc.LegInput{
			ID:                leg.ID,
			WorkoutID:         leg.WorkoutID,
			LegIndex:          leg.LegIndex,
			Discipline:        leg.Discipline,
			TransitionTimeSec: leg.TransitionTimeSec,
			ClientUpdatedAt:   leg.ClientUpdatedAt,
		})
	}

	return in
}

func patchTime(raw *time.Time, fallback time.Time) time.Time {
	if raw != nil {
		return *raw
	}

	return fallback
}

// convertExercisePatches applies the patch collection defaults:
// parent ids default to their container, indexes to array
// position, set type to working, and client timestamps to the
// call's receipt time. Validation (duplicates, parent agreement,
// ranges, enums) is ValidateWorkoutAggregate's job on the
// resolved aggregate.
func convertExercisePatches(list []ExercisePatch, workoutID uuid.UUID, now time.Time) []workoutsvc.ExerciseInput {
	out := make([]workoutsvc.ExerciseInput, 0, len(list))
	for i, ex := range list {
		parentID := workoutID
		if ex.WorkoutID != nil {
			parentID = *ex.WorkoutID
		}
		orderIndex := int64(i)
		if ex.OrderIndex != nil {
			orderIndex = *ex.OrderIndex
		}
		converted := workoutsvc.ExerciseInput{
			ID:              ex.ID,
			WorkoutID:       parentID,
			ExerciseID:      ex.ExerciseID,
			OrderIndex:      orderIndex,
			SupersetGroup:   ex.SupersetGroup,
			TargetSets:      ex.TargetSets,
			TargetRepMin:    ex.TargetRepMin,
			TargetRepMax:    ex.TargetRepMax,
			TargetRIR:       ex.TargetRIR,
			RestSec:         ex.RestSec,
			ClientUpdatedAt: patchTime(ex.ClientUpdatedAt, now),
			Sets:            []workoutsvc.SetInput{},
		}
		for j, setIn := range ex.Sets {
			setParent := ex.ID
			if setIn.WorkoutExerciseID != nil {
				setParent = *setIn.WorkoutExerciseID
			}
			setIndex := int64(j)
			if setIn.SetIndex != nil {
				setIndex = *setIn.SetIndex
			}
			setType := models.SetTypeWorking
			if setIn.SetType != nil && strings.TrimSpace(*setIn.SetType) != "" {
				setType = *setIn.SetType
			}
			converted.Sets = append(converted.Sets, workoutsvc.SetInput{
				ID:                setIn.ID,
				WorkoutExerciseID: setParent,
				SetIndex:          setIndex,
				SetType:           setType,
				WeightKg:          setIn.WeightKg,
				Reps:              setIn.Reps,
				RIR:               setIn.RIR,
				CompletedAt:       setIn.CompletedAt,
				ClientUpdatedAt:   patchTime(setIn.ClientUpdatedAt, now),
			})
		}
		out = append(out, converted)
	}

	return out
}

func convertStepPatches(list []StepPatch, workoutID uuid.UUID, now time.Time) ([]workoutsvc.StepInput, map[string][]string) {
	fields := map[string][]string{}
	out := make([]workoutsvc.StepInput, 0, len(list))
	for i, step := range list {
		parentID := workoutID
		if step.WorkoutID != nil {
			parentID = *step.WorkoutID
		}
		stepIndex := int64(i)
		if step.StepIndex != nil {
			stepIndex = *step.StepIndex
		}
		targetValue := 0.0
		if step.TargetValue == nil {
			fields[fmt.Sprintf("workout.endurance_steps.%d.target_value", i)] = []string{"The target value field is required."}
		} else {
			targetValue = *step.TargetValue
		}
		out = append(out, workoutsvc.StepInput{
			ID:              step.ID,
			WorkoutID:       parentID,
			StepIndex:       stepIndex,
			StepType:        step.StepType,
			TargetType:      step.TargetType,
			TargetValue:     targetValue,
			PaceMinSecKm:    step.PaceMinSecKm,
			PaceMaxSecKm:    step.PaceMaxSecKm,
			HRZone:          step.HRZone,
			ClientUpdatedAt: patchTime(step.ClientUpdatedAt, now),
		})
	}

	return out, fields
}

func convertLegPatches(list []LegPatch, workoutID uuid.UUID, now time.Time) []workoutsvc.LegInput {
	out := make([]workoutsvc.LegInput, 0, len(list))
	for i, leg := range list {
		parentID := workoutID
		if leg.WorkoutID != nil {
			parentID = *leg.WorkoutID
		}
		legIndex := int64(i)
		if leg.LegIndex != nil {
			legIndex = *leg.LegIndex
		}
		out = append(out, workoutsvc.LegInput{
			ID:                leg.ID,
			WorkoutID:         parentID,
			LegIndex:          legIndex,
			Discipline:        leg.Discipline,
			TransitionTimeSec: leg.TransitionTimeSec,
			ClientUpdatedAt:   patchTime(leg.ClientUpdatedAt, now),
		})
	}

	return out
}
