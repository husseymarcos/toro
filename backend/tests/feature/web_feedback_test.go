package feature_test

import (
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

// loginWebUser signs the test client in over the session, the same
// way the desktop dashboard is reached in a browser.
func loginWebUser(t *testing.T, client *laraveltest.Client) {
	t.Helper()

	createUser(t, client)

	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")
}

func onlyFeedbackItem(t *testing.T, client *laraveltest.Client) models.FeedbackItem {
	t.Helper()

	client.AssertDatabaseCount("feedback_items", 1)

	items, err := models.Query[models.FeedbackItem]().Get(client.Context())
	if err != nil {
		t.Fatalf("load feedback items: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("feedback items = %d, want 1", len(items))
	}

	return items[0]
}

func TestWebFeedbackSubmitRequiresLogin(t *testing.T) {
	client := tests.New(t)

	client.WithoutRedirects().
		Post("/feedback", url.Values{
			"category": {"bug"},
			"message":  {"The calendar froze."},
		}).
		AssertRedirectToRoute("login")

	client.AssertDatabaseEmpty("feedback_items")
}

func TestWebFeedbackSubmitCreatesItemWithCapturedContext(t *testing.T) {
	client := tests.New(t)
	loginWebUser(t, client)

	const agent = "ToroTestBrowser/1.0"

	// The dialog posts from /calendar and sends its route with the
	// query string attached; only the bare path is captured. The
	// redirect lands back on /calendar carrying the toast flash.
	res := client.WithHeader("User-Agent", agent).
		From("/calendar").
		Post("/feedback", url.Values{
			"category": {"bug"},
			"message":  {"The calendar froze when I dragged a run."},
			"route":    {"/calendar?month=2026-12"},
		})
	res.AssertOK().AssertInertia("Calendar").AssertFlash("feedback", "Thanks — feedback sent.")

	item := onlyFeedbackItem(t, client)
	if item.Category != "bug" || item.Status != models.FeedbackStatusOpen {
		t.Errorf("item = %+v, want a bug report with status open", item)
	}
	if item.Message != "The calendar froze when I dragged a run." {
		t.Errorf("message = %q, want the submitted message", item.Message)
	}
	if item.ScreenName == nil || *item.ScreenName != "/calendar" {
		t.Errorf("screen_name = %v, want /calendar (query stripped)", item.ScreenName)
	}
	if item.Context == nil {
		t.Fatal("context = nil, want the captured route, version, and user agent")
	}
	captured := item.Context.V
	if captured["source"] != "web" {
		t.Errorf("context source = %v, want web", captured["source"])
	}
	if captured["route"] != "/calendar" {
		t.Errorf("context route = %v, want /calendar", captured["route"])
	}
	if captured["app_version"] != laravel.Version {
		t.Errorf("context app_version = %v, want %q", captured["app_version"], laravel.Version)
	}
	if captured["user_agent"] != agent {
		t.Errorf("context user_agent = %v, want %q", captured["user_agent"], agent)
	}
}

func TestWebFeedbackSubmitFallsBackToRefererRoute(t *testing.T) {
	client := tests.New(t)
	loginWebUser(t, client)

	// No route field: the Referer's path is the capture route, and
	// the success redirect lands back there.
	client.From("/plans").
		Post("/feedback", url.Values{
			"category": {"idea"},
			"message":  {"Blocks should show weekly totals."},
		}).
		AssertOK().AssertInertia("Plans")

	item := onlyFeedbackItem(t, client)
	if item.ScreenName == nil || *item.ScreenName != "/plans" {
		t.Errorf("screen_name = %v, want /plans from the Referer", item.ScreenName)
	}
}

func TestWebFeedbackSubmitWithScreenshot(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	loginWebUser(t, client)

	png := webtest.FakeImage("screenshot", "calendar.png", 4, 4)
	res := client.From("/calendar").Upload("/feedback", url.Values{
		"category": {"ux"},
		"message":  {"The drag handle is hard to grab."},
		"route":    {"/calendar"},
	}, png)
	res.AssertOK().AssertFlash("feedback", "Thanks — feedback sent.")

	item := onlyFeedbackItem(t, client)
	if item.Category != "ux" {
		t.Errorf("category = %q, want ux", item.Category)
	}
	if item.ScreenshotPath == nil {
		t.Fatal("screenshot_path = nil, want the stored screenshot")
	}
	if !strings.HasPrefix(*item.ScreenshotPath, "feedback/"+item.ID.String()+"/") {
		t.Errorf("screenshot_path = %q, want it under feedback/%s/", *item.ScreenshotPath, item.ID)
	}
	if !strings.HasSuffix(*item.ScreenshotPath, ".png") {
		t.Errorf("screenshot_path = %q, want a .png suffix for PNG content", *item.ScreenshotPath)
	}
	client.Disk("local").AssertExists(*item.ScreenshotPath)
	client.Disk("local").AssertContents(*item.ScreenshotPath, string(png.Content))
}

func TestWebFeedbackSubmitValidationRedirectsBackWithErrors(t *testing.T) {
	client := tests.New(t)
	loginWebUser(t, client)

	// Missing message.
	client.From("/calendar").WithoutRedirects().
		Post("/feedback", url.Values{"category": {"bug"}}).
		AssertRedirectBackWithErrors("message")

	// Unknown category.
	client.From("/calendar").WithoutRedirects().
		Post("/feedback", url.Values{
			"category": {"praise"},
			"message":  {"Great app."},
		}).
		AssertRedirectBackWithErrors("category")

	// A screenshot that is not an image fails before anything is
	// recorded.
	client.From("/calendar").WithoutRedirects().
		Upload("/feedback", url.Values{
			"category": {"bug"},
			"message":  {"It broke."},
		}, webtest.File{
			Field:   "screenshot",
			Name:    "notes.png",
			Content: []byte("definitely not a png"),
		}).
		AssertRedirectBackWithErrors("screenshot")

	client.AssertDatabaseEmpty("feedback_items")
}

// TestWebFeedbackSubmitThroughService proves the web submit lands in
// the same store the REST/MCP paths read: the row is loadable by id
// with its server timestamps, ready for the triage board.
func TestWebFeedbackSubmitThroughService(t *testing.T) {
	client := tests.New(t)
	loginWebUser(t, client)

	client.From("/dashboard").
		Post("/feedback", url.Values{
			"category": {"coach"},
			"message":  {"Please soften the freight of hard weeks."},
			"route":    {"/dashboard"},
		}).
		AssertOK()

	item := onlyFeedbackItem(t, client)
	if item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() {
		t.Errorf("server timestamps = %v/%v, want both set", item.CreatedAt, item.UpdatedAt)
	}

	loaded, err := model.Find[models.FeedbackItem](client.Context(), item.ID)
	if err != nil {
		t.Fatalf("reload feedback item %s: %v", item.ID, err)
	}
	if loaded.Category != "coach" || loaded.Message != item.Message {
		t.Errorf("reloaded item = %+v, want the submitted coach report", loaded)
	}
}
