package models

import (
	"time"

	"go.laravel.com/model"
	"uuid"
)

// AppSettingsSingletonID is the well-known primary key of the
// single app-settings row (#80). Toro is single-user (SPEC §1),
// so settings live in one row every client addresses by this id
// instead of discovering one.
const AppSettingsSingletonID = "5a17e771-0080-4000-8000-000000000080"

// AppSettings is the synced singleton settings row. It carries
// the fixed daily step goal (#80): one goal that stays constant
// regardless of training days, null when unset. Syncs per
// ADR-0001 like every other resource.
//
// The ID is a client-generated UUID per ADR-0001 (the fixed
// AppSettingsSingletonID above); CreatedAt, UpdatedAt, and
// DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins
// resolution.
type AppSettings struct {
	ID              uuid.UUID  `json:"id"`
	DailyStepGoal   *int64     `json:"daily_step_goal"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
}

// Alive constrains q to app settings that have not been soft-deleted.
func (AppSettings) Alive(q *model.Builder[AppSettings]) *model.Builder[AppSettings] {
	return Alive(q)
}

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *AppSettings) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *AppSettings) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *AppSettings) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *AppSettings) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *AppSettings) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *AppSettings) SyncUpdatedAt() time.Time { return m.UpdatedAt }
