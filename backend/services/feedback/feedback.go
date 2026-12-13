// Package feedback is the shared feedback domain service behind the
// REST feedback endpoints. The web triage board and the MCP feedback
// tools call this same service, so the offline-sync rules of ADR-0001
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft deletes) live in exactly one place.
package feedback

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"
	"uuid"

	"app/models"
)

// ErrNotFound means no feedback item exists with the given id. The
// alive-only operations (status transitions, screenshot uploads)
// also report it for soft-deleted items.
var ErrNotFound = errors.New("feedback: no feedback item with that id")

// ErrStaleWrite means a server-time write (nil clientUpdatedAt, the
// MCP path) lost last-write-wins: the normalized server receipt time
// is behind the stored client_updated_at, typically because a
// capturing device's clock is ahead of the server's. The write is
// refused rather than overriding the newer client write or silently
// dropping the triage note.
var ErrStaleWrite = errors.New("feedback: write is older than the stored feedback item")

// InvalidTransitionError means a status change was asked for that the
// triage flow does not allow. Feedback only moves forward: open to
// in_progress or done, and in_progress to done (staying in the same
// status is a no-op, not an error).
type InvalidTransitionError struct {
	From string
	To   string
}

func (e *InvalidTransitionError) Error() string {
	return fmt.Sprintf("feedback: cannot move status from %q to %q", e.From, e.To)
}

// CanTransition reports whether a feedback item may move from one
// status to another through the triage flow.
func CanTransition(from, to string) bool {
	if from == to {
		return true
	}

	switch from {
	case models.FeedbackStatusOpen:
		return to == models.FeedbackStatusInProgress || to == models.FeedbackStatusDone
	case models.FeedbackStatusInProgress:
		return to == models.FeedbackStatusDone
	}

	return false
}

// Service persists feedback items. It is stateless apart from the
// storage disk screenshots are written to and the optional GitHub
// mirroring configured through WithGitHubMirror.
type Service struct {
	disk string

	github     GitHubClient
	autoMirror map[string]bool
}

// New builds a Service storing screenshots on disk, the named
// storage disk (see FEEDBACK_SCREENSHOT_DISK).
func New(disk string, opts ...Option) *Service {
	if disk == "" {
		disk = "local"
	}

	s := &Service{disk: disk}
	for _, opt := range opts {
		opt(s)
	}

	return s
}

// Input is a full feedback item as written by one sync upsert: every
// writable field plus the client write time that competes
// last-write-wins. Callers copy only the fields their input allows
// into Input; server-managed timestamps never appear here.
type Input struct {
	ID              uuid.UUID
	Category        string
	Message         string
	ScreenName      *string
	Context         map[string]any
	ScreenshotPath  *string
	Status          string
	GitHubIssueURL  *string
	ClientUpdatedAt time.Time
}

// ListFilters narrows a List call. UpdatedSince turns the call into
// an ADR-0001 delta pull; Status and Category filter either kind of
// pull.
type ListFilters struct {
	UpdatedSince *time.Time
	Status       *string
	Category     *string
}

