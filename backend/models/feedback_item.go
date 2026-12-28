package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"
)

// FeedbackItem is an in-app bug, UX, idea, or coach report captured
// mid-workout or anywhere in the app. Context holds the arbitrary
// capture context (app version, device, active workout id, ...) and is
// stored in the context_json column.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type FeedbackItem struct {
	ID              uuid.UUID                `json:"id"`
	Category        string                   `json:"category"`
	Message         string                   `json:"message"`
	ScreenName      *string                  `json:"screen_name"`
	Context         *db.JSON[map[string]any] `json:"context" db:"context_json"`
	ScreenshotPath  *string                  `json:"screenshot_path"`
	Status          string                   `json:"status" db:",default"`
	GitHubIssueURL  *string                  `json:"github_issue_url" db:"github_issue_url"`
	ClientUpdatedAt time.Time                `json:"client_updated_at"`
	CreatedAt       time.Time                `json:"created_at"`
	UpdatedAt       time.Time                `json:"updated_at"`
	DeletedAt       *time.Time               `json:"deleted_at"`
}

// Alive constrains q to feedback items that have not been soft-deleted.
func (FeedbackItem) Alive(q *model.Builder[FeedbackItem]) *model.Builder[FeedbackItem] {
	return Alive(q)
}

// SyncID returns the row's client-generated UUID (syncstore.Record).
func (m *FeedbackItem) SyncID() uuid.UUID { return m.ID }

// SyncClientUpdatedAt returns the client write time (syncstore.Record).
func (m *FeedbackItem) SyncClientUpdatedAt() time.Time { return m.ClientUpdatedAt }

// SetSyncClientUpdatedAt stamps the client write time (syncstore.Record).
func (m *FeedbackItem) SetSyncClientUpdatedAt(t time.Time) { m.ClientUpdatedAt = t }

// SyncDeletedAt returns the soft-delete tombstone (syncstore.Record).
func (m *FeedbackItem) SyncDeletedAt() *time.Time { return m.DeletedAt }

// SetSyncDeletedAt stamps the soft-delete tombstone (syncstore.Record).
func (m *FeedbackItem) SetSyncDeletedAt(t *time.Time) { m.DeletedAt = t }

// SyncUpdatedAt returns the server-managed update time (syncstore.Record).
func (m *FeedbackItem) SyncUpdatedAt() time.Time { return m.UpdatedAt }
