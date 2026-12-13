package feature_test

import (
	"net/url"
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
	"app/tests"
)

// boardClientTime is safely before every traveled test clock below,
// so server-time triage writes always win last-write-wins unless a
// test deliberately seeds a future client_updated_at.
var boardClientTime = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

func loginBoardUser(t *testing.T, client *laraveltest.Client) {
	t.Helper()

	createUser(t, client)
	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")
}

func seedBoardFeedback(t *testing.T, client *laraveltest.Client, mutate func(*models.FeedbackItem)) models.FeedbackItem {
	t.Helper()

	return client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.ClientUpdatedAt = boardClientTime
		if mutate != nil {
			mutate(f)
		}
	})
}

func boardPath(id uuid.UUID, action string) string {
	return "/feedback/" + id.String() + "/" + action
}

func TestFeedbackBoardListsFiltersAndCounts(t *testing.T) {
	client := tests.New(t)
	loginBoardUser(t, client)

	client.TravelTo(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC))
	older := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Status = models.FeedbackStatusOpen
		f.Message = "Rest timer freezes on the lock screen."
	})

	client.TravelTo(time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC))
	newer := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryIdea
		f.Status = models.FeedbackStatusDone
		f.Message = "Add a plate calculator to the logger."
	})

	trashed := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Status = models.FeedbackStatusOpen
		f.Message = "Deleted feedback must not show on the board."
	})
	trash(t, client.Context(), &trashed)

	// Unfiltered: live items only, newest first, no GitHub configured.
	client.Get("/feedback").
		AssertOK().
		AssertInertia("Feedback").
		AssertProp("githubConfigured", false).
		AssertProp("items.0.id", newer.ID.String()).
		AssertProp("items.1.id", older.ID.String()).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("items", 2).
				Equals("counts.total", 2).
				Equals("counts.open", 1).
				Equals("counts.in_progress", 0).
				Equals("counts.done", 1)
		})

	// Status filter narrows the list; counts keep describing the
	// category-filtered set so the segments stay meaningful.
	client.Get("/feedback?status=open").
		AssertOK().
		AssertInertia("Feedback").
		AssertProp("filters.status", "open").
		AssertProp("items.0.id", older.ID.String()).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("items", 1).
				Equals("counts.total", 2).
				Equals("counts.open", 1).
				Equals("counts.done", 1)
		})

	// Category filter narrows both list and counts.
	client.Get("/feedback?category=idea").
		AssertOK().
		AssertInertia("Feedback").
		AssertProp("filters.category", "idea").
		AssertProp("items.0.id", newer.ID.String()).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("items", 1).
				Equals("counts.total", 1).
				Equals("counts.done", 1).
				Equals("counts.open", 0)
		})

	// An unknown filter value falls back to no filter.
	client.Get("/feedback?status=bogus&category=praise").
		AssertOK().
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("items", 2)
		})
}

func TestFeedbackBoardStatusChangePersists(t *testing.T) {
	client := tests.New(t)
	loginBoardUser(t, client)
	client.TravelTo(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC))

	item := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Status = models.FeedbackStatusOpen
		f.Context = &db.JSON[map[string]any]{V: map[string]any{"app_version": "0.1.0"}}
	})

	client.From("/feedback").
		Post(boardPath(item.ID, "status"), url.Values{
			"status": {"in_progress"},
			"notes":  {"Looking into the lock-screen timer."},
		}).
		AssertOK().
		AssertInertia("Feedback").
		AssertProp("status", "Feedback updated.")

	stored := findFeedback(t, client, item.ID)
	if stored.Status != models.FeedbackStatusInProgress {
		t.Errorf("stored status = %q after board change, want in_progress", stored.Status)
	}
	if stored.Context == nil {
		t.Fatal("stored context = nil after board note, want triage_notes appended")
	}
	notes, ok := stored.Context.V["triage_notes"].([]any)
	if !ok || len(notes) != 1 {
		t.Fatalf("triage_notes = %v, want one appended note", stored.Context.V["triage_notes"])
	}
	if note, ok := notes[0].(map[string]any); !ok || note["notes"] != "Looking into the lock-screen timer." || note["status"] != "in_progress" {
		t.Errorf("appended note = %v, want the board note at in_progress", notes[0])
	}
	if stored.Context.V["app_version"] != "0.1.0" {
		t.Errorf("capture context lost after board note: %v", stored.Context.V)
	}

	// open -> in_progress -> done persists too, then the flow
	// refuses to move backwards and the stored status stays done.
	client.From("/feedback").
		Post(boardPath(item.ID, "status"), url.Values{"status": {"done"}}).
		AssertOK().
		AssertProp("status", "Feedback updated.")
	if got := findFeedback(t, client, item.ID); got.Status != models.FeedbackStatusDone {
		t.Fatalf("stored status = %q, want done", got.Status)
	}

	client.From("/feedback").WithoutRedirects().
		Post(boardPath(item.ID, "status"), url.Values{"status": {"open"}}).
		AssertRedirectBackWithErrors("status")
	if got := findFeedback(t, client, item.ID); got.Status != models.FeedbackStatusDone {
		t.Errorf("stored status = %q after invalid move, want done unchanged", got.Status)
	}

	// An unknown status value never reaches the service.
	client.From("/feedback").WithoutRedirects().
		Post(boardPath(item.ID, "status"), url.Values{"status": {"closed"}}).
		AssertRedirectBackWithErrors("status")
}

