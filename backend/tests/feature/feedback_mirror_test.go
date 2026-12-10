package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/services"
	feedbacksvc "app/services/feedback"
	"app/tests"
)

// fakeGitHubClient records every mirrored issue instead of calling
// GitHub. It hands out sequential issue URLs like the real API.
// calls holds issues actually created (what a later search finds);
// attempts counts every CreateIssue invocation, failed or not.
type fakeGitHubClient struct {
	calls    []feedbacksvc.GitHubIssueRequest
	attempts int
	err      error
	// loseResponses makes the next N creates record the issue but
	// report a lost response, like a connection dropping after
	// GitHub accepted the POST.
	loseResponses int
}

func (f *fakeGitHubClient) CreateIssue(_ context.Context, issue feedbacksvc.GitHubIssueRequest) (string, error) {
	f.attempts++
	if f.err != nil {
		return "", f.err
	}
	f.calls = append(f.calls, issue)
	url := fmt.Sprintf("https://github.com/husseymarcos/toro/issues/%d", len(f.calls))
	if f.loseResponses > 0 {
		f.loseResponses--

		return "", errors.New("github: connection reset after create")
	}

	return url, nil
}

// FindIssueByFeedbackID mirrors the real search: an issue is found
// when its body carries the exact feedback marker line.
func (f *fakeGitHubClient) FindIssueByFeedbackID(_ context.Context, feedbackID string) (string, bool, error) {
	for i, call := range f.calls {
		if hasExactMarkerLine(call.Body, "- Feedback item: "+feedbackID) {
			return fmt.Sprintf("https://github.com/husseymarcos/toro/issues/%d", i+1), true, nil
		}
	}

	return "", false, nil
}

// hasExactMarkerLine mirrors the real client's whole-line marker
// check: only a line equal to marker (after trimming) counts.
func hasExactMarkerLine(body, marker string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) == marker {
			return true
		}
	}

	return false
}

func mirrorService(fake *fakeGitHubClient, autoCategories ...string) *feedbacksvc.Service {
	return feedbacksvc.New("local", feedbacksvc.WithGitHubMirror(fake, autoCategories))
}

func TestMirrorToGitHubCreatesIssue(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{}
	svc := mirrorService(fake)

	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Message = "Rest timer freezes on the lock screen."
		f.ScreenName = ptrTo("ActiveWorkout")
		f.Context = &db.JSON[map[string]any]{V: map[string]any{"app_version": "0.1.0", "device": "iPhone 17 Pro"}}
		f.ScreenshotPath = ptrTo("feedback/" + "shot.png")
	})

	row, err := svc.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		t.Fatalf("MirrorToGitHub: %v", err)
	}

	wantURL := "https://github.com/husseymarcos/toro/issues/1"
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != wantURL {
		t.Errorf("returned github_issue_url = %v, want %s", row.GitHubIssueURL, wantURL)
	}
	if stored := findFeedback(t, client, item.ID); stored.GitHubIssueURL == nil || *stored.GitHubIssueURL != wantURL {
		t.Errorf("stored github_issue_url = %v, want %s", stored.GitHubIssueURL, wantURL)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("GitHub calls = %d, want 1", len(fake.calls))
	}

	call := fake.calls[0]
	if call.Title != "Rest timer freezes on the lock screen." {
		t.Errorf("issue title = %q, want the feedback message", call.Title)
	}
	if !slices.Equal(call.Labels, []string{"needs-triage", "bug"}) {
		t.Errorf("issue labels = %v, want [needs-triage bug]", call.Labels)
	}
	for _, want := range []string{
		"Rest timer freezes on the lock screen.",
		"ActiveWorkout",
		"iPhone 17 Pro",
		"0.1.0",
		"feedback/shot.png",
		item.ID.String(),
	} {
		if !strings.Contains(call.Body, want) {
			t.Errorf("issue body missing %q:\n%s", want, call.Body)
		}
	}
}

