// Package trainingblocks holds the REST handlers for training
// blocks. The handlers stay thin: they validate input, call the
// shared training-block service, and render the OpenAPI error
// shape ({error:{code, message, fields?}}).
package trainingblocks

import (
	"fmt"
	"net/url"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	"app/services/guardrails"
	"app/services/trainingblocks"
)

var disciplines = []string{
	models.DisciplineLift,
	models.DisciplineRun,
	models.DisciplineBike,
	models.DisciplineSwim,
	models.DisciplineBrick,
}

var statuses = []string{
	models.TrainingBlockStatusPlanned,
	models.TrainingBlockStatusActive,
	models.TrainingBlockStatusCompleted,
	models.TrainingBlockStatusArchived,
}

// List is the delta pull: with updated_since, every row changed at
// or after that instant, tombstones included; without it, a full
// pull, tombstones included.
func List(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).TrainingBlocks.List(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(rows)
}

// Show returns one training block by id, including soft-deleted
// rows so clients can reconcile local state.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).TrainingBlocks.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(row)
}

// Upsert creates a training block or replaces it in full. It
// answers 201 for a newly created row and 200 for a replacement or
// a superseded stale write, which returns the stored row unchanged.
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
	if form.DisciplineFocus != nil && !slices.Contains(disciplines, *form.DisciplineFocus) {
		return validationFailed(map[string][]string{
			"discipline_focus": {"The selected discipline focus is invalid."},
		})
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

	startDate, dateResp := optionalDate(form.StartDate, "start_date")
	if dateResp != nil {
		return dateResp
	}
	endDate, dateResp := optionalDate(form.EndDate, "end_date")
	if dateResp != nil {
		return dateResp
	}

	overrideReason := ""
	if form.OverrideReason != nil {
		overrideReason = *form.OverrideReason
	}

	row, created, warnings, err := services.From(r).TrainingBlocks.Upsert(r, trainingblocks.Input{
		ID:              bodyID,
		Name:            form.Name,
		Goal:            form.Goal,
		DisciplineFocus: form.DisciplineFocus,
		StartDate:       startDate,
		EndDate:         endDate,
		Status:          form.Status,
		ClientUpdatedAt: form.ClientUpdatedAt,
		OverrideReason:  overrideReason,
	})
	if err != nil {
		return fail(err)
	}

	response := blockResponse{TrainingBlock: row, GuardrailWarnings: warnings}

	if created {
		return web.Created(response)
	}

	return web.JSON(response)
}

// blockResponse is the upsert response: the block row plus any
// advisory guardrail warnings from the write (omitted when empty).
type blockResponse struct {
	models.TrainingBlock

	GuardrailWarnings []guardrails.Violation `json:"guardrail_warnings,omitempty"`
}

// Destroy soft-deletes a training block, last-write-wins on the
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

	row, err := services.From(r).TrainingBlocks.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(row)
}

type upsertForm struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Goal            *string   `json:"goal"`
	DisciplineFocus *string   `json:"discipline_focus"`
	StartDate       *string   `json:"start_date"`
	EndDate         *string   `json:"end_date"`
	Status          string    `json:"status"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
	OverrideReason  *string   `json:"override_reason"`
}

func (f *upsertForm) Rules() validation.Rules {
	// discipline_focus and the optional dates are checked in the
	// handler, where nil (absent or null) is unambiguous.
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Name, rule.Required),
		rule.Field(&f.Status, rule.Required, rule.In(statuses...)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id": true, "name": true, "goal": true, "discipline_focus": true,
	"start_date": true, "end_date": true, "status": true, "client_updated_at": true,
	"override_reason": true,
}

// unknownFields reports JSON body keys outside the upsert contract
// (including server-managed timestamps) so they fail validation
// instead of being silently ignored.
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

func optionalDate(raw *string, name string) (*date.Date, *web.Response) {
	if raw == nil {
		return nil, nil
	}
	parsed, err := date.Parse(*raw)
	if err != nil {
		return nil, validationFailed(map[string][]string{
			name: {"The " + name + " field must be a valid date in YYYY-MM-DD format."},
		})
	}

	return &parsed, nil
}
