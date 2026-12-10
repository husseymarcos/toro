package models

import (
	"time"

	"go.laravel.com/model"
	"uuid"
)

// EnduranceStep is one ordered step of a structured endurance workout
// (warmup, intervals, recoveries, steady, cooldown). TargetValue is in
// seconds when TargetType is time and in metres when it is distance.
// PaceMinSecKm is the fastest target pace (lower is faster) and
// PaceMaxSecKm the slowest; both are null for unstructured steps.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type EnduranceStep struct {
	ID              uuid.UUID  `json:"id"`
	WorkoutID       uuid.UUID  `json:"workout_id"`
	StepIndex       int64      `json:"step_index"`
	StepType        string     `json:"step_type"`
	TargetType      string     `json:"target_type"`
	TargetValue     float64    `json:"target_value"`
	PaceMinSecKm    *int64     `json:"pace_min_sec_km"`
	PaceMaxSecKm    *int64     `json:"pace_max_sec_km"`
	HRZone          *string    `json:"hr_zone" db:"hr_zone"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`

	Workout *Workout `json:"workout,omitzero" model:"belongs_to,scope=Alive"`
}

// Alive constrains q to endurance steps that have not been soft-deleted.
func (EnduranceStep) Alive(q *model.Builder[EnduranceStep]) *model.Builder[EnduranceStep] {
	return Alive(q)
}

// AliveByIndex constrains q to live steps in step_index order, the
// position order steps appear in a workout.
func (EnduranceStep) AliveByIndex(q *model.Builder[EnduranceStep]) *model.Builder[EnduranceStep] {
	return Alive(q).OrderBy("step_index")
}