func TestMirrorToGitHubIsIdempotent(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{}
	svc := mirrorService(fake)

	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryUX
		f.Message = "The timer text is hard to read."
	})

	first, err := svc.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		t.Fatalf("first MirrorToGitHub: %v", err)
	}
	second, err := svc.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		t.Fatalf("second MirrorToGitHub: %v", err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("GitHub calls = %d, want exactly 1 across both mirrors", len(fake.calls))
	}
	if first.GitHubIssueURL == nil || second.GitHubIssueURL == nil || *first.GitHubIssueURL != *second.GitHubIssueURL {
		t.Errorf("mirror URLs = %v then %v, want the same stored URL", first.GitHubIssueURL, second.GitHubIssueURL)
	}

	// An item that already carries a URL (mirrored earlier, or set by
	// a client sync) is never sent to GitHub again.
	prelinked := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.GitHubIssueURL = ptrTo("https://github.com/husseymarcos/toro/issues/51")
	})
	row, err := svc.MirrorToGitHub(ctx, prelinked.ID)
	if err != nil {
		t.Fatalf("MirrorToGitHub on pre-linked item: %v", err)
	}
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/51" {
		t.Errorf("pre-linked row URL = %v, want it unchanged", row.GitHubIssueURL)
	}
	if len(fake.calls) != 1 {
		t.Errorf("GitHub calls after pre-linked mirror = %d, want still 1", len(fake.calls))
	}
}

func TestMirrorToGitHubLabelMapping(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{}
	svc := mirrorService(fake)

	cases := []struct {
		category string
		labels   []string
	}{
		{models.FeedbackCategoryBug, []string{"needs-triage", "bug"}},
		{models.FeedbackCategoryUX, []string{"needs-triage", "enhancement"}},
		{models.FeedbackCategoryIdea, []string{"needs-triage", "enhancement"}},
		{models.FeedbackCategoryCoach, []string{"needs-triage", "enhancement"}},
	}
	for i, tc := range cases {
		category := tc.category
		item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
			f.Category = category
			f.Message = "Label mapping probe for " + category + "."
		})

		if _, err := svc.MirrorToGitHub(ctx, item.ID); err != nil {
			t.Fatalf("mirror %s item: %v", category, err)
		}
		if got := fake.calls[i].Labels; !slices.Equal(got, tc.labels) {
			t.Errorf("%s labels = %v, want %v", category, got, tc.labels)
		}
	}
	if len(fake.calls) != len(cases) {
		t.Fatalf("GitHub calls = %d, want %d", len(fake.calls), len(cases))
	}
}

func TestMirrorToGitHubMissingTokenDisablesFeature(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	// No GitHub client configured, exactly as services.New leaves it
	// when GITHUB_TOKEN is unset.
	svc := feedbacksvc.New("local")

	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Message = "Mirroring is off without a token."
	})

	row, err := svc.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		t.Fatalf("MirrorToGitHub without token: %v, want a nil error (feature disabled, not failed)", err)
	}
	if row.GitHubIssueURL != nil {
		t.Errorf("returned github_issue_url = %v, want nil while disabled", row.GitHubIssueURL)
	}
	if stored := findFeedback(t, client, item.ID); stored.GitHubIssueURL != nil {
		t.Errorf("stored github_issue_url = %v, want nil while disabled", stored.GitHubIssueURL)
	}
	if out := logs.String(); !strings.Contains(out, "GITHUB_TOKEN") || !strings.Contains(out, "disabled") {
		t.Errorf("log output = %q, want a clear line naming the missing GITHUB_TOKEN and the disabled feature", out)
	}
}

func TestMirrorToGitHubClientErrorLeavesURLUnset(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{err: errors.New("github: boom")}
	svc := mirrorService(fake)

	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Message = "GitHub is down for this mirror."
	})

	if _, err := svc.MirrorToGitHub(ctx, item.ID); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("MirrorToGitHub err = %v, want the wrapped client error", err)
	}
	if stored := findFeedback(t, client, item.ID); stored.GitHubIssueURL != nil {
		t.Errorf("stored github_issue_url = %v, want nil after a failed mirror", stored.GitHubIssueURL)
	}

	// Once GitHub recovers, a retry mirrors cleanly (nothing was
	// stored, so no duplicate can result).
	fake.err = nil
	row, err := svc.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		t.Fatalf("retry MirrorToGitHub: %v", err)
	}
	if row.GitHubIssueURL == nil {
		t.Error("retry left github_issue_url nil, want the created issue URL")
	}
}

