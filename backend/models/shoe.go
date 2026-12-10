package models

import (
	"time"

	"go.laravel.com/model"
	"uuid"
)

// Shoe is a running shoe. Mileage is derived: StartKM plus every
// endurance workout distance recorded with workouts.shoe_id pointing
// here.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type Shoe struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	RetiredAt       *time.Time `json:"retired_at"`
	StartKM         float64    `json:"start_km" db:",default"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
}

// Alive constrains q to shoes that have not been soft-deleted.
func (Shoe) Alive(q *model.Builder[Shoe]) *model.Builder[Shoe] {
	return Alive(q)
}