func TestFeedbackBoardNotesAppendWithoutStatusChange(t *testing.T) {
	client := tests.New(t)
	loginBoardUser(t, client)
	client.TravelTo(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC))

	item := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Status = models.FeedbackStatusInProgress
	})

	client.From("/feedback").
		Post(boardPath(item.ID, "notes"), url.Values{"notes": {"Reproduces on iPhone 17 Pro."}}).
		AssertOK().
		AssertProp("status", "Note added.")

	stored := findFeedback(t, client, item.ID)
	if stored.Status != models.FeedbackStatusInProgress {
		t.Errorf("stored status = %q after note, want in_progress unchanged", stored.Status)
	}
	if stored.Context == nil {
		t.Fatal("stored context = nil after note, want triage_notes appended")
	}
	notes, ok := stored.Context.V["triage_notes"].([]any)
	if !ok || len(notes) != 1 {
		t.Fatalf("triage_notes = %v, want one appended note", stored.Context.V["triage_notes"])
	}

	// A blank note is validation, not a write.
	client.From("/feedback").WithoutRedirects().
		Post(boardPath(item.ID, "notes"), url.Values{"notes": {"   "}}).
		AssertRedirectBackWithErrors("notes")
}

func TestFeedbackBoardStaleWriteShowsError(t *testing.T) {
	client := tests.New(t)
	loginBoardUser(t, client)

	// The capturing device clock is ahead of the server: a
	// server-time board write behind it must be refused, not
	// silently dropped or allowed to override.
	client.TravelTo(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC))
	item := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Status = models.FeedbackStatusOpen
		f.ClientUpdatedAt = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	})

	client.From("/feedback").WithoutRedirects().
		Post(boardPath(item.ID, "status"), url.Values{"status": {"in_progress"}}).
		AssertRedirectBackWithErrors("status").
		AssertInvalidMessage("status", "This item changed more recently elsewhere. Reload the page to see the latest version.")

	if got := findFeedback(t, client, item.ID); got.Status != models.FeedbackStatusOpen {
		t.Errorf("stored status = %q after stale write, want open unchanged", got.Status)
	}
}

func TestFeedbackBoardMirrorDisabledWhenGitHubNotConfigured(t *testing.T) {
	client := tests.New(t)
	loginBoardUser(t, client)

	item := seedBoardFeedback(t, client, nil)

	client.Get("/feedback").
		AssertOK().
		AssertProp("githubConfigured", false)

	client.From("/feedback").WithoutRedirects().
		Post(boardPath(item.ID, "mirror"), url.Values{}).
		AssertRedirectBackWithErrors("mirror").
		AssertInvalidMessage("mirror", "GitHub mirroring is not configured. Set GITHUB_TOKEN to enable it.")

	if got := findFeedback(t, client, item.ID); got.GitHubIssueURL != nil {
		t.Errorf("github_issue_url = %v after unconfigured mirror, want nil", *got.GitHubIssueURL)
	}
}

