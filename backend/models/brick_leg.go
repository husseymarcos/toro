package models

import (
	"time"

	"go.laravel.com/model"
	"uuid"
)

// BrickLeg is one ordered leg of a brick workout: a bike leg followed
// by a run leg. LegIndex is the position order (0 is the first leg).
// Discipline is the leg's sport (bike or run). TransitionTimeSec is
// the transition time into this leg — the pause before it starts,
// null for the first leg or when untimed.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type BrickLeg struct {
	ID                uuid.UUID  `json:"id"`
	WorkoutID         uuid.UUID  `json:"workout_id"`
	LegIndex          int64      `json:"leg_index"`
	Discipline        string     `json:"discipline"`
	TransitionTimeSec *int64     `json:"transition_time_sec"`
	ClientUpdatedAt   time.Time  `json:"client_updated_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	DeletedAt         *time.Time `json:"deleted_at"`

	Workout *Workout `json:"workout,omitzero" model:"belongs_to,scope=Alive"`
}

// Alive constrains q to brick legs that have not been soft-deleted.
func (BrickLeg) Alive(q *model.Builder[BrickLeg]) *model.Builder[BrickLeg] {
	return Alive(q)
}

// AliveByIndex constrains q to live legs in leg_index order, the
// position order legs appear in a brick workout.
func (BrickLeg) AliveByIndex(q *model.Builder[BrickLeg]) *model.Builder[BrickLeg] {
	return Alive(q).OrderBy("leg_index")
}