func TestFeedbackAutoMirrorOnUpsert(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{}
	svc := mirrorService(fake, models.FeedbackCategoryBug)

	at := time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC)

	bugID := uuid.New()
	row, created, err := svc.Upsert(ctx, feedbacksvc.Input{
		ID:              bugID,
		Category:        models.FeedbackCategoryBug,
		Message:         "Crash when syncing a run.",
		Status:          models.FeedbackStatusOpen,
		ClientUpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("bug Upsert: %v", err)
	}
	if !created {
		t.Error("bug Upsert created = false, want true for a new item")
	}
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Errorf("auto-mirrored bug URL = %v, want issues/1", row.GitHubIssueURL)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("GitHub calls = %d, want 1 after the bug upsert", len(fake.calls))
	}

	// Categories outside FEEDBACK_AUTO_MIRROR_CATEGORIES stay local.
	uxID := uuid.New()
	uxRow, _, err := svc.Upsert(ctx, feedbacksvc.Input{
		ID:              uxID,
		Category:        models.FeedbackCategoryUX,
		Message:         "A calmer rest timer, please.",
		Status:          models.FeedbackStatusOpen,
		ClientUpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("ux Upsert: %v", err)
	}
	if uxRow.GitHubIssueURL != nil {
		t.Errorf("ux github_issue_url = %v, want nil (not auto-mirrored)", uxRow.GitHubIssueURL)
	}
	if len(fake.calls) != 1 {
		t.Errorf("GitHub calls after ux upsert = %d, want still 1", len(fake.calls))
	}

	// Replaying the bug upsert must not create a second issue.
	replay, _, err := svc.Upsert(ctx, feedbacksvc.Input{
		ID:              bugID,
		Category:        models.FeedbackCategoryBug,
		Message:         "Crash when syncing a run.",
		Status:          models.FeedbackStatusOpen,
		ClientUpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("bug replay Upsert: %v", err)
	}
	if replay.GitHubIssueURL == nil || *replay.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Errorf("replayed bug URL = %v, want the stored issues/1", replay.GitHubIssueURL)
	}
	if len(fake.calls) != 1 {
		t.Errorf("GitHub calls after replay = %d, want still 1", len(fake.calls))
	}
}

func TestMirrorToGitHubNotFoundAndTombstone(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{}
	svc := mirrorService(fake)

	if _, err := svc.MirrorToGitHub(ctx, uuid.New()); !errors.Is(err, feedbacksvc.ErrNotFound) {
		t.Errorf("mirror missing item err = %v, want ErrNotFound", err)
	}

	trashed := client.Create(factories.FeedbackItem)
	trash(t, ctx, &trashed)
	if _, err := svc.MirrorToGitHub(ctx, trashed.ID); !errors.Is(err, feedbacksvc.ErrNotFound) {
		t.Errorf("mirror tombstone err = %v, want ErrNotFound", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("GitHub calls = %d, want 0 for missing/tombstoned items", len(fake.calls))
	}
}

func TestFeedbackUpsertNewerWritePreservesGitHubURL(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{}
	svc := mirrorService(fake, models.FeedbackCategoryBug)

	id := uuid.New()
	// Future-relative times: mirroring advances the stored
	// client_updated_at to the server receipt time, so the writes
	// below must be newer than real now to win last-write-wins.
	base := time.Now().UTC().Add(time.Hour)
	at := func(hours int) time.Time { return base.Add(time.Duration(hours) * time.Hour) }

	row, _, err := svc.Upsert(ctx, feedbacksvc.Input{
		ID:              id,
		Category:        models.FeedbackCategoryBug,
		Message:         "Crash on sync.",
		Status:          models.FeedbackStatusOpen,
		ClientUpdatedAt: at(0),
	})
	if err != nil {
		t.Fatalf("initial Upsert: %v", err)
	}
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Fatalf("initial URL = %v, want the mirrored issues/1", row.GitHubIssueURL)
	}

	// A strictly newer client write that omits github_issue_url
	// (the usual sync payload) updates the message but must not
	// clear the stored link — and must not create a second issue.
	row, _, err = svc.Upsert(ctx, feedbacksvc.Input{
		ID:              id,
		Category:        models.FeedbackCategoryBug,
		Message:         "Crash on sync, now with a stack trace.",
		Status:          models.FeedbackStatusInProgress,
		ClientUpdatedAt: at(1),
	})
	if err != nil {
		t.Fatalf("newer Upsert: %v", err)
	}
	if row.Message != "Crash on sync, now with a stack trace." {
		t.Errorf("message after newer write = %q, want the replacement", row.Message)
	}
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Errorf("URL after newer write = %v, want the preserved issues/1", row.GitHubIssueURL)
	}
	if fake.attempts != 1 || len(fake.calls) != 1 {
		t.Errorf("GitHub attempts/calls = %d/%d, want 1/1 (no second issue)", fake.attempts, len(fake.calls))
	}

	// An explicit non-empty URL still wins (client authority).
	explicit := "https://github.com/husseymarcos/toro/issues/99"
	row, _, err = svc.Upsert(ctx, feedbacksvc.Input{
		ID:              id,
		Category:        models.FeedbackCategoryBug,
		Message:         "Crash on sync, now with a stack trace.",
		Status:          models.FeedbackStatusInProgress,
		GitHubIssueURL:  &explicit,
		ClientUpdatedAt: at(2),
	})
	if err != nil {
		t.Fatalf("explicit-URL Upsert: %v", err)
	}
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != explicit {
		t.Errorf("URL after explicit write = %v, want %s", row.GitHubIssueURL, explicit)
	}
}

