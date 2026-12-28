package routes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/date"
	"uuid"

	"app/models"
	"app/services"
	"app/services/guardrails"
	"app/services/planauthoring"
	"app/services/progression"
	"app/services/trainingblocks"
	workoutsvc "app/services/workouts"
)

// Coach write tools (issue #50, SPEC §3.5 "Coach Actions"). Every
// handler here is a thin translation layer over the planauthoring
// service (services.From(ctx).PlanAuthoring) — the deep module
// the REST workout endpoints and the web plan editor also use:
// it owns atomic whole-block saves, the partial-workout merge,
// canonical structural validation, the guardrail check on the
// reconciled state, and override bookkeeping. This file adds
// only MCP-shaped input parsing (wire strings into typed patch
// values) and error/output rendering.
//
// Guardrail contract: error-severity violations reject the write
// (the whole tool call, for create_training_block) unless the
// caller passes a non-empty override_reason (top level or inside
// the spec/workout, mirroring the REST payloads). A non-empty
// override reason is recorded in each written workout's notes as
// "Guardrail override: <reason>" so the audit trail lives on the
// plan itself. Warning-severity violations never block; they are
// returned in guardrail_warnings alongside the successful result.
//
// Input shapes mirror the OpenAPI upsert contracts
// (TrainingBlockUpsertRequest and WorkoutUpsertRequest, with
// nested workout_exercises/workout_sets, endurance_steps, and
// brick_legs) with MCP-friendly defaults: an omitted
// client_updated_at defaults to the server receipt time (one "now"
// per call, so a block and its workouts share a write time),
// omitted parent ids on nested children default to their
// container, and omitted indexes default to array position.
//
// upsert_planned_workout additionally merges into an existing
// workout: fields left out (absent or null) keep their stored
// values, nested collections left out keep the stored children,
// an empty array clears a collection, and an empty string clears
// a nullable text/date/UUID field. That makes "reschedule this
// workout" a one-field call, while a full workout payload still
// replaces the aggregate exactly like REST. New workouts require
// discipline and title; status defaults to planned.

// Enum membership for the block spec is checked here (string
// wire input); workout enum/range validation is the
// planauthoring service's canonical check.
var (
	writeDisciplines   = []string{models.DisciplineLift, models.DisciplineRun, models.DisciplineBike, models.DisciplineSwim, models.DisciplineBrick}
	writeBlockStatuses = []string{models.TrainingBlockStatusPlanned, models.TrainingBlockStatusActive, models.TrainingBlockStatusCompleted, models.TrainingBlockStatusArchived}
)

// --- create_training_block ---

type createTrainingBlockInput struct {
	Spec           createTrainingBlockSpec `json:"spec" jsonschema:"the training block plus its planned workouts, mirroring the REST training-block and workout upsert shapes"`
	OverrideReason *string                 `json:"override_reason,omitempty" jsonschema:"non-empty reason recorded in each written workout's notes that allows the write despite guardrail errors (weekly ramp, deload cadence); warnings always pass through"`
}

type createTrainingBlockSpec struct {
	ID              string              `json:"id" jsonschema:"training block UUID (client-generated)"`
	Name            string              `json:"name" jsonschema:"block name, e.g. Base Building — Hybrid"`
	Goal            *string             `json:"goal,omitempty" jsonschema:"block goal in free text, omitted or empty means null"`
	DisciplineFocus *string             `json:"discipline_focus,omitempty" jsonschema:"lift, run, bike, swim, or brick; omitted means a hybrid block"`
	StartDate       *string             `json:"start_date,omitempty" jsonschema:"first scheduled day, YYYY-MM-DD; omitted or empty means null"`
	EndDate         *string             `json:"end_date,omitempty" jsonschema:"last scheduled day, YYYY-MM-DD; omitted or empty means null"`
	Status          *string             `json:"status,omitempty" jsonschema:"planned, active, completed, or archived; default planned"`
	ClientUpdatedAt *string             `json:"client_updated_at,omitempty" jsonschema:"RFC 3339 client write time used for last-write-wins; default server receipt time"`
	Workouts        []workoutWriteInput `json:"workouts,omitempty" jsonschema:"planned workouts created with the block in one all-or-nothing transaction; block_id may be omitted (defaults to this block)"`
	OverrideReason  *string             `json:"override_reason,omitempty" jsonschema:"guardrails override reason, also accepted here inside the spec mirroring the REST payloads"`
}

type createTrainingBlockOutput struct {
	Block             blockWriteOutput     `json:"block" jsonschema:"the training block after the write"`
	Workouts          []workoutWriteOutput `json:"workouts" jsonschema:"the block's planned workouts after the write, in spec order"`
	Created           bool                 `json:"created" jsonschema:"whether the block row was newly created (false for a superseded or replaced write)"`
	GuardrailWarnings []violationOutput    `json:"guardrail_warnings" jsonschema:"advisory guardrail warnings from the write (empty when none); errors reject instead of returning here"`
}

// --- upsert_planned_workout ---

type upsertPlannedWorkoutInput struct {
	Workout        workoutWriteInput `json:"workout" jsonschema:"the workout to add, reschedule, or edit, mirroring the REST workout upsert shape"`
	OverrideReason *string           `json:"override_reason,omitempty" jsonschema:"non-empty reason recorded in the workout's notes that allows the write despite guardrail errors; warnings always pass through"`
}

type upsertPlannedWorkoutOutput struct {
	Workout           workoutWriteOutput `json:"workout" jsonschema:"the workout after the write"`
	Created           bool               `json:"created" jsonschema:"whether the workout row was newly created"`
	GuardrailWarnings []violationOutput  `json:"guardrail_warnings" jsonschema:"advisory guardrail warnings from the write (empty when none); errors reject instead of returning here"`
}

