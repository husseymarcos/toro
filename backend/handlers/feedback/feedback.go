// Package feedback holds the handlers for feedback items: the REST
// handlers here, plus the session-authenticated web quick-capture
// submit in feedback_web.go. The handlers stay thin: they validate
// input and call the shared feedback service. REST failures render
// the OpenAPI error shape ({error:{code, message, fields?}}) that
// openapi.yaml promises API clients; the web submit redirects back
// with errors and a toast flash instead.
package feedback

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	feedbacksvc "app/services/feedback"
)

// maxScreenshotKilobytes is the screenshot size limit: 5 MiB. File
// sizes in validation rules are measured in kilobytes.
const maxScreenshotKilobytes = 5120

var (
	categories = []string{
		models.FeedbackCategoryBug,
		models.FeedbackCategoryUX,
		models.FeedbackCategoryIdea,
		models.FeedbackCategoryCoach,
	}
	statuses = []string{
		models.FeedbackStatusOpen,
		models.FeedbackStatusInProgress,
		models.FeedbackStatusDone,
	}
)

// Index lists feedback items. With updated_since it is an ADR-0001
// delta pull (soft-deleted rows included); with status and/or
// category it is a triage listing over live rows.
func Index(r *web.Request) *web.Response {
	filters, resp := listFilters(r.URL.Query())
	if resp != nil {
		return resp
	}

	items, err := services.From(r).Feedback.List(r, filters)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(items)
}

// Show returns one feedback item by id, including soft-deleted rows.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	item, err := services.From(r).Feedback.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(item)
}

// Upsert creates a feedback item or replaces it in full
// (PUT /api/feedback-items/{id}, idempotent upsert). It answers 201
// for a newly created row and 200 for a replacement or a superseded
// stale write, which returns the stored row unchanged.
func Upsert(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[upsertRequest]()
	if err != nil {
		return fail(err)
	}
	if form.ID != id {
		return validationFailed(map[string][]string{
			"id": {"The id field must match the id in the path."},
		})
	}

	row, created, err := services.From(r).Feedback.Upsert(r, feedbacksvc.Input{
		ID:              form.ID,
		Category:        form.Category,
		Message:         form.Message,
		ScreenName:      form.ScreenName,
		Context:         form.Context,
		ScreenshotPath:  form.ScreenshotPath,
		Status:          form.Status,
		GitHubIssueURL:  form.GitHubIssueURL,
		ClientUpdatedAt: form.ClientUpdatedAt,
	})
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(row)
	}

	return web.JSON(row)
}

// Patch moves a feedback item through the triage flow
// (open -> in_progress -> done, or open -> done). An invalid
// transition is a 422; a stale write is a no-op returning the stored
// row.
func Patch(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[patchRequest]()
	if err != nil {
		return fail(err)
	}

	row, err := services.From(r).Feedback.Transition(r, id, form.Status, form.ClientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(row)
}

// Destroy soft-deletes a feedback item, last-write-wins on the
// optional client_updated_at query parameter (server receipt time
// when omitted).
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryTime(r.URL.Query(), "client_updated_at")
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Feedback.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(row)
}

// Screenshot stores an uploaded screenshot (multipart field
// "screenshot", PNG or JPEG, at most 5 MiB) on the configured disk
// and returns the updated feedback item.
func Screenshot(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[screenshotRequest]()
	if err != nil {
		return fail(err)
	}

	row, err := services.From(r).Feedback.AttachScreenshot(r, id, form.Screenshot)
	if err != nil {
		return fail(err)
	}

	return web.JSON(row)
}

type upsertRequest struct {
	ID              uuid.UUID      `json:"id"`
	Category        string         `json:"category"`
	Message         string         `json:"message"`
	ScreenName      *string        `json:"screen_name"`
	Context         map[string]any `json:"context"`
	ScreenshotPath  *string        `json:"screenshot_path"`
	Status          string         `json:"status"`
	GitHubIssueURL  *string        `json:"github_issue_url"`
	ClientUpdatedAt time.Time      `json:"client_updated_at"`
}

