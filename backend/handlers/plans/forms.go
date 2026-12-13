// Package plans holds the web plan editor handlers: the block list
// page, the week-by-week editor page, and the editor's JSON save.
//
// The save payload mirrors the REST upsert contracts
// (handlers/trainingblocks, handlers/workouts) so the editor state
// round-trips through the same shapes the iOS app and MCP tools
// use, but it is its own form set: the web editor saves a whole
// block plan in one request under the session guard, so the block,
// every planned workout with its exercises/steps, and any workout
// deletions travel together.
package plans

import (
	"context"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/models"
)

var (
	disciplines      = []string{models.DisciplineLift, models.DisciplineRun, models.DisciplineBike, models.DisciplineSwim, models.DisciplineBrick}
	blockStatuses    = []string{models.TrainingBlockStatusPlanned, models.TrainingBlockStatusActive, models.TrainingBlockStatusCompleted, models.TrainingBlockStatusArchived}
	workoutStatuses  = []string{models.WorkoutStatusPlanned, models.WorkoutStatusCompleted, models.WorkoutStatusSkipped}
	setTypes         = []string{models.SetTypeWarmup, models.SetTypeWorking, models.SetTypeDrop, models.SetTypePartial}
	stepTypes        = []string{models.StepTypeWarmup, models.StepTypeInterval, models.StepTypeRecovery, models.StepTypeSteady, models.StepTypeCooldown}
	targetTypes      = []string{models.TargetTypeTime, models.TargetTypeDistance}
	swimEnvironments = []string{models.SwimEnvironmentPool, models.SwimEnvironmentOpenWater}
	bikeEnvironments = []string{models.BikeEnvironmentIndoor, models.BikeEnvironmentOutdoor}
	legDisciplines   = []string{models.DisciplineBike, models.DisciplineRun}
)

// saveForm is the editor's whole-plan payload. Workouts is the full
// desired set for the block (absent workouts stay untouched; the
// editor lists deletions explicitly in DeletedWorkoutIDs).
type saveForm struct {
	Block             blockForm     `json:"block"`
	Workouts          []workoutForm `json:"workouts"`
	DeletedWorkoutIDs []string      `json:"deleted_workout_ids"`
	OverrideReason    *string       `json:"override_reason"`
}

type blockForm struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Goal            *string   `json:"goal"`
	DisciplineFocus *string   `json:"discipline_focus"`
	StartDate       *string   `json:"start_date"`
	EndDate         *string   `json:"end_date"`
	Status          string    `json:"status"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *blockForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Name, rule.Required),
		rule.Field(&f.Status, rule.Required, rule.In(blockStatuses...)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

// workoutForm mirrors the REST workout aggregate form, including
// the triathlon fields, so workouts the editor does not structured-
// edit (bike/swim/brick or completed sessions) round-trip intact.
type workoutForm struct {
	ID             string     `json:"id"`
	BlockID        *string    `json:"block_id"`
	Discipline     string     `json:"discipline"`
	Title          string     `json:"title"`
	ScheduledDate  *string    `json:"scheduled_date"`
	Status         string     `json:"status"`
	StartedAt      *time.Time `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	DurationSec    *int64     `json:"duration_sec"`
	RPE            *float64   `json:"rpe"`
	Notes          *string    `json:"notes"`
	FuelingNotes   *string    `json:"fueling_notes"`
	ExternalSource *string    `json:"external_source"`
	ExternalID     *string    `json:"external_id"`
	ShoeID         *string    `json:"shoe_id"`

	SwimPoolLengthM      *float64 `json:"swim_pool_length_m"`
	SwimEnvironment      *string  `json:"swim_environment"`
	SwimPaceSecPer100m   *float64 `json:"swim_pace_sec_per_100m"`
	BikeAvgPowerW        *float64 `json:"bike_avg_power_w"`
	BikeNormalizedPowerW *float64 `json:"bike_normalized_power_w"`
	BikeAvgCadenceRpm    *float64 `json:"bike_avg_cadence_rpm"`
	BikeEnvironment      *string  `json:"bike_environment"`
	BikeTSS              *float64 `json:"bike_tss"`

	WorkoutExercises *[]exerciseForm `json:"workout_exercises"`
	EnduranceSteps   *[]stepForm     `json:"endurance_steps"`
	BrickLegs        *[]legForm      `json:"brick_legs"`
	ClientUpdatedAt  time.Time       `json:"client_updated_at"`
}

// positive mirrors the REST handlers' custom rule: a present
// numeric field must be greater than zero.
func positive() validation.Rule {
	return rule.Func(func(_ context.Context, field validation.Field) error {
		n, ok := field.Number()
		if !ok || n <= 0 {
			return field.Fail("The :attribute field must be greater than 0.")
		}

		return nil
	})
}

