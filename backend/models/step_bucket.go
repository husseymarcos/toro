package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"uuid"
)

// StepBucket is one hour of step counts imported from Apple
// Health (issue #80): the steps (and walking distance) recorded
// in a single local hour of a single local day. Hours are the
// storage grain because the dashboards inspect steps
// hour-by-hour; daily totals and weekly trends are sums over
// buckets, derived on read rather than stored twice. Buckets
// are context only: they never feed the training load model.
//
// The ID is a client-generated UUID per ADR-0001; the iOS
// importer derives it deterministically from date+hour, so
// re-importing the same hour upserts the same row. CreatedAt,
// UpdatedAt, and DeletedAt are server-managed, and
// ClientUpdatedAt is the client-supplied write time used for
// last-write-wins resolution.
type StepBucket struct {
	ID              uuid.UUID  `json:"id"`
	Date            date.Date  `json:"date"`
	Hour            int64      `json:"hour"`
	Steps           int64      `json:"steps"`
	DistanceM       *float64   `json:"distance_m"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
}

// Alive constrains q to step buckets that have not been soft-deleted.
func (StepBucket) Alive(q *model.Builder[StepBucket]) *model.Builder[StepBucket] {
	return Alive(q)
}

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *StepBucket) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *StepBucket) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *StepBucket) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *StepBucket) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *StepBucket) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *StepBucket) SyncUpdatedAt() time.Time { return m.UpdatedAt }