// Upsert creates the feedback item in or replaces it in full,
// following the idempotent-upsert contract: a write whose
// ClientUpdatedAt is not strictly newer than the stored row's is
// accepted but superseded, so the stored row comes back unchanged
// (this is also what makes replaying a request a no-op). Against a
// soft-deleted row, a strictly newer write restores it. The boolean
// result reports whether a new row was created.
func (s *Service) Upsert(ctx context.Context, in Input) (models.FeedbackItem, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	var (
		row     models.FeedbackItem
		created bool
	)

	// Two concurrent first writes can both miss the locked re-read
	// and race the insert; the loser rolls back on the duplicate
	// key and retries once against the winner's row below.
	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			existing, err := lockItem(ctx, in.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				row = models.FeedbackItem{
					ID:              in.ID,
					Category:        in.Category,
					Message:         in.Message,
					ScreenName:      in.ScreenName,
					Context:         contextValue(in.Context),
					ScreenshotPath:  in.ScreenshotPath,
					Status:          in.Status,
					GitHubIssueURL:  in.GitHubIssueURL,
					ClientUpdatedAt: in.ClientUpdatedAt,
				}
				if err := model.Create(ctx, &row); err != nil {
					if db.IsUniqueViolation(err) && attempt == 0 {
						return errConcurrentInsert
					}

					return err
				}

				created = true

				return nil
			}

			if !in.ClientUpdatedAt.After(existing.ClientUpdatedAt) {
				row = existing

				return nil
			}

			existing.Category = in.Category
			existing.Message = in.Message
			existing.ScreenName = in.ScreenName
			existing.Context = contextValue(in.Context)
			existing.ScreenshotPath = in.ScreenshotPath
			existing.Status = in.Status
			// The GitHub link is server-managed once mirroring has
			// stored it: a newer client write that omits
			// github_issue_url (the usual sync payload) must not
			// clear it, or the next mirror would create a second
			// GitHub issue. An explicit non-empty URL still wins.
			if in.GitHubIssueURL != nil && *in.GitHubIssueURL != "" {
				existing.GitHubIssueURL = in.GitHubIssueURL
			}
			existing.ClientUpdatedAt = in.ClientUpdatedAt
			existing.DeletedAt = nil
			if err := model.Save(ctx, &existing); err != nil {
				return err
			}

			row = existing

			return nil
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if err != nil {
			return models.FeedbackItem{}, false, err
		}

		// Automatic GitHub mirroring (FEEDBACK_AUTO_MIRROR_CATEGORIES)
		// runs after the upsert commits, never inside its transaction;
		// see maybeAutoMirror. A stale replay whose stored row
		// still has no GitHub URL retries the mirror, which is safe
		// because MirrorToGitHub is idempotent.
		return s.maybeAutoMirror(ctx, row), created, nil
	}
}

// Get returns the feedback item with the given id, including a
// soft-deleted row, so clients can reconcile local state against
// tombstones.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.FeedbackItem, error) {
	item, err := models.FindWithTrashed[models.FeedbackItem](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.FeedbackItem{}, ErrNotFound
		}

		return models.FeedbackItem{}, err
	}

	return item, nil
}

// List returns feedback items ordered by updated_at, then id.
//
// With UpdatedSince set it is a delta pull: every row changed at or
// after that instant, soft-deleted rows included, so offline clients
// learn about deletions. With only Status or Category set it is a
// triage listing over live rows. With no filters it is a full pull,
// tombstones included.
func (s *Service) List(ctx context.Context, filters ListFilters) ([]models.FeedbackItem, error) {
	q := models.QueryWithTrashed[models.FeedbackItem]()
	if filters.UpdatedSince != nil {
		q = q.WhereGe("updated_at", *filters.UpdatedSince)
	} else if filters.Status != nil || filters.Category != nil {
		q = models.Query[models.FeedbackItem]()
	}

	if filters.Status != nil {
		q = q.WhereEq("status", *filters.Status)
	}
	if filters.Category != nil {
		q = q.WhereEq("category", *filters.Category)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.FeedbackItem{}
	}

	return rows, nil
}

// SoftDelete tombstones the feedback item with the given id. The
// delete competes last-write-wins on the supplied client time (the
// server receipt time when nil): a stale delete leaves the row
// untouched, and a winning repeat delete against an existing
// tombstone keeps the original deleted_at while advancing
// client_updated_at, so an intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.FeedbackItem, error) {
	var row models.FeedbackItem

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockItem(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}

		effective := normalizeTime(ctx, date.Now(ctx))
		if clientUpdatedAt != nil {
			effective = normalizeTime(ctx, *clientUpdatedAt)
		}
		if !effective.After(existing.ClientUpdatedAt) {
			row = existing

			return nil
		}

		values := db.Values{"client_updated_at": effective}
		if existing.DeletedAt == nil {
			now := normalizeTime(ctx, date.Now(ctx))
			values["deleted_at"] = &now
		}
		if err := model.Update(ctx, &existing, values); err != nil {
			return err
		}

		row = existing

		return nil
	})
	if err != nil {
		return models.FeedbackItem{}, err
	}

	return row, nil
}

