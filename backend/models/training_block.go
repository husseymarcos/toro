package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"uuid"
)

// TrainingBlock is a multi-week training block (hypertrophy, strength,
// race build, maintenance). Workouts optionally belong to a block.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type TrainingBlock struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	Goal            *string    `json:"goal"`
	DisciplineFocus *string    `json:"discipline_focus"`
	StartDate       *date.Date `json:"start_date"`
	EndDate         *date.Date `json:"end_date"`
	Status          string     `json:"status" db:",default"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`

	Workouts []Workout `json:"workouts,omitzero" model:"has_many,foreign_key=block_id,scope=Alive"`
}

// Alive constrains q to training blocks that have not been soft-deleted.
func (TrainingBlock) Alive(q *model.Builder[TrainingBlock]) *model.Builder[TrainingBlock] {
	return Alive(q)
}

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *TrainingBlock) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *TrainingBlock) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *TrainingBlock) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *TrainingBlock) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *TrainingBlock) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *TrainingBlock) SyncUpdatedAt() time.Time { return m.UpdatedAt }
