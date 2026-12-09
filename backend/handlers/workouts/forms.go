package workouts

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
)

var disciplines = []string{
	models.DisciplineLift,
	models.DisciplineRun,
	models.DisciplineBike,
	models.DisciplineSwim,
	models.DisciplineBrick,
}

var workoutStatuses = []string{
	models.WorkoutStatusPlanned,
	models.WorkoutStatusCompleted,
	models.WorkoutStatusSkipped,
}

var setTypes = []string{
	models.SetTypeWarmup,
	models.SetTypeWorking,
	models.SetTypeDrop,
	models.SetTypePartial,
}

var stepTypes = []string{
	models.StepTypeWarmup,
	models.StepTypeInterval,
	models.StepTypeRecovery,
	models.StepTypeSteady,
	models.StepTypeCooldown,
}

var targetTypes = []string{
	models.TargetTypeTime,
	models.TargetTypeDistance,
}

var swimEnvironments = []string{
	models.SwimEnvironmentPool,
	models.SwimEnvironmentOpenWater,
}

var bikeEnvironments = []string{
	models.BikeEnvironmentIndoor,
	models.BikeEnvironmentOutdoor,
}

// legDisciplines are the sports a brick leg can be: a brick is an
// ordered bike leg followed by a run leg.
var legDisciplines = []string{
	models.DisciplineBike,
	models.DisciplineRun,
}

// positive requires a present numeric field to be greater than
// zero. The rule set has no greater-than bound, so this mirrors
// the readiness check-ins handler's custom rule.
func positive() validation.Rule {
	return rule.Func(func(_ context.Context, field validation.Field) error {
		n, ok := field.Number()
		if !ok || n <= 0 {
			return field.Fail("The :attribute field must be greater than 0.")
		}

		return nil
	})
}

// workoutForm is the PUT /api/workouts/{id} payload. The nested
// arrays are pointers so an absent array (a contract violation:
// both are required, possibly empty) is distinct from an empty one.
// BrickLegs is the exception: it stays optional on input so
// pre-triathlon clients keep working, and an absent array means
// "leave stored legs alone" (see the service).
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
	OverrideReason   *string         `json:"override_reason"`
}