// Transition moves a live feedback item to status, following the
// forward-only triage flow (see CanTransition). The change competes
// last-write-wins like every other write: a stale client time leaves
// the row untouched, and asking for the status the item already has
// is a no-op that returns the stored row without advancing any
// timestamp. An invalid transition reports *InvalidTransitionError.
func (s *Service) Transition(ctx context.Context, id uuid.UUID, status string, clientUpdatedAt *time.Time) (models.FeedbackItem, error) {
	var row models.FeedbackItem

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockItem(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}
		if existing.DeletedAt != nil {
			return ErrNotFound
		}

		effective := normalizeTime(ctx, date.Now(ctx))
		if clientUpdatedAt != nil {
			effective = normalizeTime(ctx, *clientUpdatedAt)
		}
		if !effective.After(existing.ClientUpdatedAt) {
			row = existing

			return nil
		}
		if status == existing.Status {
			row = existing

			return nil
		}

		if !CanTransition(existing.Status, status) {
			return &InvalidTransitionError{From: existing.Status, To: status}
		}

		if err := model.Update(ctx, &existing, db.Values{
			"status":            status,
			"client_updated_at": effective,
		}); err != nil {
			return err
		}

		row = existing

		return nil
	})
	if err != nil {
		return models.FeedbackItem{}, err
	}

	return row, nil
}

// Update applies one MCP triage write to a live feedback item: it
// moves the status forward through the same flow as Transition,
// appends notes to the item's capture context under triage_notes
// (each entry carries the write time, the resulting status, and the
// note text), and sets github_issue_url when a non-empty value is
// supplied. A call that changes nothing — same status, blank notes,
// no GitHub URL — is a no-op returning the stored row.
//
// Writes compete last-write-wins on client_updated_at like every
// other write. With an explicit clientUpdatedAt, a stale time leaves
// the row untouched, as in Transition. With a nil clientUpdatedAt
// (the MCP path) the write is stamped with the normalized server
// receipt time: a receipt behind the stored client_updated_at
// reports ErrStaleWrite instead of overriding the newer client
// write, while an exact tie with the stored timestamp advances one
// tick so back-to-back server writes can still proceed and
// client_updated_at stays strictly increasing for later sync
// writes. Soft-deleted items report ErrNotFound, as in Transition.
func (s *Service) Update(ctx context.Context, id uuid.UUID, status, notes string, githubIssueURL *string, clientUpdatedAt *time.Time) (models.FeedbackItem, error) {
	var row models.FeedbackItem

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockItem(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}
		if existing.DeletedAt != nil {
			return ErrNotFound
		}

		effective := normalizeTime(ctx, date.Now(ctx))
		if clientUpdatedAt != nil {
			effective = normalizeTime(ctx, *clientUpdatedAt)
			if !effective.After(existing.ClientUpdatedAt) {
				row = existing

				return nil
			}
		} else if effective.Before(existing.ClientUpdatedAt) {
			return ErrStaleWrite
		} else if effective.Equal(existing.ClientUpdatedAt) {
			effective = existing.ClientUpdatedAt.Add(db.From(ctx).TimePrecision())
		}

		if status != existing.Status && !CanTransition(existing.Status, status) {
			return &InvalidTransitionError{From: existing.Status, To: status}
		}

		hasNote := strings.TrimSpace(notes) != ""
		hasGitHubURL := githubIssueURL != nil && *githubIssueURL != ""
		if status == existing.Status && !hasNote && !hasGitHubURL {
			row = existing

			return nil
		}

		existing.Status = status
		if hasGitHubURL {
			url := *githubIssueURL
			existing.GitHubIssueURL = &url
		}
		if hasNote {
			existing.Context = contextValue(triageContext(existing.Context, effective, status, notes))
		}
		existing.ClientUpdatedAt = effective
		if err := model.Save(ctx, &existing); err != nil {
			return err
		}

		row = existing

		return nil
	})
	if err != nil {
		return models.FeedbackItem{}, err
	}

	return row, nil
}

// triageContext returns the item's capture context with one triage
// note appended under triage_notes. A context without a readable
// triage_notes list starts a fresh one; the rest of the capture
// context is carried over untouched. A later full-replace sync write
// replaces the whole context, notes included, per the upsert
// contract.
func triageContext(current *db.JSON[map[string]any], at time.Time, status, notes string) map[string]any {
	next := make(map[string]any)
	if current != nil {
		for key, value := range current.V {
			next[key] = value
		}
	}

	entries := []any{}
	if previous, ok := next["triage_notes"].([]any); ok {
		entries = append(entries, previous...)
	}
	entries = append(entries, map[string]any{
		"at":     at.UTC().Format(time.RFC3339Nano),
		"status": status,
		"notes":  notes,
	})
	next["triage_notes"] = entries

	return next
}

