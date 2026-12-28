package feedback

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services/syncstore"
)

// maxIssueTitleRunes caps the mirrored GitHub issue title. The title
// comes from the feedback message's first line; longer messages are
// cut at a word boundary with an ellipsis so the issue list stays
// scannable.
const maxIssueTitleRunes = 200

// Option configures a Service.
type Option func(*Service)

// WithGitHubMirror enables GitHub mirroring through client and lists
// the feedback categories mirrored automatically after a successful
// upsert (FEEDBACK_AUTO_MIRROR_CATEGORIES). A nil client leaves
// mirroring disabled: MirrorToGitHub then returns the stored item
// unchanged and logs that GITHUB_TOKEN is not set.
func WithGitHubMirror(client GitHubClient, autoCategories []string) Option {
	return func(s *Service) {
		s.github = client
		s.autoMirror = map[string]bool{}
		for _, category := range autoCategories {
			s.autoMirror[category] = true
		}
	}
}

// GitHubConfigured reports whether GitHub mirroring has a client,
// that is, whether GITHUB_TOKEN was set when the service was built.
// The web triage board reads it to disable the mirror action when
// mirroring is off instead of offering a button that cannot work.
func (s *Service) GitHubConfigured() bool {
	return s.github != nil
}

// MirrorToGitHub creates a GitHub issue for the feedback item with
// the given id and stores its URL on the row, returning the updated
// item. The issue title is the message's first line, the body
// carries the capture context and screenshot link, and the labels
// are needs-triage plus bug for bug feedback or enhancement for
// every other category.
//
// Mirroring is idempotent: an item that already has a GitHub URL
// comes back unchanged and no second issue is created. That holds
// under concurrency too, because the row lock is held across the
// create. Soft-deleted and missing items report ErrNotFound. When
// the client can find issues by feedback id (GitHubIssueFinder), a
// retry whose first create reached GitHub but whose response or
// URL store was lost reconciles to that existing issue instead of
// posting a second one; GitHub search indexing lags briefly, so
// that reconciliation is best-effort, never a guarantee.
//
// When no GitHub client is configured (GITHUB_TOKEN unset) the
// feature is disabled: the stored item comes back unchanged, no
// error is reported, and a warning names the missing token. The
// client write time only ever advances, so a stale sync write
// cannot clear the stored URL afterwards.
func (s *Service) MirrorToGitHub(ctx context.Context, id uuid.UUID) (models.FeedbackItem, error) {
	item, err := s.Get(ctx, id)
	if err != nil {
		return models.FeedbackItem{}, err
	}
	if item.DeletedAt != nil {
		return models.FeedbackItem{}, ErrNotFound
	}
	if item.GitHubIssueURL != nil && *item.GitHubIssueURL != "" {
		return item, nil
	}
	if s.github == nil {
		slog.WarnContext(ctx, "feedback: GitHub mirroring is disabled because GITHUB_TOKEN is not set; skipping feedback item", "feedback_id", id.String())

		return item, nil
	}

	var row models.FeedbackItem
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := syncstore.Lock[models.FeedbackItem](ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}
		if existing.DeletedAt != nil {
			return ErrNotFound
		}
		if existing.GitHubIssueURL != nil && *existing.GitHubIssueURL != "" {
			row = existing

			return nil
		}

		url, err := s.createOrFindIssue(ctx, existing)
		if err != nil {
			return fmt.Errorf("feedback: mirror feedback item %s to GitHub: %w", id, err)
		}

		effective := syncstore.NormalizeTime(ctx, date.Now(ctx))
		if existing.ClientUpdatedAt.After(effective) {
			effective = existing.ClientUpdatedAt
		}
		if err := model.Update(ctx, &existing, db.Values{
			"github_issue_url":  url,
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

	if row.GitHubIssueURL != nil && *row.GitHubIssueURL != "" {
		slog.InfoContext(ctx, "feedback: mirrored feedback item to GitHub", "feedback_id", id.String(), "github_issue_url", *row.GitHubIssueURL)
	}

	return row, nil
}

// shouldAutoMirror reports whether a successful upsert of item
// should be followed by a mirror attempt: its category is listed in
// FEEDBACK_AUTO_MIRROR_CATEGORIES and it has no GitHub URL yet. The
// attempt runs even when mirroring is disabled, so the missing-token
// warning is logged instead of the feature failing silently.
func (s *Service) shouldAutoMirror(item models.FeedbackItem) bool {
	if !s.autoMirror[item.Category] {
		return false
	}

	return item.GitHubIssueURL == nil || *item.GitHubIssueURL == ""
}

// createOrFindIssue returns the GitHub issue URL for item,
// creating the issue only when none exists yet. A client that also
// implements GitHubIssueFinder is searched first by feedback id, so
// a create whose response was lost after GitHub accepted it does
// not produce a second issue on retry. A finder error fails the
// mirror rather than risking a blind duplicate create.
func (s *Service) createOrFindIssue(ctx context.Context, item models.FeedbackItem) (string, error) {
	if finder, ok := s.github.(GitHubIssueFinder); ok {
		url, found, err := finder.FindIssueByFeedbackID(ctx, item.ID.String())
		if err != nil {
			return "", err
		}
		if found {
			return url, nil
		}
	}

	return s.github.CreateIssue(ctx, GitHubIssueRequest{
		Title:  issueTitle(item.Message),
		Body:   issueBody(item),
		Labels: githubLabels(item.Category),
	})
}

// maybeAutoMirror mirrors item when its category is configured for
// automatic mirroring and it has no GitHub URL yet. Callers invoke
// it after the write that produced item commits (upsert, screenshot
// attachment) — never inside that write's transaction. A mirror
// failure never fails the write that already succeeded (feedback
// capture must not depend on GitHub being reachable); it is logged
// and reported, and the next write of the item retries because the
// URL is still empty. Note the create-then-upload flow: an item
// auto-mirrored by its creating upsert carries only the
// screenshot_path that write included; attaching a screenshot
// afterwards does not edit the GitHub issue (the client has no
// update operation in this iteration), it only triggers the mirror
// for items not yet mirrored.
func (s *Service) maybeAutoMirror(ctx context.Context, item models.FeedbackItem) models.FeedbackItem {
	if !s.shouldAutoMirror(item) {
		return item
	}

	mirrored, err := s.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		slog.ErrorContext(ctx, "feedback: automatic GitHub mirror failed", "feedback_id", item.ID.String(), "error", err.Error())
		laravel.Report(ctx, err)

		return item
	}

	return mirrored
}

// githubLabels maps a feedback category to its GitHub labels:
// needs-triage always, plus bug for bug reports and enhancement for
// every other category.
func githubLabels(category string) []string {
	if category == models.FeedbackCategoryBug {
		return []string{"needs-triage", "bug"}
	}

	return []string{"needs-triage", "enhancement"}
}

// issueTitle derives the GitHub issue title from the feedback
// message: its first non-empty line, trimmed, capped at
// maxIssueTitleRunes runes on a word boundary.
func issueTitle(message string) string {
	title := ""
	for line := range strings.SplitSeq(message, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			title = trimmed

			break
		}
	}

	runes := []rune(title)
	if len(runes) <= maxIssueTitleRunes {
		return title
	}

	cut := string(runes[:maxIssueTitleRunes])
	if idx := strings.LastIndex(cut, " "); idx > 0 {
		cut = cut[:idx]
	}

	return strings.TrimSpace(cut) + "…"
}

