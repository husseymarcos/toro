package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"uuid"
)

// ReadinessCheckin is a quick daily readiness check-in (sleep, soreness,
// energy, bodyweight) feeding the unified load model.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type ReadinessCheckin struct {
	ID              uuid.UUID  `json:"id"`
	Date            date.Date  `json:"date"`
	BodyweightKg    *float64   `json:"bodyweight_kg"`
	SleepHours      *float64   `json:"sleep_hours"`
	Soreness15      *int64     `json:"soreness_1_5" db:"soreness_1_5"`
	Energy15        *int64     `json:"energy_1_5" db:"energy_1_5"`
	Notes           *string    `json:"notes"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
}

// Alive constrains q to readiness check-ins that have not been soft-deleted.
func (ReadinessCheckin) Alive(q *model.Builder[ReadinessCheckin]) *model.Builder[ReadinessCheckin] {
	return Alive(q)
}