func (f *workoutForm) Rules() validation.Rules {
	// workout_exercises/endurance_steps presence is checked in
	// the handler: rule.Required also rejects the empty arrays
	// the contract allows.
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
	OverrideReason  *string    `json:"override_reason"`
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
	OverrideReason  *string   `json:"override_reason"`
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

// crossCheck reports structural problems validation rules cannot
// see: embedded parent ids that disagree with their container,
// duplicate child ids, and inverted ranges. Prefix is "" for the
// workout aggregate, or "workout_exercises.{i}." style paths are
// built relative to the enclosing payload.
func crossCheckExercises(exercises []exerciseForm, workoutID *uuid.UUID, exercisePrefix func(i int) string) map[string][]string {
	fields := map[string][]string{}
	seenExercises := map[string]bool{}
	seenSets := map[string]bool{}

	for i, ex := range exercises {
		prefix := exercisePrefix(i)
		if seenExercises[ex.ID] {
			fields[prefix+"id"] = []string{"The id field is duplicated."}
		}
		seenExercises[ex.ID] = true

		if workoutID != nil {
			if wid, err := uuid.Parse(ex.WorkoutID); err == nil && wid != *workoutID {
				fields[prefix+"workout_id"] = []string{"The workout id field must match the parent workout id."}
			}
		}
		if ex.TargetRepMin != nil && ex.TargetRepMax != nil && *ex.TargetRepMax < *ex.TargetRepMin {
			fields[prefix+"target_rep_max"] = []string{"The target rep max field must be greater than or equal to the target rep min field."}
		}

		if ex.WorkoutSets == nil {
			fields[prefix+"workout_sets"] = []string{"The workout sets field is required."}

			continue
		}
		for j, set := range *ex.WorkoutSets {
			setPrefix := fmt.Sprintf("%sworkout_sets.%d.", prefix, j)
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

	return fields
}

func crossCheckSteps(steps []stepForm, workoutID *uuid.UUID, prefixFor func(i int) string) map[string][]string {
	fields := map[string][]string{}
	seen := map[string]bool{}

	for i, step := range steps {
		prefix := prefixFor(i)
		if seen[step.ID] {
			fields[prefix+"id"] = []string{"The id field is duplicated."}
		}
		seen[step.ID] = true

		if workoutID != nil {
			if wid, err := uuid.Parse(step.WorkoutID); err == nil && wid != *workoutID {
				fields[prefix+"workout_id"] = []string{"The workout id field must match the parent workout id."}
			}
		}
		if step.PaceMinSecKm != nil && step.PaceMaxSecKm != nil && *step.PaceMaxSecKm < *step.PaceMinSecKm {
			fields[prefix+"pace_max_sec_km"] = []string{"The pace max sec km field must be greater than or equal to the pace min sec km field."}
		}
	}

	return fields
}

func crossCheckLegs(legs []legForm, workoutID *uuid.UUID, prefixFor func(i int) string) map[string][]string {
	fields := map[string][]string{}
	seen := map[string]bool{}

	for i, leg := range legs {
		prefix := prefixFor(i)
		if seen[leg.ID] {
			fields[prefix+"id"] = []string{"The id field is duplicated."}
		}
		seen[leg.ID] = true

		if workoutID != nil {
			if wid, err := uuid.Parse(leg.WorkoutID); err == nil && wid != *workoutID {
				fields[prefix+"workout_id"] = []string{"The workout id field must match the parent workout id."}
			}
		}
		// A brick is a bike leg (index 0) followed by a run leg
		// (index 1); the service re-checks the final live rows
		// after reconciliation, this catches the payload case
		// with a precise field path.
		if leg.LegIndex != nil {
			switch *leg.LegIndex {
			case 0:
				if leg.Discipline != models.DisciplineBike {
					fields[prefix+"discipline"] = []string{"The discipline field must be bike for leg_index 0."}
				}
			case 1:
				if leg.Discipline != models.DisciplineRun {
					fields[prefix+"discipline"] = []string{"The discipline field must be run for leg_index 1."}
				}
			default:
				fields[prefix+"leg_index"] = []string{"The leg index field must be 0 or 1 for a brick."}
			}
		}
	}

	return fields
}

func mergeFields(dst, src map[string][]string) map[string][]string {
	for key, messages := range src {
		dst[key] = messages
	}

	return dst
}

// Allowed keys per payload level (openapi.yaml additionalProperties:
// false). Server-managed timestamps are rejected at every level.
var (
	workoutKeys = []string{
		"id", "block_id", "discipline", "title", "scheduled_date", "status",
		"started_at", "ended_at", "duration_sec", "rpe", "notes", "fueling_notes",
		"external_source", "external_id", "shoe_id",
		"swim_pool_length_m", "swim_environment", "swim_pace_sec_per_100m",
		"bike_avg_power_w", "bike_normalized_power_w", "bike_avg_cadence_rpm",
		"bike_environment", "bike_tss",
		"workout_exercises", "endurance_steps", "brick_legs", "client_updated_at",
		"override_reason",
	}
	exerciseKeys = []string{
		"id", "workout_id", "exercise_id", "order_index", "superset_group",
		"target_sets", "target_rep_min", "target_rep_max", "target_rir",
		"rest_sec", "workout_sets", "client_updated_at",
	}
	setKeys = []string{
		"id", "workout_exercise_id", "set_index", "set_type", "weight_kg",
		"reps", "rir", "completed_at", "client_updated_at",
	}
	stepKeys = []string{
		"id", "workout_id", "step_index", "step_type", "target_type",
		"target_value", "pace_min_sec_km", "pace_max_sec_km", "hr_zone",
		"client_updated_at",
	}
	legKeys = []string{
		"id", "workout_id", "leg_index", "discipline", "transition_time_sec",
		"client_updated_at",
	}
	// Standalone child payloads carry the guardrail override at
	// their top level; nested copies inside a workout aggregate do
	// not (the aggregate's own override_reason governs the write).
	exerciseStandaloneKeys = append(append([]string{}, exerciseKeys...), "override_reason")
	stepStandaloneKeys     = append(append([]string{}, stepKeys...), "override_reason")
)

func allowedSet(keys []string) map[string]bool {
	set := map[string]bool{}
	for _, key := range keys {
		set[key] = true
	}

	return set
}

func checkKeys(obj map[string]any, allowed map[string]bool, prefix string, fields map[string][]string) {
	for key := range obj {
		if !allowed[key] {
			fields[prefix+key] = []string{"The " + prefix + key + " field is not allowed."}
		}
	}
}

func asObject(value any) (map[string]any, bool) {
	obj, ok := value.(map[string]any)

	return obj, ok
}

func asList(value any) ([]any, bool) {
	list, ok := value.([]any)

	return list, ok
}

// unknownWorkoutFields walks the raw workout payload rejecting keys
// outside the contract at every nesting level.
func unknownWorkoutFields(r *web.Request) map[string][]string {
	raw, err := r.JSON[map[string]any]()
	if err != nil {
		return nil
	}

	fields := map[string][]string{}
	checkKeys(raw, allowedSet(workoutKeys), "", fields)

	if exercises, ok := asList(raw["workout_exercises"]); ok {
		for i, item := range exercises {
			prefix := fmt.Sprintf("workout_exercises.%d.", i)
			obj, isObj := asObject(item)
			if !isObj {
				continue
			}
			checkKeys(obj, allowedSet(exerciseKeys), prefix, fields)
			if sets, ok := asList(obj["workout_sets"]); ok {
				for j, setItem := range sets {
					if setObj, isObj := asObject(setItem); isObj {
						checkKeys(setObj, allowedSet(setKeys), fmt.Sprintf("%sworkout_sets.%d.", prefix, j), fields)
					}
				}
			}
		}
	}
	if steps, ok := asList(raw["endurance_steps"]); ok {
		for i, item := range steps {
			if obj, isObj := asObject(item); isObj {
				checkKeys(obj, allowedSet(stepKeys), fmt.Sprintf("endurance_steps.%d.", i), fields)
			}
		}
	}
	if legs, ok := asList(raw["brick_legs"]); ok {
		for i, item := range legs {
			if obj, isObj := asObject(item); isObj {
				checkKeys(obj, allowedSet(legKeys), fmt.Sprintf("brick_legs.%d.", i), fields)
			}
		}
	}

	return fields
}

// unknownExerciseFields walks a standalone workout-exercise payload.
func unknownExerciseFields(r *web.Request) map[string][]string {
	raw, err := r.JSON[map[string]any]()
	if err != nil {
		return nil
	}

	fields := map[string][]string{}
	checkKeys(raw, allowedSet(exerciseStandaloneKeys), "", fields)
	if sets, ok := asList(raw["workout_sets"]); ok {
		for j, setItem := range sets {
			if setObj, isObj := asObject(setItem); isObj {
				checkKeys(setObj, allowedSet(setKeys), fmt.Sprintf("workout_sets.%d.", j), fields)
			}
		}
	}

	return fields
}

// requiredArrayFields reports top-level array keys that are
// absent or null in the raw payload. Both nested arrays are
// contract-required (possibly empty), and an empty array must not
// be mistaken for a missing one.
func requiredArrayFields(r *web.Request, keys ...string) map[string][]string {
	raw, err := r.JSON[map[string]any]()
	if err != nil {
		return nil
	}

	fields := map[string][]string{}
	for _, key := range keys {
		if value, present := raw[key]; !present || value == nil {
			fields[key] = []string{"The " + key + " field is required."}
		}
	}

	return fields
}

// unknownFlatFields walks a standalone set or step payload.
func unknownFlatFields(r *web.Request, keys []string) map[string][]string {
	raw, err := r.JSON[map[string]any]()
	if err != nil {
		return nil
	}

	fields := map[string][]string{}
	checkKeys(raw, allowedSet(keys), "", fields)

	return fields
}
