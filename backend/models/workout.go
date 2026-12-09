package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"uuid"
)

// Workout is one scheduled or completed session: a lift or an endurance
// workout. Strength and endurance child rows (workout_exercises,
// endurance_steps, endurance_telemetry) are separate tables owned by
// their own tickets; this model is the shared parent row.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type Workout struct {
	ID              uuid.UUID  `json:"id"`
	BlockID         *uuid.UUID `json:"block_id"`
	Discipline      string     `json:"discipline"`
	Title           string     `json:"title"`
	ScheduledDate   *date.Date `json:"scheduled_date"`
	Status          string     `json:"status" db:",default"`
	StartedAt       *time.Time `json:"started_at"`
	EndedAt         *time.Time `json:"ended_at"`
	DurationSec     *int64     `json:"duration_sec"`
	RPE             *float64   `json:"rpe" db:"rpe"`
	Notes           *string    `json:"notes"`
	ExternalSource  *string    `json:"external_source"`
	ExternalID      *string    `json:"external_id"`
	ShoeID          *uuid.UUID `json:"shoe_id"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`

	Block *TrainingBlock `json:"block,omitzero" model:"belongs_to,scope=Alive"`
	Shoe  *Shoe          `json:"shoe,omitzero" model:"belongs_to,scope=Alive"`
}

// Alive constrains q to workouts that have not been soft-deleted.
func (Workout) Alive(q *model.Builder[Workout]) *model.Builder[Workout] {
	return Alive(q)
}
