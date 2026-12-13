package app

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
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

var (
	feedbackStatuses = []string{
		models.FeedbackStatusOpen,
		models.FeedbackStatusInProgress,
		models.FeedbackStatusDone,
	}
	feedbackCategories = []string{
		models.FeedbackCategoryBug,
		models.FeedbackCategoryUX,
		models.FeedbackCategoryIdea,
		models.FeedbackCategoryCoach,
	}
)

// feedbackItemView is one row of the triage board. ScreenshotURL is
// resolved for the browser: an external URL stays as supplied, a
// server-stored path points at the screenshot route below, and any
// other client-supplied path has no URL (the board shows the path
// as text instead of guessing a location for it).
type feedbackItemView struct {
	ID             string         `json:"id"`
	Category       string         `json:"category"`
	Message        string         `json:"message"`
	ScreenName     *string        `json:"screen_name"`
	Context        map[string]any `json:"context"`
	ScreenshotPath *string        `json:"screenshot_path"`
	ScreenshotURL  *string        `json:"screenshot_url"`
	Status         string         `json:"status"`
	GitHubIssueURL *string        `json:"github_issue_url"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// Feedback lists live feedback items newest first, narrowable by
// the status and category query parameters. Unknown filter values
// fall back to no filter so a stale bookmark still shows the board.
// Counts describe the category-filtered set, before the status
// filter narrows the list, so the status segments stay meaningful
// under a category filter.
func Feedback(r *web.Request) *web.Response {
	svc := services.From(r).Feedback
	query := r.URL.Query()
	statusFilter := enumQuery(query.Get("status"), feedbackStatuses)
	categoryFilter := enumQuery(query.Get("category"), feedbackCategories)

	var category *string
	if categoryFilter != "" {
		category = &categoryFilter
	}

	// List with a status filter is a triage listing over live rows;
	// with none it is a full sync pull including tombstones. Merge
	// the three status listings to get every live item.
	counts := map[string]int{"total": 0}
	var all []models.FeedbackItem
	for _, status := range feedbackStatuses {
		s := status
		rows, err := svc.List(r, feedbacksvc.ListFilters{Status: &s, Category: category})
		if err != nil {
			return web.Fail(err)
		}
		counts[status] = len(rows)
		counts["total"] += len(rows)
		all = append(all, rows...)
	}

	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].UpdatedAt.Equal(all[j].UpdatedAt) {
			return all[i].UpdatedAt.After(all[j].UpdatedAt)
		}

		return all[i].ID.String() < all[j].ID.String()
	})

	items := make([]feedbackItemView, 0, len(all))
	for _, item := range all {
		if statusFilter != "" && item.Status != statusFilter {
			continue
		}
		items = append(items, feedbackView(item))
	}

	return inertia.Render("Feedback", inertia.Props{
		"items":            items,
		"filters":          map[string]any{"status": optString(statusFilter), "category": optString(categoryFilter)},
		"counts":           counts,
		"githubConfigured": svc.GitHubConfigured(),
	})
}

func feedbackView(item models.FeedbackItem) feedbackItemView {
	view := feedbackItemView{
		ID:             item.ID.String(),
		Category:       item.Category,
		Message:        item.Message,
		ScreenName:     item.ScreenName,
		ScreenshotPath: item.ScreenshotPath,
		ScreenshotURL:  screenshotURL(item),
		Status:         item.Status,
		GitHubIssueURL: item.GitHubIssueURL,
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
	if item.Context != nil {
		view.Context = item.Context.V
	}

	return view
}

func screenshotURL(item models.FeedbackItem) *string {
	if item.ScreenshotPath == nil || *item.ScreenshotPath == "" {
		return nil
	}

	path := *item.ScreenshotPath
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return &path
	}
	if strings.HasPrefix(path, "feedback/"+item.ID.String()+"/") {
		url := "/feedback/" + item.ID.String() + "/screenshot"

		return &url
	}

	return nil
}

type feedbackStatusForm struct {
	Status string `json:"status"`
	Notes  string `json:"notes"`
}

func (f *feedbackStatusForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.Required, rule.In(feedbackStatuses...)),
		rule.Field(&f.Notes, rule.Max(2000)),
	)
}

// FeedbackStatus moves one item through the triage flow and appends
// the optional note, through the same service write the MCP tools
// use. Invalid moves and stale writes redirect back with an error
// the board shows; a success flashes the shared status prop.
func FeedbackStatus(r *web.Request) *web.Response {
	id, ok := pathUUID(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	form, err := r.Validate[feedbackStatusForm]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := services.From(r).Feedback.Update(r, id, form.Status, strings.TrimSpace(form.Notes), nil, nil); err != nil {
		return feedbackActionFail(err)
	}

	return web.Back().With("status", "Feedback updated.")
}

type feedbackNotesForm struct {
	Notes string `json:"notes"`
}

func (f *feedbackNotesForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Notes, rule.Required, rule.Max(2000)),
	)
}

// FeedbackNotes appends a triage note without moving the item.
func FeedbackNotes(r *web.Request) *web.Response {
	id, ok := pathUUID(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	form, err := r.Validate[feedbackNotesForm]()
	if err != nil {
		return web.Fail(err)
	}
	if strings.TrimSpace(form.Notes) == "" {
		return web.Back().WithError("notes", "The notes field is required.").WithInput()
	}

	svc := services.From(r).Feedback
	item, err := svc.Get(r, id)
	if err != nil {
		return feedbackActionFail(err)
	}
	if item.DeletedAt != nil {
		return feedbackActionFail(feedbacksvc.ErrNotFound)
	}

	if _, err := svc.Update(r, id, item.Status, strings.TrimSpace(form.Notes), nil, nil); err != nil {
		return feedbackActionFail(err)
	}

	return web.Back().With("status", "Note added.")
}

// FeedbackMirror mirrors one item to GitHub Issues. Without a
// configured GitHub client it redirects back with an explanation
// instead of pretending to work; the board also disables the
// action in that state.
func FeedbackMirror(r *web.Request) *web.Response {
	id, ok := pathUUID(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	svc := services.From(r).Feedback
	if !svc.GitHubConfigured() {
		return web.Back().WithError("mirror", "GitHub mirroring is not configured. Set GITHUB_TOKEN to enable it.")
	}

	row, err := svc.MirrorToGitHub(r, id)
	if err != nil {
		if errors.Is(err, feedbacksvc.ErrNotFound) {
			return web.Back().WithError("mirror", "That feedback item no longer exists.")
		}
		laravel.Report(r, err)

		return web.Back().WithError("mirror", "GitHub mirroring failed. Try again later.")
	}

	message := "Feedback mirrored to GitHub."
	if row.GitHubIssueURL == nil || *row.GitHubIssueURL == "" {
		message = "GitHub mirroring is not configured. Set GITHUB_TOKEN to enable it."
	}

	return web.Back().With("status", message)
}

// FeedbackScreenshot serves a live item's server-stored screenshot
// image bytes for the board.
func FeedbackScreenshot(r *web.Request) *web.Response {
	id, ok := pathUUID(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	data, err := services.From(r).Feedback.ReadScreenshot(r, id)
	if err != nil {
		if errors.Is(err, feedbacksvc.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	return &web.Response{
		Status: http.StatusOK,
		Header: http.Header{
			"Content-Type":  {http.DetectContentType(data)},
			"Cache-Control": {"private, max-age=3600"},
		},
		Body: data,
	}
}

// feedbackActionFail renders a triage write failure as a redirect
// back to the board with the message in the status error field.
func feedbackActionFail(err error) *web.Response {
	if errors.Is(err, feedbacksvc.ErrNotFound) {
		return web.Back().WithError("status", "That feedback item no longer exists.")
	}
	if errors.Is(err, feedbacksvc.ErrStaleWrite) {
		return web.Back().WithError("status", "This item changed more recently elsewhere. Reload the page to see the latest version.")
	}
	if transition, ok := errors.AsType[*feedbacksvc.InvalidTransitionError](err); ok {
		return web.Back().WithError("status", fmt.Sprintf("Cannot move feedback status from %q to %q.", transition.From, transition.To))
	}

	return web.Fail(err)
}

func pathUUID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))

	return id, err == nil
}

// enumQuery returns value when it is one of allowed, else "" (no
// filter): the board treats an unknown filter as no filter.
func enumQuery(value string, allowed []string) string {
	if slices.Contains(allowed, value) {
		return value
	}

	return ""
}

func optString(value string) any {
	if value == "" {
		return nil
	}

	return value
}
