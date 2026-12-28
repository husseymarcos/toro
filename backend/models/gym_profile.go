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

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *GymProfile) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *GymProfile) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *GymProfile) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *GymProfile) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *GymProfile) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *GymProfile) SyncUpdatedAt() time.Time { return m.UpdatedAt }
