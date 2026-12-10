package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"
)

// GymProfile is an equipment preset (commercial gym, home setup,
// travel) that filters exercise swaps to what is on hand. Equipment
// holds the available equipment tags and is stored in the
// equipment_json column.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type GymProfile struct {
	ID              uuid.UUID          `json:"id"`
	Name            string             `json:"name"`
	Equipment       *db.JSON[[]string] `json:"equipment" db:"equipment_json"`
	ClientUpdatedAt time.Time          `json:"client_updated_at"`
	CreatedAt       time.Time          `json:"created_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
	DeletedAt       *time.Time         `json:"deleted_at"`
}

// Alive constrains q to gym profiles that have not been soft-deleted.
func (GymProfile) Alive(q *model.Builder[GymProfile]) *model.Builder[GymProfile] {
	return Alive(q)
}