// workoutWriteInput mirrors WorkoutUpsertRequest. Pointer fields
// distinguish "left out" (keep the stored value when editing) from
// an explicit value; for nullable text, date, and UUID fields an
// explicit empty string clears the value.
type workoutWriteInput struct {
	ID            string  `json:"id" jsonschema:"workout UUID (client-generated)"`
	BlockID       *string `json:"block_id,omitempty" jsonschema:"training block UUID; omitted keeps the stored block (create_training_block defaults it to its block), empty string clears it"`
	Discipline    *string `json:"discipline,omitempty" jsonschema:"lift, run, bike, swim, or brick; required for a new workout, omitted keeps the stored discipline"`
	Title         *string `json:"title,omitempty" jsonschema:"workout title; required for a new workout, omitted keeps the stored title"`
	ScheduledDate *string `json:"scheduled_date,omitempty" jsonschema:"scheduled day, YYYY-MM-DD; omitted keeps the stored date, empty string clears it (send only id and scheduled_date to reschedule)"`
	Status        *string `json:"status,omitempty" jsonschema:"planned, completed, or skipped; new workouts default to planned, omitted keeps the stored status"`

	StartedAt      *string  `json:"started_at,omitempty" jsonschema:"RFC 3339 start timestamp; omitted keeps the stored value, empty string clears it"`
	EndedAt        *string  `json:"ended_at,omitempty" jsonschema:"RFC 3339 end timestamp; omitted keeps the stored value, empty string clears it"`
	DurationSec    *int64   `json:"duration_sec,omitempty" jsonschema:"elapsed seconds, at least 0; omitted keeps the stored value"`
	RPE            *float64 `json:"rpe,omitempty" jsonschema:"rating of perceived exertion, 1 to 10; omitted keeps the stored value"`
	Notes          *string  `json:"notes,omitempty" jsonschema:"free-form session notes; omitted keeps the stored notes, empty string clears them"`
	FuelingNotes   *string  `json:"fueling_notes,omitempty" jsonschema:"fueling notes; omitted keeps the stored value, empty string clears it"`
	ExternalSource *string  `json:"external_source,omitempty" jsonschema:"external origin (e.g. strava); omitted keeps the stored value, empty string clears it"`
	ExternalID     *string  `json:"external_id,omitempty" jsonschema:"id in the external system; omitted keeps the stored value, empty string clears it"`
	ShoeID         *string  `json:"shoe_id,omitempty" jsonschema:"shoe UUID; omitted keeps the stored shoe, empty string clears it"`

	SwimPoolLengthM      *float64 `json:"swim_pool_length_m,omitempty" jsonschema:"pool length in metres (m), greater than 0; omitted keeps the stored value"`
	SwimEnvironment      *string  `json:"swim_environment,omitempty" jsonschema:"pool or open_water; omitted keeps the stored value, empty string clears it"`
	SwimPaceSecPer100m   *float64 `json:"swim_pace_sec_per_100m,omitempty" jsonschema:"swim pace in seconds per 100 metres (sec/100m), greater than 0; omitted keeps the stored value"`
	BikeAvgPowerW        *float64 `json:"bike_avg_power_w,omitempty" jsonschema:"average bike power in watts, at least 0; omitted keeps the stored value"`
	BikeNormalizedPowerW *float64 `json:"bike_normalized_power_w,omitempty" jsonschema:"normalized bike power in watts, at least 0; omitted keeps the stored value"`
	BikeAvgCadenceRpm    *float64 `json:"bike_avg_cadence_rpm,omitempty" jsonschema:"average bike cadence in rpm, at least 0; omitted keeps the stored value"`
	BikeEnvironment      *string  `json:"bike_environment,omitempty" jsonschema:"indoor or outdoor; omitted keeps the stored value, empty string clears it"`
	BikeTSS              *float64 `json:"bike_tss,omitempty" jsonschema:"bike training stress score (TSS), at least 0; omitted keeps the stored value"`

	WorkoutExercises *[]exerciseWriteInput `json:"workout_exercises,omitempty" jsonschema:"exercise slots with their sets; omitted keeps the stored slots, an empty array removes them"`
	EnduranceSteps   *[]stepWriteInput     `json:"endurance_steps,omitempty" jsonschema:"structured endurance steps; omitted keeps the stored steps, an empty array removes them"`
	BrickLegs        *[]legWriteInput      `json:"brick_legs,omitempty" jsonschema:"ordered brick legs (bike then run); omitted keeps the stored legs, an empty array removes them"`
	ClientUpdatedAt  *string               `json:"client_updated_at,omitempty" jsonschema:"RFC 3339 client write time used for last-write-wins; default server receipt time"`
	OverrideReason   *string               `json:"override_reason,omitempty" jsonschema:"guardrails override reason, also accepted here inside the workout mirroring the REST payload"`
}

type exerciseWriteInput struct {
	ID              string          `json:"id" jsonschema:"workout-exercise slot UUID"`
	WorkoutID       *string         `json:"workout_id,omitempty" jsonschema:"parent workout UUID; omitted defaults to the containing workout"`
	ExerciseID      string          `json:"exercise_id" jsonschema:"exercise library UUID"`
	OrderIndex      *int64          `json:"order_index,omitempty" jsonschema:"slot order, at least 0; default position in the array"`
	SupersetGroup   *string         `json:"superset_group,omitempty" jsonschema:"superset group label, null when not in a superset"`
	TargetSets      *int64          `json:"target_sets,omitempty" jsonschema:"planned working sets, at least 0"`
	TargetRepMin    *int64          `json:"target_rep_min,omitempty" jsonschema:"planned rep range minimum, at least 0"`
	TargetRepMax    *int64          `json:"target_rep_max,omitempty" jsonschema:"planned rep range maximum, at least the minimum"`
	TargetRIR       *float64        `json:"target_rir,omitempty" jsonschema:"planned reps in reserve, at least 0"`
	RestSec         *int64          `json:"rest_sec,omitempty" jsonschema:"prescribed rest in seconds, at least 0"`
	WorkoutSets     []setWriteInput `json:"workout_sets,omitempty" jsonschema:"sets under this slot; omitted means no sets yet (planned targets only)"`
	ClientUpdatedAt *string         `json:"client_updated_at,omitempty" jsonschema:"RFC 3339 client write time; default server receipt time"`
}

type setWriteInput struct {
	ID                string   `json:"id" jsonschema:"set UUID"`
	WorkoutExerciseID *string  `json:"workout_exercise_id,omitempty" jsonschema:"parent slot UUID; omitted defaults to the containing slot"`
	SetIndex          *int64   `json:"set_index,omitempty" jsonschema:"set order, at least 0; default position in the array"`
	SetType           *string  `json:"set_type,omitempty" jsonschema:"warmup, working, drop, or partial; default working"`
	WeightKg          *float64 `json:"weight_kg,omitempty" jsonschema:"load in kilograms (kg), at least 0; null for bodyweight sets"`
	Reps              *int64   `json:"reps,omitempty" jsonschema:"repetitions, at least 0"`
	RIR               *float64 `json:"rir,omitempty" jsonschema:"reps in reserve, at least 0"`
	CompletedAt       *string  `json:"completed_at,omitempty" jsonschema:"RFC 3339 when the set was performed; omitted means planned only"`
	ClientUpdatedAt   *string  `json:"client_updated_at,omitempty" jsonschema:"RFC 3339 client write time; default server receipt time"`
}