func (f *workoutForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Discipline, rule.Required, rule.In(disciplines...)),
		rule.Field(&f.Title, rule.Required),
		rule.Field(&f.Status, rule.Required, rule.In(workoutStatuses...)),
		rule.Field(&f.DurationSec, rule.Min[int64](0)),
		rule.Field(&f.RPE, rule.Between[float64](1, 10)),
		rule.Field(&f.SwimPoolLengthM, positive()),
		rule.Field(&f.SwimEnvironment, rule.In(swimEnvironments...)),
		rule.Field(&f.SwimPaceSecPer100m, positive()),
		rule.Field(&f.BikeAvgPowerW, rule.Min[float64](0)),
		rule.Field(&f.BikeNormalizedPowerW, rule.Min[float64](0)),
		rule.Field(&f.BikeAvgCadenceRpm, rule.Min[float64](0)),
		rule.Field(&f.BikeEnvironment, rule.In(bikeEnvironments...)),
		rule.Field(&f.BikeTSS, rule.Min[float64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

type exerciseForm struct {
	ID              string     `json:"id"`
	WorkoutID       string     `json:"workout_id"`
	ExerciseID      string     `json:"exercise_id"`
	OrderIndex      *int64     `json:"order_index"`
	SupersetGroup   *string    `json:"superset_group"`
	TargetSets      *int64     `json:"target_sets"`
	TargetRepMin    *int64     `json:"target_rep_min"`
	TargetRepMax    *int64     `json:"target_rep_max"`
	TargetRIR       *float64   `json:"target_rir"`
	RestSec         *int64     `json:"rest_sec"`
	WorkoutSets     *[]setForm `json:"workout_sets"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func (f *exerciseForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.WorkoutID, rule.Required, rule.UUID),
		rule.Field(&f.ExerciseID, rule.Required, rule.UUID),
		rule.Field(&f.OrderIndex, rule.Required, rule.Min[int64](0)),
		rule.Field(&f.TargetSets, rule.Min[int64](0)),
		rule.Field(&f.TargetRepMin, rule.Min[int64](0)),
		rule.Field(&f.TargetRepMax, rule.Min[int64](0)),
		rule.Field(&f.TargetRIR, rule.Min[float64](0)),
		rule.Field(&f.RestSec, rule.Min[int64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

type setForm struct {
	ID                string     `json:"id"`
	WorkoutExerciseID string     `json:"workout_exercise_id"`
	SetIndex          *int64     `json:"set_index"`
	SetType           string     `json:"set_type"`
	WeightKg          *float64   `json:"weight_kg"`
	Reps              *int64     `json:"reps"`
	RIR               *float64   `json:"rir"`
	CompletedAt       *time.Time `json:"completed_at"`
	ClientUpdatedAt   time.Time  `json:"client_updated_at"`
}

func (f *setForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.WorkoutExerciseID, rule.Required, rule.UUID),
		rule.Field(&f.SetIndex, rule.Required, rule.Min[int64](0)),
		rule.Field(&f.SetType, rule.Required, rule.In(setTypes...)),
		rule.Field(&f.WeightKg, rule.Min[float64](0)),
		rule.Field(&f.Reps, rule.Min[int64](0)),
		rule.Field(&f.RIR, rule.Min[float64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

type stepForm struct {
	ID              string    `json:"id"`
	WorkoutID       string    `json:"workout_id"`
	StepIndex       *int64    `json:"step_index"`
	StepType        string    `json:"step_type"`
	TargetType      string    `json:"target_type"`
	TargetValue     *float64  `json:"target_value"`
	PaceMinSecKm    *int64    `json:"pace_min_sec_km"`
	PaceMaxSecKm    *int64    `json:"pace_max_sec_km"`
	HRZone          *string   `json:"hr_zone"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *stepForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.WorkoutID, rule.Required, rule.UUID),
		rule.Field(&f.StepIndex, rule.Required, rule.Min[int64](0)),
		rule.Field(&f.StepType, rule.Required, rule.In(stepTypes...)),
		rule.Field(&f.TargetType, rule.Required, rule.In(targetTypes...)),
		rule.Field(&f.TargetValue, rule.Required, rule.Min[float64](0)),
		rule.Field(&f.PaceMinSecKm, rule.Min[int64](0)),
		rule.Field(&f.PaceMaxSecKm, rule.Min[int64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

type legForm struct {
	ID                string    `json:"id"`
	WorkoutID         string    `json:"workout_id"`
	LegIndex          *int64    `json:"leg_index"`
	Discipline        string    `json:"discipline"`
	TransitionTimeSec *int64    `json:"transition_time_sec"`
	ClientUpdatedAt   time.Time `json:"client_updated_at"`
}

func (f *legForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.WorkoutID, rule.Required, rule.UUID),
		rule.Field(&f.LegIndex, rule.Required, rule.Min[int64](0)),
		rule.Field(&f.Discipline, rule.Required, rule.In(legDisciplines...)),
		rule.Field(&f.TransitionTimeSec, rule.Min[int64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}