func (f *upsertRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required),
		rule.Field(&f.Category, rule.Required, rule.In(categories...)),
		rule.Field(&f.Message, rule.Required),
		rule.Field(&f.Status, rule.Required, rule.In(statuses...)),
		rule.Field(&f.GitHubIssueURL, rule.URL),
		rule.Field(&f.ClientUpdatedAt, rule.Required),
	)
}

type patchRequest struct {
	Status          string     `json:"status"`
	ClientUpdatedAt *time.Time `json:"client_updated_at"`
}

func (f *patchRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.Required, rule.In(statuses...)),
	)
}

type screenshotRequest struct {
	Screenshot *web.Upload `json:"screenshot"`
}

func (f *screenshotRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Screenshot,
			rule.Required,
			rule.Mimes("png", "jpeg", "jpg"),
			rule.Max(maxScreenshotKilobytes),
		),
	)
}

// fail renders service and validation errors in the shape
// openapi.yaml documents: validation failures are 400
// validation_failed with per-field messages, a missing row is 404
// not_found, and an invalid status transition is 422
// invalid_status_transition. Anything else is a server failure for
// web.Fail to report.
func fail(err error) *web.Response {
	if inputErr, ok := errors.AsType[*web.InputError](err); ok {
		fields := make(map[string][]string, len(inputErr.Fields))
		for _, field := range inputErr.Fields {
			fields[field.Field] = field.Messages
		}

		return validationFailed(fields)
	}

	if errors.Is(err, feedbacksvc.ErrNotFound) || db.IsNotFound(err) {
		return notFound()
	}

	if transition, ok := errors.AsType[*feedbacksvc.InvalidTransitionError](err); ok {
		message := fmt.Sprintf("Cannot move feedback status from %q to %q.", transition.From, transition.To)

		return errorResponse(http.StatusUnprocessableEntity, "invalid_status_transition", message, map[string][]string{
			"status": {message},
		})
	}

	return web.Fail(err)
}

func validationFailed(fields map[string][]string) *web.Response {
	return errorResponse(http.StatusBadRequest, "validation_failed", "The given data failed validation.", fields)
}

func notFound() *web.Response {
	return errorResponse(http.StatusNotFound, "not_found", "No resource found with the given id.", nil)
}

func errorResponse(status int, code, message string, fields map[string][]string) *web.Response {
	errBody := map[string]any{
		"code":    code,
		"message": message,
	}
	if fields != nil {
		errBody["fields"] = fields
	}

	return web.JSON(map[string]any{"error": errBody}).WithStatus(status)
}

func pathID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))

	return id, err == nil
}

// listFilters parses and validates the list query parameters.
// Unlike r.Query, a malformed parameter here is a contract error
// (400), not something to silently drop: a client delta-pulling with
// a garbled updated_since must not receive a full pull instead.
func listFilters(query url.Values) (feedbacksvc.ListFilters, *web.Response) {
	var filters feedbacksvc.ListFilters

	updatedSince, resp := queryTime(query, "updated_since")
	if resp != nil {
		return filters, resp
	}
	filters.UpdatedSince = updatedSince

	if status := query.Get("status"); status != "" {
		if !slices.Contains(statuses, status) {
			return filters, validationFailed(map[string][]string{
				"status": {"The selected status is invalid."},
			})
		}
		filters.Status = &status
	}
	if category := query.Get("category"); category != "" {
		if !slices.Contains(categories, category) {
			return filters, validationFailed(map[string][]string{
				"category": {"The selected category is invalid."},
			})
		}
		filters.Category = &category
	}

	return filters, nil
}

// queryTime parses an optional RFC 3339 query parameter. An absent
// or blank parameter is nil with no response; a malformed one is a
// 400 naming the parameter.
func queryTime(query url.Values, name string) (*time.Time, *web.Response) {
	raw := query.Get(name)
	if raw == "" {
		return nil, nil
	}

	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil, validationFailed(map[string][]string{
			name: {fmt.Sprintf("The %s field must be a valid RFC 3339 timestamp.", name)},
		})
	}

	return &parsed, nil
}