type stepWriteInput struct {
	ID              string   `json:"id" jsonschema:"endurance step UUID"`
	WorkoutID       *string  `json:"workout_id,omitempty" jsonschema:"parent workout UUID; omitted defaults to the containing workout"`
	StepIndex       *int64   `json:"step_index,omitempty" jsonschema:"step order, at least 0; default position in the array"`
	StepType        string   `json:"step_type" jsonschema:"warmup, interval, recovery, steady, or cooldown"`
	TargetType      string   `json:"target_type" jsonschema:"time (target_value in seconds) or distance (target_value in metres)"`
	TargetValue     *float64 `json:"target_value" jsonschema:"target in seconds when target_type is time, in metres (m) when distance"`
	PaceMinSecKm    *int64   `json:"pace_min_sec_km,omitempty" jsonschema:"fastest target pace in seconds per kilometre (sec/km), at least 0"`
	PaceMaxSecKm    *int64   `json:"pace_max_sec_km,omitempty" jsonschema:"slowest target pace in seconds per kilometre (sec/km), at least the minimum"`
	HRZone          *string  `json:"hr_zone,omitempty" jsonschema:"heart-rate zone label"`
	ClientUpdatedAt *string  `json:"client_updated_at,omitempty" jsonschema:"RFC 3339 client write time; default server receipt time"`
}

type legWriteInput struct {
	ID                string  `json:"id" jsonschema:"brick leg UUID"`
	WorkoutID         *string `json:"workout_id,omitempty" jsonschema:"parent workout UUID; omitted defaults to the containing workout"`
	LegIndex          *int64  `json:"leg_index,omitempty" jsonschema:"leg order (0 bike, 1 run); default position in the array"`
	Discipline        string  `json:"discipline" jsonschema:"bike for leg_index 0, run for leg_index 1"`
	TransitionTimeSec *int64  `json:"transition_time_sec,omitempty" jsonschema:"transition into this leg in seconds, at least 0"`
	ClientUpdatedAt   *string `json:"client_updated_at,omitempty" jsonschema:"RFC 3339 client write time; default server receipt time"`
}

// --- suggest_progression ---

type suggestProgressionInput struct {
	ExerciseID string `json:"exercise_id" jsonschema:"exercise library UUID"`
}

type suggestProgressionOutput struct {
	ExerciseID        string   `json:"exercise_id" jsonschema:"exercise library UUID"`
	ExerciseName      string   `json:"exercise_name" jsonschema:"exercise library name"`
	CurrentWeightKg   *float64 `json:"current_weight_kg" jsonschema:"heaviest working load in the most recent performed session, in kilograms (kg), null with no load history"`
	CurrentReps       *int64   `json:"current_reps" jsonschema:"last reps achieved at the current load, null with no history"`
	SuggestedWeightKg *float64 `json:"suggested_weight_kg" jsonschema:"next-session load in kilograms (kg), null for bodyweight work or with no history"`
	SuggestedRepMin   int64    `json:"suggested_rep_min" jsonschema:"next-session rep target minimum"`
	SuggestedRepMax   int64    `json:"suggested_rep_max" jsonschema:"next-session rep target maximum"`
	SuggestedRIR      float64  `json:"suggested_rir" jsonschema:"next-session target reps in reserve"`
	Rationale         string   `json:"rationale" jsonschema:"one-sentence explanation of the suggestion"`
	HasHistory        bool     `json:"has_history" jsonschema:"whether any working sets were ever performed for this exercise"`
}

// --- shared write outputs ---

type violationOutput struct {
	Rule       string   `json:"rule" jsonschema:"guardrail rule identifier"`
	Severity   string   `json:"severity" jsonschema:"error or warning"`
	Message    string   `json:"message" jsonschema:"human-readable finding"`
	WorkoutIDs []string `json:"workout_ids" jsonschema:"workout UUIDs the finding names"`
}

func violationViews(violations []guardrails.Violation) []violationOutput {
	out := make([]violationOutput, 0, len(violations))
	for _, v := range violations {
		ids := make([]string, 0, len(v.WorkoutIDs))
		for _, id := range v.WorkoutIDs {
			ids = append(ids, id.String())
		}
		out = append(out, violationOutput{
			Rule:       v.Rule,
			Severity:   v.Severity,
			Message:    v.Message,
			WorkoutIDs: ids,
		})
	}

	return out
}

