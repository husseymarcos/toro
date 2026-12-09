package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"uuid"
)

// Workout is one scheduled or completed session: a lift or an endurance
// workout. Strength child rows (workout_exercises, each with its
// workout_sets) and endurance child rows (endurance_steps,
// endurance_telemetry) hang off this shared parent row.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type Workout struct {
	ID             uuid.UUID  `json:"id"`
	BlockID        *uuid.UUID `json:"block_id"`
	Discipline     string     `json:"discipline"`
	Title          string     `json:"title"`
	ScheduledDate  *date.Date `json:"scheduled_date"`
	Status         string     `json:"status" db:",default"`
	StartedAt      *time.Time `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	DurationSec    *int64     `json:"duration_sec"`
	RPE            *float64   `json:"rpe" db:"rpe"`
	Notes          *string    `json:"notes"`
	FuelingNotes   *string    `json:"fueling_notes"`
	ExternalSource *string    `json:"external_source"`
	ExternalID     *string    `json:"external_id"`
	ShoeID         *uuid.UUID `json:"shoe_id"`

	// Triathlon fields (issue #61), all nullable so lift/run rows
	// carry none of them. SwimPoolLengthM is in metres (null for
	// open water), SwimPaceSecPer100m in seconds per 100 m. Bike
	// power fields are watts, cadence is rpm, and BikeTSS is the
	// training stress score for the ride.
	SwimPoolLengthM      *float64   `json:"swim_pool_length_m"`
	SwimEnvironment      *string    `json:"swim_environment"`
	SwimPaceSecPer100m   *float64   `json:"swim_pace_sec_per_100m" db:"swim_pace_sec_per_100m"`
	BikeAvgPowerW        *float64   `json:"bike_avg_power_w"`
	BikeNormalizedPowerW *float64   `json:"bike_normalized_power_w"`
	BikeAvgCadenceRpm    *float64   `json:"bike_avg_cadence_rpm"`
	BikeEnvironment      *string    `json:"bike_environment"`
	BikeTSS              *float64   `json:"bike_tss" db:"bike_tss"`
	ClientUpdatedAt      time.Time  `json:"client_updated_at"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	DeletedAt            *time.Time `json:"deleted_at"`

	Block            *TrainingBlock    `json:"block,omitzero" model:"belongs_to,scope=Alive"`
	Shoe             *Shoe             `json:"shoe,omitzero" model:"belongs_to,scope=Alive"`
	WorkoutExercises []WorkoutExercise `json:"workout_exercises,omitzero" model:"has_many,foreign_key=workout_id,scope=AliveByOrder"`

	// Steps are the workout's ordered endurance steps (step_index order,
	// soft-deleted steps excluded). Empty for lift workouts.
	Steps []EnduranceStep `json:"endurance_steps,omitzero" model:"has_many,foreign_key=workout_id,scope=AliveByIndex"`
	// Telemetry is the workout's one recorded endurance telemetry record.
	Telemetry *EnduranceTelemetry `json:"endurance_telemetry,omitzero" model:"has_one,foreign_key=workout_id,scope=Alive"`

	// BrickLegs are the workout's ordered brick legs (leg_index
	// order, soft-deleted legs excluded). Empty unless the workout
	// is a brick.
	BrickLegs []BrickLeg `json:"brick_legs,omitzero" model:"has_many,foreign_key=workout_id,scope=AliveByIndex"`
}

// Alive constrains q to workouts that have not been soft-deleted.
func (Workout) Alive(q *model.Builder[Workout]) *model.Builder[Workout] {
	return Alive(q)
}