// issueBody renders the GitHub issue body: the full message, the
// capture context (screen, status, category, context JSON), and the
// screenshot when one was attached.
func issueBody(item models.FeedbackItem) string {
	var b strings.Builder

	b.WriteString(strings.TrimSpace(item.Message))
	b.WriteString("\n\n## Context\n\n")
	fmt.Fprintf(&b, "- Screen: %s\n", valueOr(item.ScreenName, "unknown"))
	fmt.Fprintf(&b, "- Category: %s\n", item.Category)
	fmt.Fprintf(&b, "- Status: %s\n", item.Status)
	fmt.Fprintf(&b, "- Feedback item: %s\n", item.ID.String())

	if item.Context != nil && len(item.Context.V) > 0 {
		encoded, err := json.MarshalIndent(item.Context.V, "", "  ")
		if err == nil {
			b.WriteString("\n```json\n")
			b.Write(encoded)
			b.WriteString("\n```\n")
		}
	}

	if item.ScreenshotPath != nil && *item.ScreenshotPath != "" {
		path := *item.ScreenshotPath
		b.WriteString("\n## Screenshot\n\n")
		if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
			fmt.Fprintf(&b, "[Screenshot](%s)\n", path)
		} else {
			fmt.Fprintf(&b, "`%s`\n", path)
		}
	}

	return strings.TrimSpace(b.String())
}

func valueOr(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}

	return *value
}
