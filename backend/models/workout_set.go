package models

import (
	"time"

	"go.laravel.com/model"
	"uuid"
)

// WorkoutSet is a single logged set inside a workout exercise.
// WeightKg is null for bodyweight sets, RIR is null when not
// logged, and CompletedAt is null for planned-but-not-done sets.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type WorkoutSet struct {
	ID                uuid.UUID  `json:"id"`
	WorkoutExerciseID uuid.UUID  `json:"workout_exercise_id"`
	SetIndex          int64      `json:"set_index"`
	SetType           string     `json:"set_type"`
	WeightKg          *float64   `json:"weight_kg"`
	Reps              *int64     `json:"reps"`
	RIR               *float64   `json:"rir"`
	CompletedAt       *time.Time `json:"completed_at"`
	ClientUpdatedAt   time.Time  `json:"client_updated_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	DeletedAt         *time.Time `json:"deleted_at"`

	WorkoutExercise *WorkoutExercise `json:"workout_exercise,omitzero" model:"belongs_to,scope=Alive"`
}

// Alive constrains q to workout sets that have not been soft-deleted.
func (WorkoutSet) Alive(q *model.Builder[WorkoutSet]) *model.Builder[WorkoutSet] {
	return Alive(q)
}

// AliveByIndex constrains q to live sets in set_index order, the
// order sets are logged in and returned to clients.
func (WorkoutSet) AliveByIndex(q *model.Builder[WorkoutSet]) *model.Builder[WorkoutSet] {
	return Alive(q).OrderBy("set_index")
}