type blockWriteOutput struct {
	ID              string     `json:"id" jsonschema:"training block UUID"`
	Name            string     `json:"name" jsonschema:"block name"`
	Goal            *string    `json:"goal" jsonschema:"block goal, null when unset"`
	DisciplineFocus *string    `json:"discipline_focus" jsonschema:"lift, run, bike, swim, or brick, null for a hybrid block"`
	StartDate       *string    `json:"start_date" jsonschema:"block start date, YYYY-MM-DD, null when unset"`
	EndDate         *string    `json:"end_date" jsonschema:"block end date, YYYY-MM-DD, null when unset"`
	Status          string     `json:"status" jsonschema:"planned, active, completed, or archived"`
	CreatedAt       time.Time  `json:"created_at" jsonschema:"server creation timestamp"`
	UpdatedAt       time.Time  `json:"updated_at" jsonschema:"server last-write timestamp"`
	DeletedAt       *time.Time `json:"deleted_at" jsonschema:"soft-delete tombstone, null while live"`
	ClientUpdatedAt time.Time  `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

func blockWriteView(row models.TrainingBlock) blockWriteOutput {
	return blockWriteOutput{
		ID:              row.ID.String(),
		Name:            row.Name,
		Goal:            row.Goal,
		DisciplineFocus: row.DisciplineFocus,
		StartDate:       toolDateString(row.StartDate),
		EndDate:         toolDateString(row.EndDate),
		Status:          row.Status,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

type setWriteOutput struct {
	ID                string     `json:"id" jsonschema:"set UUID"`
	WorkoutExerciseID string     `json:"workout_exercise_id" jsonschema:"parent slot UUID"`
	SetIndex          int64      `json:"set_index" jsonschema:"set order within the slot"`
	SetType           string     `json:"set_type" jsonschema:"warmup, working, drop, or partial"`
	WeightKg          *float64   `json:"weight_kg" jsonschema:"load in kilograms (kg), null for bodyweight sets"`
	Reps              *int64     `json:"reps" jsonschema:"repetitions, null when unperformed"`
	RIR               *float64   `json:"rir" jsonschema:"reps in reserve, null when not logged"`
	CompletedAt       *time.Time `json:"completed_at" jsonschema:"when the set was performed, null when planned only"`
	ClientUpdatedAt   time.Time  `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

type exerciseWriteOutput struct {
	ID              string           `json:"id" jsonschema:"workout-exercise slot UUID"`
	WorkoutID       string           `json:"workout_id" jsonschema:"parent workout UUID"`
	ExerciseID      string           `json:"exercise_id" jsonschema:"exercise library UUID"`
	OrderIndex      int64            `json:"order_index" jsonschema:"slot order within the workout"`
	SupersetGroup   *string          `json:"superset_group" jsonschema:"superset group label, null when not in a superset"`
	TargetSets      *int64           `json:"target_sets" jsonschema:"planned working sets, null when unset"`
	TargetRepMin    *int64           `json:"target_rep_min" jsonschema:"planned rep range minimum, null when unset"`
	TargetRepMax    *int64           `json:"target_rep_max" jsonschema:"planned rep range maximum, null when unset"`
	TargetRIR       *float64         `json:"target_rir" jsonschema:"planned reps in reserve, null when unset"`
	RestSec         *int64           `json:"rest_sec" jsonschema:"prescribed rest in seconds, null when unset"`
	WorkoutSets     []setWriteOutput `json:"workout_sets" jsonschema:"sets under this slot, in set_index order"`
	ClientUpdatedAt time.Time        `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

type stepWriteOutput struct {
	ID              string    `json:"id" jsonschema:"endurance step UUID"`
	WorkoutID       string    `json:"workout_id" jsonschema:"parent workout UUID"`
	StepIndex       int64     `json:"step_index" jsonschema:"step order within the workout"`
	StepType        string    `json:"step_type" jsonschema:"warmup, interval, recovery, steady, or cooldown"`
	TargetType      string    `json:"target_type" jsonschema:"time (target_value in seconds) or distance (target_value in metres)"`
	TargetValue     float64   `json:"target_value" jsonschema:"target in seconds when target_type is time, in metres (m) when distance"`
	PaceMinSecKm    *int64    `json:"pace_min_sec_km" jsonschema:"fastest target pace in seconds per kilometre (sec/km), null when unstructured"`
	PaceMaxSecKm    *int64    `json:"pace_max_sec_km" jsonschema:"slowest target pace in seconds per kilometre (sec/km), null when unstructured"`
	HRZone          *string   `json:"hr_zone" jsonschema:"heart-rate zone label, null when unset"`
	ClientUpdatedAt time.Time `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

type legWriteOutput struct {
	ID                string    `json:"id" jsonschema:"brick leg UUID"`
	WorkoutID         string    `json:"workout_id" jsonschema:"parent workout UUID"`
	LegIndex          int64     `json:"leg_index" jsonschema:"leg order within the brick workout"`
	Discipline        string    `json:"discipline" jsonschema:"bike or run"`
	TransitionTimeSec *int64    `json:"transition_time_sec" jsonschema:"transition into this leg in seconds, null when not recorded"`
	ClientUpdatedAt   time.Time `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

type workoutWriteOutput struct {
	ID             string     `json:"id" jsonschema:"workout UUID"`
	BlockID        *string    `json:"block_id" jsonschema:"training block UUID, null when unassigned"`
	Discipline     string     `json:"discipline" jsonschema:"lift, run, bike, swim, or brick"`
	Title          string     `json:"title" jsonschema:"workout title"`
	ScheduledDate  *string    `json:"scheduled_date" jsonschema:"scheduled date, YYYY-MM-DD, null when unscheduled"`
	Status         string     `json:"status" jsonschema:"planned, completed, or skipped"`
	StartedAt      *time.Time `json:"started_at" jsonschema:"when the workout started, null when not recorded"`
	EndedAt        *time.Time `json:"ended_at" jsonschema:"when the workout ended, null when not recorded"`
	DurationSec    *int64     `json:"duration_sec" jsonschema:"duration in seconds, null when not recorded"`
	RPE            *float64   `json:"rpe" jsonschema:"rating of perceived exertion (1-10), null when not recorded"`
	Notes          *string    `json:"notes" jsonschema:"workout notes, null when none"`
	FuelingNotes   *string    `json:"fueling_notes" jsonschema:"fueling notes, null when none"`
	ExternalSource *string    `json:"external_source" jsonschema:"external origin, null for workouts created in Toro"`
	ExternalID     *string    `json:"external_id" jsonschema:"id in the external system, null when none"`
	ShoeID         *string    `json:"shoe_id" jsonschema:"shoe UUID, null when unassigned"`

	SwimPoolLengthM      *float64 `json:"swim_pool_length_m" jsonschema:"swim pool length in metres (m), null for open water or non-swim"`
	SwimEnvironment      *string  `json:"swim_environment" jsonschema:"pool or open_water, null when not recorded"`
	SwimPaceSecPer100m   *float64 `json:"swim_pace_sec_per_100m" jsonschema:"swim pace in seconds per 100 metres (sec/100m), null when not recorded"`
	BikeAvgPowerW        *float64 `json:"bike_avg_power_w" jsonschema:"average bike power in watts, null when not recorded"`
	BikeNormalizedPowerW *float64 `json:"bike_normalized_power_w" jsonschema:"normalized bike power in watts, null when not recorded"`
	BikeAvgCadenceRpm    *float64 `json:"bike_avg_cadence_rpm" jsonschema:"average bike cadence in rpm, null when not recorded"`
	BikeEnvironment      *string  `json:"bike_environment" jsonschema:"indoor or outdoor, null when not recorded"`
	BikeTSS              *float64 `json:"bike_tss" jsonschema:"bike training stress score (TSS), null when not recorded"`

	WorkoutExercises []exerciseWriteOutput `json:"workout_exercises" jsonschema:"exercise slots with their sets, in slot order (empty for endurance workouts)"`
	EnduranceSteps   []stepWriteOutput     `json:"endurance_steps" jsonschema:"structured endurance steps in order (empty for lift workouts)"`
	BrickLegs        []legWriteOutput      `json:"brick_legs" jsonschema:"brick legs in order (empty unless the workout is a brick)"`
	CreatedAt        time.Time             `json:"created_at" jsonschema:"server creation timestamp"`
	UpdatedAt        time.Time             `json:"updated_at" jsonschema:"server last-write timestamp"`
	DeletedAt        *time.Time            `json:"deleted_at" jsonschema:"soft-delete tombstone, null while live"`
	ClientUpdatedAt  time.Time             `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

func workoutWriteView(row models.Workout) workoutWriteOutput {
	exercises := make([]exerciseWriteOutput, 0, len(row.WorkoutExercises))
	for _, slot := range row.WorkoutExercises {
		sets := make([]setWriteOutput, 0, len(slot.WorkoutSets))
		for _, set := range slot.WorkoutSets {
			sets = append(sets, setWriteOutput{
				ID:                set.ID.String(),
				WorkoutExerciseID: set.WorkoutExerciseID.String(),
				SetIndex:          set.SetIndex,
				SetType:           set.SetType,
				WeightKg:          set.WeightKg,
				Reps:              set.Reps,
				RIR:               set.RIR,
				CompletedAt:       set.CompletedAt,
				ClientUpdatedAt:   set.ClientUpdatedAt,
			})
		}
		exercises = append(exercises, exerciseWriteOutput{
			ID:              slot.ID.String(),
			WorkoutID:       slot.WorkoutID.String(),
			ExerciseID:      slot.ExerciseID.String(),
			OrderIndex:      slot.OrderIndex,
			SupersetGroup:   slot.SupersetGroup,
			TargetSets:      slot.TargetSets,
			TargetRepMin:    slot.TargetRepMin,
			TargetRepMax:    slot.TargetRepMax,
			TargetRIR:       slot.TargetRIR,
			RestSec:         slot.RestSec,
			WorkoutSets:     sets,
			ClientUpdatedAt: slot.ClientUpdatedAt,
		})
	}
	steps := make([]stepWriteOutput, 0, len(row.Steps))
	for _, step := range row.Steps {
		steps = append(steps, stepWriteOutput{
			ID:              step.ID.String(),
			WorkoutID:       step.WorkoutID.String(),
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
	legs := make([]legWriteOutput, 0, len(row.BrickLegs))
	for _, leg := range row.BrickLegs {
		legs = append(legs, legWriteOutput{
			ID:                leg.ID.String(),
			WorkoutID:         leg.WorkoutID.String(),
			LegIndex:          leg.LegIndex,
			Discipline:        leg.Discipline,
			TransitionTimeSec: leg.TransitionTimeSec,
			ClientUpdatedAt:   leg.ClientUpdatedAt,
		})
	}

	return workoutWriteOutput{
		ID:            row.ID.String(),
		BlockID:       toolUUIDString(row.BlockID),
		Discipline:    row.Discipline,
		Title:         row.Title,
		ScheduledDate: toolDateString(row.ScheduledDate),
		Status:        row.Status,

		StartedAt:      row.StartedAt,
		EndedAt:        row.EndedAt,
		DurationSec:    row.DurationSec,
		RPE:            row.RPE,
		Notes:          row.Notes,
		FuelingNotes:   row.FuelingNotes,
		ExternalSource: row.ExternalSource,
		ExternalID:     row.ExternalID,
		ShoeID:         toolUUIDString(row.ShoeID),

		SwimPoolLengthM:      row.SwimPoolLengthM,
		SwimEnvironment:      row.SwimEnvironment,
		SwimPaceSecPer100m:   row.SwimPaceSecPer100m,
		BikeAvgPowerW:        row.BikeAvgPowerW,
		BikeNormalizedPowerW: row.BikeNormalizedPowerW,
		BikeAvgCadenceRpm:    row.BikeAvgCadenceRpm,
		BikeEnvironment:      row.BikeEnvironment,
		BikeTSS:              row.BikeTSS,

		WorkoutExercises: exercises,
		EnduranceSteps:   steps,
		BrickLegs:        legs,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
		DeletedAt:        row.DeletedAt,
		ClientUpdatedAt:  row.ClientUpdatedAt,
	}
}

// --- handlers ---

// createTrainingBlock creates the block and every planned workout
// through the planauthoring service's atomic block save: any
// failure (validation, guardrails, database) rolls the whole spec
// back and nothing is half-created, and the guardrail verdict is
// one pass over the reconciled block.
func createTrainingBlock(ctx context.Context, _ *mcp.CallToolRequest, in createTrainingBlockInput) (*mcp.CallToolResult, createTrainingBlockOutput, error) {
	const tool = "create_training_block"
	now := time.Now().UTC()
	override := effectiveOverride(in.OverrideReason, in.Spec.OverrideReason)
	blockInput, blockID, err := convertBlockWrite(tool, in.Spec, now, override)
	if err != nil {
		return nil, createTrainingBlockOutput{}, err
	}

	workoutInputs := make([]workoutsvc.WorkoutInput, 0, len(in.Spec.Workouts))
	for _, w := range in.Spec.Workouts {
		patch, err := patchFromWriteInput(tool, w, now)
		if err != nil {
			return nil, createTrainingBlockOutput{}, err
		}
		patch.DefaultBlockID = &blockID
		patch.OverrideReason = effectiveOverride(in.OverrideReason, in.Spec.OverrideReason, w.OverrideReason)
		wi, err := services.From(ctx).PlanAuthoring.ResolveWorkoutPatch(patch, nil)
		if err != nil {
			return nil, createTrainingBlockOutput{}, writeToolError(tool, err)
		}
		workoutInputs = append(workoutInputs, wi)
	}

	result, err := services.From(ctx).PlanAuthoring.SaveBlock(ctx, planauthoring.BlockSave{
		Block:          blockInput,
		Workouts:       workoutInputs,
		OverrideReason: override,
	})
	if err != nil {
		return nil, createTrainingBlockOutput{}, writeToolError(tool, err)
	}

	workouts := make([]workoutWriteOutput, 0, len(result.Workouts))
	for _, row := range result.Workouts {
		workouts = append(workouts, workoutWriteView(row))
	}

	return nil, createTrainingBlockOutput{
		Block:             blockWriteView(result.Block),
		Workouts:          workouts,
		Created:           result.Created,
		GuardrailWarnings: violationViews(result.Warnings),
	}, nil
}

// upsertPlannedWorkout adds a new workout or merges into an
// existing one (see the file doc for the merge rules), through
// the planauthoring service's patch write. Guardrail errors
// reject unless an override_reason is present; warnings ride
// back alongside the saved workout.
func upsertPlannedWorkout(ctx context.Context, _ *mcp.CallToolRequest, in upsertPlannedWorkoutInput) (*mcp.CallToolResult, upsertPlannedWorkoutOutput, error) {
	const tool = "upsert_planned_workout"
	now := time.Now().UTC()
	patch, err := patchFromWriteInput(tool, in.Workout, now)
	if err != nil {
		return nil, upsertPlannedWorkoutOutput{}, err
	}
	patch.OverrideReason = effectiveOverride(in.OverrideReason, in.Workout.OverrideReason)

	saved, created, warnings, err := services.From(ctx).PlanAuthoring.PatchWorkout(ctx, patch)
	if err != nil {
		return nil, upsertPlannedWorkoutOutput{}, writeToolError(tool, err)
	}

	return nil, upsertPlannedWorkoutOutput{
		Workout:           workoutWriteView(saved),
		Created:           created,
		GuardrailWarnings: violationViews(warnings),
	}, nil
}

// suggestProgression returns the shared progression service's
// next-session suggestion for one exercise, in the REST
// progression endpoint's shape.
func suggestProgression(ctx context.Context, _ *mcp.CallToolRequest, in suggestProgressionInput) (*mcp.CallToolResult, suggestProgressionOutput, error) {
	const tool = "suggest_progression"
	id, err := parseToolUUID(tool, "exercise_id", in.ExerciseID)
	if err != nil {
		return nil, suggestProgressionOutput{}, err
	}

	result, err := services.From(ctx).Progression.ForExercise(ctx, id)
	if err != nil {
		if errors.Is(err, progression.ErrNotFound) {
			return nil, suggestProgressionOutput{}, fmt.Errorf("%s: no exercise with that id %s", tool, id)
		}

		return nil, suggestProgressionOutput{}, writeToolError(tool, err)
	}
	s := result.Suggestion

	return nil, suggestProgressionOutput{
		ExerciseID:        result.ExerciseID.String(),
		ExerciseName:      result.ExerciseName,
		CurrentWeightKg:   s.CurrentWeightKg,
		CurrentReps:       s.CurrentReps,
		SuggestedWeightKg: s.WeightKg,
		SuggestedRepMin:   s.RepMin,
		SuggestedRepMax:   s.RepMax,
		SuggestedRIR:      s.TargetRIR,
		Rationale:         s.Reason,
		HasHistory:        s.HasHistory,
	}, nil
}

// --- conversion helpers ---

// effectiveOverride returns the first non-empty override reason
// among the layers the caller supplied (tool argument, then spec
// or workout field), trimmed for the notes audit line and for the
// service check, which treats whitespace-only as absent.
func effectiveOverride(values ...*string) string {
	for _, v := range values {
		if v != nil && strings.TrimSpace(*v) != "" {
			return strings.TrimSpace(*v)
		}
	}

	return ""
}

// writeToolError renders a service failure as the tool error the
// agent acts on: guardrail blocks name every blocking violation
// and point at override_reason, reference validation names the
// offending fields, and anything else is wrapped with the tool
// name. All three reach the caller as MCP tool errors, never 500s.
func writeToolError(tool string, err error) error {
	var guardrailErr *guardrails.Error
	if errors.As(err, &guardrailErr) {
		parts := make([]string, 0, len(guardrailErr.Violations))
		for _, v := range guardrailErr.Violations {
			ids := make([]string, 0, len(v.WorkoutIDs))
			for _, id := range v.WorkoutIDs {
				ids = append(ids, id.String())
			}
			parts = append(parts, fmt.Sprintf("%s (%s): %s (workouts: %s)", v.Rule, v.Severity, v.Message, strings.Join(ids, ", ")))
		}

		return fmt.Errorf("%s: coaching guardrails rejected the write: %s. Fix the plan or retry with override_reason set to a non-empty reason", tool, strings.Join(parts, "; "))
	}

	var validationErr *workoutsvc.ValidationError
	if errors.As(err, &validationErr) {
		return fmt.Errorf("%s: validation failed: %s", tool, renderValidationFields(validationErr.Fields))
	}

	var authoringErr *planauthoring.ValidationError
	if errors.As(err, &authoringErr) {
		return fmt.Errorf("%s: validation failed: %s", tool, renderValidationFields(authoringErr.Fields))
	}

	return fmt.Errorf("%s: %w", tool, err)
}

// renderValidationFields renders a field-errors map as sorted
// "field: message; field: message" text for tool errors.
func renderValidationFields(fields map[string][]string) string {
	names := make([]string, 0, len(fields))
	for field := range fields {
		names = append(names, field)
	}
	slices.Sort(names)
	parts := make([]string, 0, len(names))
	for _, field := range names {
		parts = append(parts, field+": "+strings.Join(fields[field], "; "))
	}

	return strings.Join(parts, "; ")
}

func checkWriteEnum(tool, field, value string, allowed []string) error {
	if !slices.Contains(allowed, value) {
		return fmt.Errorf("%s: invalid %s %q: want one of %s", tool, field, value, strings.Join(allowed, ", "))
	}

	return nil
}

// parseWriteTime resolves an optional RFC 3339 input field: an
// absent or empty value falls back, otherwise the parsed time.
func parseWriteTime(tool, field string, raw *string, fallback time.Time) (time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return fallback, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: invalid %s %q: want an RFC 3339 timestamp", tool, field, *raw)
	}

	return parsed, nil
}

// parseWriteOptionalTime resolves a nullable RFC 3339 input
// field: absent or empty means null.
func parseWriteOptionalTime(tool, field string, raw *string) (*time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	parsed, err := parseWriteTime(tool, field, raw, time.Time{})

	return &parsed, err
}

// parseWriteOptionalDate resolves a nullable YYYY-MM-DD input
// field: absent or empty means null.
func parseWriteOptionalDate(tool, field string, raw *string) (*date.Date, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	parsed, err := parseToolDate(tool, field, *raw)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}

// clearableString resolves a nullable text input the overlay
// rules use: shared by the caller only when the field was
// provided, an empty string clears to null.
func clearableString(raw *string) *string {
	if raw == nil || *raw == "" {
		return nil
	}

	return raw
}

// convertBlockWrite validates a block spec and resolves its
// service input. Status defaults to planned when omitted.
func convertBlockWrite(tool string, spec createTrainingBlockSpec, now time.Time, override string) (trainingblocks.Input, uuid.UUID, error) {
	id, err := parseToolUUID(tool, "spec.id", spec.ID)
	if err != nil {
		return trainingblocks.Input{}, uuid.UUID{}, err
	}
	if strings.TrimSpace(spec.Name) == "" {
		return trainingblocks.Input{}, uuid.UUID{}, fmt.Errorf("%s: invalid spec.name %q: want a non-empty name", tool, spec.Name)
	}
	status := models.TrainingBlockStatusPlanned
	if spec.Status != nil && strings.TrimSpace(*spec.Status) != "" {
		status = *spec.Status
		if err := checkWriteEnum(tool, "spec.status", status, writeBlockStatuses); err != nil {
			return trainingblocks.Input{}, uuid.UUID{}, err
		}
	}
	var focus *string
	if spec.DisciplineFocus != nil && *spec.DisciplineFocus != "" {
		if err := checkWriteEnum(tool, "spec.discipline_focus", *spec.DisciplineFocus, writeDisciplines); err != nil {
			return trainingblocks.Input{}, uuid.UUID{}, err
		}
		focus = spec.DisciplineFocus
	}
	startDate, err := parseWriteOptionalDate(tool, "spec.start_date", spec.StartDate)
	if err != nil {
		return trainingblocks.Input{}, uuid.UUID{}, err
	}
	endDate, err := parseWriteOptionalDate(tool, "spec.end_date", spec.EndDate)
	if err != nil {
		return trainingblocks.Input{}, uuid.UUID{}, err
	}
	if startDate != nil && endDate != nil && endDate.Before(*startDate) {
		return trainingblocks.Input{}, uuid.UUID{}, fmt.Errorf("%s: invalid spec dates %s to %s: end_date is before start_date", tool, *spec.StartDate, *spec.EndDate)
	}
	clientUpdatedAt, err := parseWriteTime(tool, "spec.client_updated_at", spec.ClientUpdatedAt, now)
	if err != nil {
		return trainingblocks.Input{}, uuid.UUID{}, err
	}

	return trainingblocks.Input{
		ID:              id,
		Name:            spec.Name,
		Goal:            clearableString(spec.Goal),
		DisciplineFocus: focus,
		StartDate:       startDate,
		EndDate:         endDate,
		Status:          status,
		ClientUpdatedAt: clientUpdatedAt,
		OverrideReason:  override,
	}, id, nil
}

// patchFromWriteInput parses one workout write payload into the
// planauthoring patch type. This is parsing only: presence
// semantics, collection defaults, the merge over any stored
// workout, and all validation live in the planauthoring service.
// Malformed UUID/date/timestamp strings fail here with the
// field named, as before.
func patchFromWriteInput(tool string, in workoutWriteInput, now time.Time) (planauthoring.WorkoutPatch, error) {
	id, err := parseToolUUID(tool, "workout.id", in.ID)
	if err != nil {
		return planauthoring.WorkoutPatch{}, err
	}

	patch := planauthoring.WorkoutPatch{
		ID:         id,
		Discipline: in.Discipline,
		Title:      in.Title,
		Status:     in.Status,

		DurationSec:    in.DurationSec,
		RPE:            in.RPE,
		Notes:          in.Notes,
		FuelingNotes:   in.FuelingNotes,
		ExternalSource: in.ExternalSource,
		ExternalID:     in.ExternalID,

		SwimPoolLengthM:      in.SwimPoolLengthM,
		SwimEnvironment:      in.SwimEnvironment,
		SwimPaceSecPer100m:   in.SwimPaceSecPer100m,
		BikeAvgPowerW:        in.BikeAvgPowerW,
		BikeNormalizedPowerW: in.BikeNormalizedPowerW,
		BikeAvgCadenceRpm:    in.BikeAvgCadenceRpm,
		BikeEnvironment:      in.BikeEnvironment,
		BikeTSS:              in.BikeTSS,

		Now: now,
	}
	if patch.BlockID, err = uuidPatch(tool, "workout.block_id", in.BlockID); err != nil {
		return planauthoring.WorkoutPatch{}, err
	}
	if patch.ScheduledDate, err = datePatch(tool, "workout.scheduled_date", in.ScheduledDate); err != nil {
		return planauthoring.WorkoutPatch{}, err
	}
	if patch.StartedAt, err = timePatch(tool, "workout.started_at", in.StartedAt); err != nil {
		return planauthoring.WorkoutPatch{}, err
	}
	if patch.EndedAt, err = timePatch(tool, "workout.ended_at", in.EndedAt); err != nil {
		return planauthoring.WorkoutPatch{}, err
	}
	if patch.ShoeID, err = uuidPatch(tool, "workout.shoe_id", in.ShoeID); err != nil {
		return planauthoring.WorkoutPatch{}, err
	}
	if in.WorkoutExercises != nil {
		exercises, err := exercisePatches(tool, *in.WorkoutExercises, now)
		if err != nil {
			return planauthoring.WorkoutPatch{}, err
		}
		patch.Exercises = &exercises
	}
	if in.EnduranceSteps != nil {
		steps, err := stepPatches(tool, *in.EnduranceSteps, now)
		if err != nil {
			return planauthoring.WorkoutPatch{}, err
		}
		patch.Steps = &steps
	}
	if in.BrickLegs != nil {
		legs, err := legPatches(tool, *in.BrickLegs, now)
		if err != nil {
			return planauthoring.WorkoutPatch{}, err
		}
		patch.Legs = &legs
	}
	if in.ClientUpdatedAt != nil {
		parsed, err := parseWriteTime(tool, "workout.client_updated_at", in.ClientUpdatedAt, now)
		if err != nil {
			return planauthoring.WorkoutPatch{}, err
		}
		patch.ClientUpdatedAt = &parsed
	}

	return patch, nil
}

// uuidPatch resolves a tri-state UUID input: absent stays absent
// (outer nil: keep/default), empty clears (inner nil), a value
// parses (inner non-nil).
func uuidPatch(tool, field string, raw *string) (**uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	if *raw == "" {
		var cleared *uuid.UUID

		return &cleared, nil
	}
	parsed, err := parseToolUUID(tool, field, *raw)
	if err != nil {
		return nil, err
	}
	inner := &parsed

	return &inner, nil
}

func datePatch(tool, field string, raw *string) (**date.Date, error) {
	if raw == nil {
		return nil, nil
	}
	parsed, err := parseWriteOptionalDate(tool, field, raw)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}

func timePatch(tool, field string, raw *string) (**time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	parsed, err := parseWriteOptionalTime(tool, field, raw)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}

// optionalParentPatch parses an optional nested parent id: absent
// or empty stays nil so the service defaults it to the container.
func optionalParentPatch(tool, field string, raw *string) (*uuid.UUID, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	parsed, err := parseToolUUID(tool, field, *raw)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}

// optionalClientTime parses an optional nested client timestamp.
func optionalClientTime(tool, field string, raw *string, now time.Time) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	parsed, err := parseWriteTime(tool, field, raw, now)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}

func exercisePatches(tool string, list []exerciseWriteInput, now time.Time) ([]planauthoring.ExercisePatch, error) {
	out := make([]planauthoring.ExercisePatch, 0, len(list))
	for i, ex := range list {
		prefix := fmt.Sprintf("workout.workout_exercises.%d.", i)
		slotID, err := parseToolUUID(tool, prefix+"id", ex.ID)
		if err != nil {
			return nil, err
		}
		exerciseID, err := parseToolUUID(tool, prefix+"exercise_id", ex.ExerciseID)
		if err != nil {
			return nil, err
		}
		parentID, err := optionalParentPatch(tool, prefix+"workout_id", ex.WorkoutID)
		if err != nil {
			return nil, err
		}
		clientUpdatedAt, err := optionalClientTime(tool, prefix+"client_updated_at", ex.ClientUpdatedAt, now)
		if err != nil {
			return nil, err
		}
		sets := make([]planauthoring.SetPatch, 0, len(ex.WorkoutSets))
		for j, setIn := range ex.WorkoutSets {
			setPrefix := prefix + fmt.Sprintf("workout_sets.%d.", j)
			setID, err := parseToolUUID(tool, setPrefix+"id", setIn.ID)
			if err != nil {
				return nil, err
			}
			setParent, err := optionalParentPatch(tool, setPrefix+"workout_exercise_id", setIn.WorkoutExerciseID)
			if err != nil {
				return nil, err
			}
			completedAt, err := parseWriteOptionalTime(tool, setPrefix+"completed_at", setIn.CompletedAt)
			if err != nil {
				return nil, err
			}
			setClientUpdatedAt, err := optionalClientTime(tool, setPrefix+"client_updated_at", setIn.ClientUpdatedAt, now)
			if err != nil {
				return nil, err
			}
			sets = append(sets, planauthoring.SetPatch{
				ID:                setID,
				WorkoutExerciseID: setParent,
				SetIndex:          setIn.SetIndex,
				SetType:           setIn.SetType,
				WeightKg:          setIn.WeightKg,
				Reps:              setIn.Reps,
				RIR:               setIn.RIR,
				CompletedAt:       completedAt,
				ClientUpdatedAt:   setClientUpdatedAt,
			})
		}
		out = append(out, planauthoring.ExercisePatch{
			ID:              slotID,
			WorkoutID:       parentID,
			ExerciseID:      exerciseID,
			OrderIndex:      ex.OrderIndex,
			SupersetGroup:   ex.SupersetGroup,
			TargetSets:      ex.TargetSets,
			TargetRepMin:    ex.TargetRepMin,
			TargetRepMax:    ex.TargetRepMax,
			TargetRIR:       ex.TargetRIR,
			RestSec:         ex.RestSec,
			Sets:            sets,
			ClientUpdatedAt: clientUpdatedAt,
		})
	}

	return out, nil
}

func stepPatches(tool string, list []stepWriteInput, now time.Time) ([]planauthoring.StepPatch, error) {
	out := make([]planauthoring.StepPatch, 0, len(list))
	for i, step := range list {
		prefix := fmt.Sprintf("workout.endurance_steps.%d.", i)
		stepID, err := parseToolUUID(tool, prefix+"id", step.ID)
		if err != nil {
			return nil, err
		}
		parentID, err := optionalParentPatch(tool, prefix+"workout_id", step.WorkoutID)
		if err != nil {
			return nil, err
		}
		clientUpdatedAt, err := optionalClientTime(tool, prefix+"client_updated_at", step.ClientUpdatedAt, now)
		if err != nil {
			return nil, err
		}
		out = append(out, planauthoring.StepPatch{
			ID:              stepID,
			WorkoutID:       parentID,
			StepIndex:       step.StepIndex,
			StepType:        step.StepType,
			TargetType:      step.TargetType,
			TargetValue:     step.TargetValue,
			PaceMinSecKm:    step.PaceMinSecKm,
			PaceMaxSecKm:    step.PaceMaxSecKm,
			HRZone:          step.HRZone,
			ClientUpdatedAt: clientUpdatedAt,
		})
	}

	return out, nil
}

func legPatches(tool string, list []legWriteInput, now time.Time) ([]planauthoring.LegPatch, error) {
	out := make([]planauthoring.LegPatch, 0, len(list))
	for i, leg := range list {
		prefix := fmt.Sprintf("workout.brick_legs.%d.", i)
		legID, err := parseToolUUID(tool, prefix+"id", leg.ID)
		if err != nil {
			return nil, err
		}
		parentID, err := optionalParentPatch(tool, prefix+"workout_id", leg.WorkoutID)
		if err != nil {
			return nil, err
		}
		clientUpdatedAt, err := optionalClientTime(tool, prefix+"client_updated_at", leg.ClientUpdatedAt, now)
		if err != nil {
			return nil, err
		}
		out = append(out, planauthoring.LegPatch{
			ID:                legID,
			WorkoutID:         parentID,
			LegIndex:          leg.LegIndex,
			Discipline:        leg.Discipline,
			TransitionTimeSec: leg.TransitionTimeSec,
			ClientUpdatedAt:   clientUpdatedAt,
		})
	}

	return out, nil
}