func TestMirrorToGitHubReconcilesLostCreateResponse(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	fake := &fakeGitHubClient{loseResponses: 1}
	svc := mirrorService(fake)

	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Message = "Response lost after GitHub created the issue."
	})

	// First attempt: GitHub created the issue but the response was
	// lost, so the mirror fails and nothing is stored.
	if _, err := svc.MirrorToGitHub(ctx, item.ID); err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("first mirror err = %v, want the lost-response error", err)
	}
	if stored := findFeedback(t, client, item.ID); stored.GitHubIssueURL != nil {
		t.Fatalf("stored URL after lost response = %v, want nil", stored.GitHubIssueURL)
	}
	if fake.attempts != 1 || len(fake.calls) != 1 {
		t.Fatalf("attempts/calls after first mirror = %d/%d, want 1/1", fake.attempts, len(fake.calls))
	}

	// Retry reconciles by feedback id: it stores the existing
	// issue URL without creating a second issue.
	row, err := svc.MirrorToGitHub(ctx, item.ID)
	if err != nil {
		t.Fatalf("retry mirror: %v", err)
	}
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Errorf("retry URL = %v, want the originally created issues/1", row.GitHubIssueURL)
	}
	if fake.attempts != 1 || len(fake.calls) != 1 {
		t.Errorf("attempts/calls after retry = %d/%d, want 1/1 (no duplicate create)", fake.attempts, len(fake.calls))
	}
}

func TestFeedbackScreenshotAttachRetriesAutoMirror(t *testing.T) {
	fake := &fakeGitHubClient{err: errors.New("github: down")}
	swap := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Services = laravel.BuildServices(func(env *config.Env, _ *laravel.App) services.Services {
			return services.Services{Feedback: feedbacksvc.New(
				env.String("FEEDBACK_SCREENSHOT_DISK", "local"),
				feedbacksvc.WithGitHubMirror(fake, []string{models.FeedbackCategoryBug}),
			)}
		})
	})
	client := tests.New(t, laraveltest.FakeDisk("local"), swap)
	token := feedbackToken(t, client)
	id := uuid.New()

	body := feedbackBody(id, feedbackT1)
	body["category"] = "bug"
	body["message"] = "Broken on the lock screen."
	res := client.WithToken(token).PutJSON(feedbackPath(id), body)
	res.AssertCreated()
	if got := res.JSON[models.FeedbackItem](); got.GitHubIssueURL != nil {
		t.Fatalf("URL after PUT with GitHub down = %v, want nil (mirror failed silently)", got.GitHubIssueURL)
	}
	if fake.attempts != 1 || len(fake.calls) != 0 {
		t.Fatalf("attempts/calls after PUT = %d/%d, want 1/0", fake.attempts, len(fake.calls))
	}

	// GitHub recovers; attaching the screenshot retries the mirror
	// and the issue now includes the screenshot.
	fake.err = nil
	upload := client.WithToken(token).Upload(feedbackPath(id)+"/screenshot", nil, webtest.FakeImage("screenshot", "lock-screen.png", 4, 4))
	upload.AssertOK()
	got := upload.JSON[models.FeedbackItem]()
	if got.GitHubIssueURL == nil || *got.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Errorf("URL after screenshot attach = %v, want issues/1", got.GitHubIssueURL)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("GitHub calls after attach = %d, want 1", len(fake.calls))
	}
	if want := "feedback/" + id.String() + "/"; !strings.Contains(fake.calls[0].Body, want) {
		t.Errorf("mirrored body missing the screenshot path prefix %q:\n%s", want, fake.calls[0].Body)
	}
}