// AttachScreenshot stores an uploaded screenshot for a live feedback
// item and points the row at it. The stored file gets a generated
// name under feedback/<id>/ on the service's disk; the row's
// screenshot_path holds the disk path. A replaced screenshot's old
// file is left on disk: the previous screenshot_path may be a
// client-supplied path or URL this service does not own. The write
// carries the later of the stored client_updated_at and the server
// receipt time, so the attachment never moves client_updated_at
// backward (a capturing device's clock can be ahead of the server's)
// and a stale sync write cannot then win and clear it.
func (s *Service) AttachScreenshot(ctx context.Context, id uuid.UUID, upload *web.Upload) (models.FeedbackItem, error) {
	// Existence check first so a missing item never stores a file;
	// the locked re-read below is the authoritative check.
	if _, err := models.Find[models.FeedbackItem](ctx, id); err != nil {
		if db.IsNotFound(err) {
			return models.FeedbackItem{}, ErrNotFound
		}

		return models.FeedbackItem{}, err
	}

	path, err := upload.Store(ctx, storage.Use(s.disk), "feedback/"+id.String())
	if err != nil {
		return models.FeedbackItem{}, err
	}

	var row models.FeedbackItem
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockItem(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}
		if existing.DeletedAt != nil {
			return ErrNotFound
		}

		effective := normalizeTime(ctx, date.Now(ctx))
		if existing.ClientUpdatedAt.After(effective) {
			effective = existing.ClientUpdatedAt
		}
		if err := model.Update(ctx, &existing, db.Values{
			"screenshot_path":   path,
			"client_updated_at": effective,
		}); err != nil {
			return err
		}

		row = existing

		return nil
	})
	if err != nil {
		if derr := storage.Use(s.disk).Delete(ctx, path); derr != nil {
			laravel.Report(ctx, derr)
		}

		return models.FeedbackItem{}, err
	}

	// An attachment is a second chance to mirror (see
	// maybeAutoMirror): an item whose creating upsert could not
	// mirror yet — GitHub down, token configured later — is
	// mirrored now, with the screenshot included, instead of
	// waiting for the next client write.
	return s.maybeAutoMirror(ctx, row), nil
}

// ReadScreenshot returns the bytes of a live item's server-stored
// screenshot, for the web triage board to display. Only paths this
// server stored under feedback/<id>/ are served: an external URL or
// any other client-supplied path reports ErrNotFound (the board
// links external URLs directly), as do missing, soft-deleted, and
// screenshot-less items and files that are no longer on disk.
func (s *Service) ReadScreenshot(ctx context.Context, id uuid.UUID) ([]byte, error) {
	item, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if item.DeletedAt != nil || item.ScreenshotPath == nil || *item.ScreenshotPath == "" {
		return nil, ErrNotFound
	}

	path := *item.ScreenshotPath
	if !strings.HasPrefix(path, "feedback/"+id.String()+"/") {
		return nil, ErrNotFound
	}

	data, err := storage.Use(s.disk).Get(ctx, path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}

		return nil, err
	}

	return data, nil
}

// errConcurrentInsert marks a lost insert race in Upsert: another
// transaction created the row first, so the attempt rolls back and
// retries against the winner.
var errConcurrentInsert = errors.New("feedback: concurrent insert won the row")

// lockItem reads a feedback item for mutation inside a transaction,
// holding a row lock until that transaction ends, so the
// last-write-wins check and the write that follows it are serialized
// against other mutations of the same row. Soft-deleted rows are
// included; callers decide what a tombstone means for their
// operation.
func lockItem(ctx context.Context, id uuid.UUID) (models.FeedbackItem, error) {
	return model.Query[models.FeedbackItem]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// normalizeTime truncates t to the connection's timestamp precision.
// Bound timestamps are truncated on the way to the database, so an
// untruncated incoming client_updated_at would otherwise compare
// newer than its own stored form on every replay and advance
// updated_at each time.
func normalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}

func contextValue(value map[string]any) *db.JSON[map[string]any] {
	if value == nil {
		return nil
	}

	return &db.JSON[map[string]any]{V: value}
}
