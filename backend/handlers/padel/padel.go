// Package padel holds the REST handlers for padel matches
// (issue #79). The handlers stay thin: they validate input, call
// the shared padel service, and render the OpenAPI error shape
// ({error:{code, message, fields?}}). Responses mirror the
// OpenAPI PadelMatch schema.
package padel

import (
	"fmt"
	"net/url"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	"app/services/padel"
)

// maxOpponentNames bounds a padel match's opponents: a doubles
// game has at most two across the net.
const maxOpponentNames = 2

var (
	padelMatchStatuses = []string{
		models.PadelMatchStatusPlanned,
		models.PadelMatchStatusCompleted,
		models.PadelMatchStatusSkipped,
	}
	padelMatchResults = []string{
		models.PadelMatchResultWon,
		models.PadelMatchResultLost,
	}
)

// List is the delta pull: with updated_since, every row changed at
// or after that instant, tombstones included; without it, a full
// pull, tombstones included.
func List(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Padel.List(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(matchListDTO(rows))
}

// Show returns one padel match by id, including soft-deleted rows
// so clients can reconcile local state.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Padel.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(matchDTO(row))
}

// Upsert creates a padel match or replaces it in full. It answers
// 201 for a newly created row and 200 for a replacement or a
// superseded stale write, which returns the stored row unchanged.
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

	if len(form.OpponentNames) > maxOpponentNames {
		return validationFailed(map[string][]string{
			"opponent_names": {fmt.Sprintf("The opponent_names field must not have more than %d items.", maxOpponentNames)},
		})
	}

	playedDate, err := date.Parse(form.PlayedDate)
	if err != nil {
		return validationFailed(map[string][]string{
			"played_date": {"The played_date field must be a valid date in YYYY-MM-DD format."},
		})
	}

	row, created, err := services.From(r).Padel.Upsert(r, padel.Input{
		ID:              bodyID,
		PlayedDate:      playedDate,
		Status:          form.Status,
		DurationSec:     form.DurationSec,
		RPE:             form.RPE,
		PartnerName:     form.PartnerName,
		OpponentNames:   form.OpponentNames,
		Result:          form.Result,
		ScoreText:       form.ScoreText,
		Notes:           form.Notes,
		ClientUpdatedAt: form.ClientUpdatedAt,
	})
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(matchDTO(row))
	}

	return web.JSON(matchDTO(row))
}

// Destroy soft-deletes a padel match, last-write-wins on the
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

	row, err := services.From(r).Padel.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(matchDTO(row))
}

// matchResponse mirrors the OpenAPI PadelMatch schema.
type matchResponse struct {
	ID              uuid.UUID  `json:"id"`
	PlayedDate      date.Date  `json:"played_date"`
	Status          string     `json:"status"`
	DurationSec     *int64     `json:"duration_sec"`
	RPE             *float64   `json:"rpe"`
	PartnerName     *string    `json:"partner_name"`
	OpponentNames   []string   `json:"opponent_names"`
	Result          *string    `json:"result"`
	ScoreText       *string    `json:"score_text"`
	Notes           *string    `json:"notes"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func matchDTO(row models.PadelMatch) matchResponse {
	var opponents []string
	if row.OpponentNames != nil {
		opponents = (*row.OpponentNames).V
	}

	return matchResponse{
		ID:              row.ID,
		PlayedDate:      row.PlayedDate,
		Status:          row.Status,
		DurationSec:     row.DurationSec,
		RPE:             row.RPE,
		PartnerName:     row.PartnerName,
		OpponentNames:   opponents,
		Result:          row.Result,
		ScoreText:       row.ScoreText,
		Notes:           row.Notes,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func matchListDTO(rows []models.PadelMatch) []matchResponse {
	out := make([]matchResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, matchDTO(row))
	}

	return out
}

type upsertForm struct {
	ID              string    `json:"id"`
	PlayedDate      string    `json:"played_date"`
	Status          string    `json:"status"`
	DurationSec     *int64    `json:"duration_sec"`
	RPE             *float64  `json:"rpe"`
	PartnerName     *string   `json:"partner_name"`
	OpponentNames   []string  `json:"opponent_names"`
	Result          *string   `json:"result"`
	ScoreText       *string   `json:"score_text"`
	Notes           *string   `json:"notes"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *upsertForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.PlayedDate, rule.Required, rule.DateFormat("2006-01-02")),
		rule.Field(&f.Status, rule.Required, rule.In(padelMatchStatuses...)),
		rule.Field(&f.DurationSec, rule.Min[int64](0)),
		rule.Field(&f.RPE, rule.Between[float64](1, 10)),
		rule.Field(&f.Result, rule.In(padelMatchResults...)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id": true, "played_date": true, "status": true, "duration_sec": true,
	"rpe": true, "partner_name": true, "opponent_names": true,
	"result": true, "score_text": true, "notes": true,
	"client_updated_at": true,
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
