package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"
)

// PadelMatch is one logged padel match (issue #79): a doubles game
// with a partner against up to two opponents, its result, and the
// session RPE that prices its contribution to the unified training
// load model (#62). Matches are their own synced activity, separate
// from the workout disciplines, and sync per ADR-0001.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type PadelMatch struct {
	ID            uuid.UUID          `json:"id"`
	PlayedDate    date.Date          `json:"played_date"`
	Status        string             `json:"status" db:",default"`
	DurationSec   *int64             `json:"duration_sec"`
	RPE           *float64           `json:"rpe" db:"rpe"`
	PartnerName   *string            `json:"partner_name"`
	OpponentNames *db.JSON[[]string] `json:"opponent_names" db:"opponent_names_json"`
	Result        *string            `json:"result"`
	ScoreText     *string            `json:"score_text"`
	Notes         *string            `json:"notes"`

	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
}

// Alive constrains q to padel matches that have not been soft-deleted.
func (PadelMatch) Alive(q *model.Builder[PadelMatch]) *model.Builder[PadelMatch] {
	return Alive(q)
}

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *PadelMatch) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *PadelMatch) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *PadelMatch) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *PadelMatch) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *PadelMatch) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *PadelMatch) SyncUpdatedAt() time.Time { return m.UpdatedAt }
