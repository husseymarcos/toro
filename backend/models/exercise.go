package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"
)

// Exercise is one entry in the exercise library: a seeded
// open-database movement or a custom exercise. SecondaryMuscles
// holds the secondary muscle group tags and is stored in the
// secondary_muscles_json column.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type Exercise struct {
	ID               uuid.UUID          `json:"id"`
	Name             string             `json:"name"`
	PrimaryMuscle    string             `json:"primary_muscle"`
	SecondaryMuscles *db.JSON[[]string] `json:"secondary_muscles" db:"secondary_muscles_json"`
	Equipment        *string            `json:"equipment"`
	CueNotes         *string            `json:"cue_notes"`
	VideoURL         *string            `json:"video_url"`
	IsCustom         bool               `json:"is_custom" db:",default"`
	ClientUpdatedAt  time.Time          `json:"client_updated_at"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	DeletedAt        *time.Time         `json:"deleted_at"`

	WorkoutExercises []WorkoutExercise `json:"workout_exercises,omitzero" model:"has_many,foreign_key=exercise_id,scope=AliveByOrder"`
}

// Alive constrains q to exercises that have not been soft-deleted.
func (Exercise) Alive(q *model.Builder[Exercise]) *model.Builder[Exercise] {
	return Alive(q)
}

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *Exercise) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *Exercise) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *Exercise) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *Exercise) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *Exercise) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *Exercise) SyncUpdatedAt() time.Time { return m.UpdatedAt }
