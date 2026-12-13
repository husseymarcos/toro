// The web (Inertia) counterpart of the REST feedback handlers in
// feedback.go: the desktop quick-capture dialog posts here over the
// session instead of a bearer token, then lands back on the page it
// came from with a flash toast. Capture itself goes through the same
// shared feedback service as the API, MCP, and iOS paths.
package feedback

import (
	"net/url"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	feedbacksvc "app/services/feedback"
)

// Store records one quick-capture report from the desktop dashboard
// (POST /feedback, session-authenticated). The dialog sends the
// category, the message, the current route, and an optional
// screenshot (file upload or paste); the route, app version, and
// user agent land in the item's capture context so triage knows
// where the report was written. Success redirects back with a
// "feedback" flash the shell shows as a toast; validation failures
// redirect back with errors and old input, like every web form.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[webStoreRequest]()
	if err != nil {
		return web.Fail(err)
	}

	route := captureRoute(form.Route, r)

	row, _, err := services.From(r).Feedback.Upsert(r, feedbacksvc.Input{
		ID:       uuid.New(),
		Category: form.Category,
		Message:  form.Message,
		// ScreenName is a *string; an empty route stays nil so the
		// column reads NULL ("unknown") instead of "".
		ScreenName: screenOrNil(route),
		Context: map[string]any{
			"source":      "web",
			"route":       route,
			"app_version": laravel.Version,
			"user_agent":  r.Header.Get("User-Agent"),
		},
		Status:          models.FeedbackStatusOpen,
		ClientUpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		return web.Fail(err)
	}

	// The screenshot attaches through the same service entry point
	// as the REST upload. Validation already proved the file's type
	// and size, so a failure here is a storage error; the report
	// itself is already recorded.
	if form.Screenshot != nil {
		if _, err := services.From(r).Feedback.AttachScreenshot(r, row.ID, form.Screenshot); err != nil {
			return web.Fail(err)
		}
	}

	inertia.Flash(r, "feedback", "Thanks — feedback sent.")

	// Land back on the page the report was written from. The captured
	// route is a bare same-origin path, so it is safe to redirect to
	// directly; web.Back() alone can go stale (its previous-URL
	// fallback may name an older page, such as the sign-in form).
	if route != "" {
		return web.Redirect(route)
	}

	return web.Back()
}

type webStoreRequest struct {
	Category   string      `json:"category"`
	Message    string      `json:"message"`
	Route      string      `json:"route"`
	Screenshot *web.Upload `json:"screenshot"`
}

func (f *webStoreRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Category, rule.Required, rule.In(categories...)),
		rule.Field(&f.Message, rule.Required),
		rule.Field(&f.Route, rule.Max(512)),
		rule.Field(&f.Screenshot,
			rule.Mimes("png", "jpeg", "jpg"),
			rule.Max(maxScreenshotKilobytes),
		),
	)
}

// captureRoute resolves the route the report was written from: the
// dialog's current path wins, reduced to a bare path; a missing or
// malformed value falls back to the Referer's path. With neither,
// the route is unknown ("").
func captureRoute(sent string, r *web.Request) string {
	if path := barePath(sent); path != "" {
		return path
	}

	return barePath(r.Header.Get("Referer"))
}

// barePath reduces a client-supplied route or Referer to its path,
// dropping any query or fragment. A value without a leading slash
// (after parsing) is not a route this app serves, so it reads as
// unknown.
func barePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Path == "" || !strings.HasPrefix(parsed.Path, "/") {
		return ""
	}

	return parsed.Path
}

func screenOrNil(route string) *string {
	if route == "" {
		return nil
	}

	return &route
}