func TestFeedbackBoardMirrorViaWeb(t *testing.T) {
	fake := &fakeGitHubClient{}
	client := tests.New(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		original := options.Services
		options.Services = func(env *config.Env, app *laravel.App) any {
			built := original(env, app)
			built.(*services.Services).Feedback = mirrorService(fake)

			return built
		}
	}))
	loginBoardUser(t, client)
	client.TravelTo(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC))

	item := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Message = "Rest timer freezes on the lock screen."
	})

	client.Get("/feedback").AssertOK().AssertProp("githubConfigured", true)

	client.From("/feedback").
		Post(boardPath(item.ID, "mirror"), url.Values{}).
		AssertOK().
		AssertProp("status", "Feedback mirrored to GitHub.")

	if len(fake.calls) != 1 {
		t.Fatalf("GitHub calls = %d, want 1 mirrored issue", len(fake.calls))
	}
	stored := findFeedback(t, client, item.ID)
	if stored.GitHubIssueURL == nil || *stored.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/1" {
		t.Errorf("stored github_issue_url = %v, want the mirrored issue URL", stored.GitHubIssueURL)
	}

	// Mirroring again is idempotent: no second GitHub issue.
	client.From("/feedback").WithoutRedirects().
		Post(boardPath(item.ID, "mirror"), url.Values{}).
		AssertRedirectBack()
	if len(fake.calls) != 1 {
		t.Errorf("GitHub calls after remirror = %d, want still 1", len(fake.calls))
	}
}

func TestFeedbackBoardScreenshotServing(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	token := feedbackToken(t, client)
	id := uuid.New()
	putFeedback(t, client, token, id, feedbackT1)

	png := webtest.FakeImage("screenshot", "lock-screen.png", 4, 4)
	client.WithToken(token).Upload(feedbackPath(id)+"/screenshot", nil, png).AssertOK()

	// feedbackToken already created the single user; just sign in.
	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")

	// The board points server-stored screenshots at the board route.
	client.Get("/feedback").
		AssertOK().
		AssertProp("items.0.screenshot_url", "/feedback/"+id.String()+"/screenshot")

	res := client.Get("/feedback/" + id.String() + "/screenshot")
	res.AssertOK().AssertHeader("Content-Type", "image/png")
	if res.Body != string(png.Content) {
		t.Errorf("served screenshot bytes differ from the uploaded PNG (%d bytes served)", len(res.Body))
	}

	// An external screenshot URL is linked as supplied, not proxied.
	external := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryCoach
		f.ScreenshotPath = ptrTo("https://example.com/lock-screen.png")
	})
	client.Get("/feedback?category=coach").
		AssertOK().
		AssertProp("items.0.id", external.ID.String()).
		AssertProp("items.0.screenshot_url", "https://example.com/lock-screen.png")

	// A client-supplied non-URL path is never served from disk.
	other := seedBoardFeedback(t, client, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryUX
		f.ScreenshotPath = ptrTo("feedback/someone-elses/shot.png")
	})
	client.Get(boardPath(other.ID, "screenshot")).AssertNotFound()
	client.Get("/feedback?category=ux").
		AssertOK().
		AssertProp("items.0.screenshot_url", nil).
		AssertProp("items.0.screenshot_path", "feedback/someone-elses/shot.png")
}

func TestFeedbackBoardGuestsRedirectToLogin(t *testing.T) {
	client := tests.New(t)
	id := uuid.New()

	for _, tc := range []struct {
		name string
		do   func() *webtest.Response
	}{
		{"screenshot", func() *webtest.Response { return client.WithoutRedirects().Get(boardPath(id, "screenshot")) }},
		{"status", func() *webtest.Response {
			return client.WithoutRedirects().Post(boardPath(id, "status"), url.Values{"status": {"done"}})
		}},
		{"notes", func() *webtest.Response {
			return client.WithoutRedirects().Post(boardPath(id, "notes"), url.Values{"notes": {"hi"}})
		}},
		{"mirror", func() *webtest.Response {
			return client.WithoutRedirects().Post(boardPath(id, "mirror"), url.Values{})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.do().AssertRedirectToRoute("login")
		})
	}
}
