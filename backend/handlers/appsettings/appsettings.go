// Package appsettings holds the REST handlers for the
// synced singleton app-settings row (issue #80). The handlers
// stay thin: they validate input, call the shared appsettings
// service, and render the OpenAPI error shape
// ({error:{code, message, fields?}}). Responses mirror the
// OpenAPI AppSettings schema.
package appsettings

import (
	"fmt"
	"net/url"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	"app/services/appsettings"
)

// List is the delta pull: with updated_since, every row changed
// at or after that instant, tombstones included; without it, a
// full pull, tombstones included.
func List(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).AppSettings.List(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(settingsListDTO(rows))
}

// Show returns the app settings by id, including soft-deleted
// rows so clients can reconcile local state.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).AppSettings.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(settingsDTO(row))
}

// Upsert creates the app settings or replaces them in full. It
// answers 201 for a newly created row and 200 for a
// replacement or a superseded stale write, which returns the
// stored row unchanged.
func Upsert(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[upsertForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFields(r); len(fields) > 0 {
		return validationFailed(fields)
	}

	bodyID, err := uuid.Parse(form.ID)
	if err != nil {
		return validationFailed(map[string][]string{
			"id": {"The id field must be a valid UUID."},
		})
	}
	if bodyID != id {
		return validationFailed(map[string][]string{
			"id": {"The id field must match the id in the path."},
		})
	}

	row, created, err := services.From(r).AppSettings.Upsert(r, appsettings.Input{
		ID:              bodyID,
		DailyStepGoal:   form.DailyStepGoal,
		ClientUpdatedAt: form.ClientUpdatedAt,
	})
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(settingsDTO(row))
	}

	return web.JSON(settingsDTO(row))
}

// Destroy soft-deletes the app settings, last-write-wins on
// the optional client_updated_at query parameter (server
// receipt time when omitted).
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryTime(r.URL.Query(), "client_updated_at")
	if resp != nil {
		return resp
	}

	row, err := services.From(r).AppSettings.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(settingsDTO(row))
}

// settingsResponse mirrors the OpenAPI AppSettings schema.
type settingsResponse struct {
	ID              uuid.UUID  `json:"id"`
	DailyStepGoal   *int64     `json:"daily_step_goal"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func settingsDTO(row models.AppSettings) settingsResponse {
	return settingsResponse{
		ID:              row.ID,
		DailyStepGoal:   row.DailyStepGoal,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func settingsListDTO(rows []models.AppSettings) []settingsResponse {
	out := make([]settingsResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, settingsDTO(row))
	}

	return out
}

type upsertForm struct {
	ID              string    `json:"id"`
	DailyStepGoal   *int64    `json:"daily_step_goal"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *upsertForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.DailyStepGoal, rule.Min[int64](1)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id": true, "daily_step_goal": true, "client_updated_at": true,
}

// unknownFields reports JSON body keys outside the upsert
// contract (including server-managed timestamps) so they fail
// validation instead of being silently ignored.
func unknownFields(r *web.Request) map[string][]string {
	raw, err := r.JSON[map[string]any]()
	if err != nil {
		return nil
	}

	fields := map[string][]string{}
	for key := range raw {
		if !allowedUpsertKeys[key] {
			fields[key] = []string{"The " + key + " field is not allowed."}
		}
	}

	return fields
}

func pathID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))

	return id, err == nil
}

// queryTime parses an optional RFC 3339 query parameter. An
// absent or blank parameter is nil with no response; a
// malformed one is a 400 naming the parameter.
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
