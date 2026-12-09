package models

import (
	"time"

	"go.laravel.com/model"
	"uuid"
)

// WorkoutExercise is one exercise slot inside a lift workout, with
// planned targets (rep range, target RIR, rest) and its sets.
// SupersetGroup groups slots performed back to back and is null
// when the slot is not in a superset.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type WorkoutExercise struct {
	ID              uuid.UUID  `json:"id"`
	WorkoutID       uuid.UUID  `json:"workout_id"`
	ExerciseID      uuid.UUID  `json:"exercise_id"`
	OrderIndex      int64      `json:"order_index"`
	SupersetGroup   *string    `json:"superset_group"`
	TargetSets      *int64     `json:"target_sets"`
	TargetRepMin    *int64     `json:"target_rep_min"`
	TargetRepMax    *int64     `json:"target_rep_max"`
	TargetRIR       *float64   `json:"target_rir"`
	RestSec         *int64     `json:"rest_sec"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`

	Workout     *Workout     `json:"workout,omitzero" model:"belongs_to,scope=Alive"`
	Exercise    *Exercise    `json:"exercise,omitzero" model:"belongs_to,scope=Alive"`
	WorkoutSets []WorkoutSet `json:"workout_sets,omitzero" model:"has_many,foreign_key=workout_exercise_id,scope=AliveByIndex"`
}

// Alive constrains q to workout exercises that have not been soft-deleted.
func (WorkoutExercise) Alive(q *model.Builder[WorkoutExercise]) *model.Builder[WorkoutExercise] {
	return Alive(q)
}

// AliveByOrder constrains q to live slots in order_index order,
// the position order slots appear in a workout.
func (WorkoutExercise) AliveByOrder(q *model.Builder[WorkoutExercise]) *model.Builder[WorkoutExercise] {
	return Alive(q).OrderBy("order_index")
}
