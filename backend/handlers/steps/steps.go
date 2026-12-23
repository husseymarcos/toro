// Package steps holds the REST handlers for hourly step
// buckets (issue #80) and the derived step summary. The
// handlers stay thin: they validate input, call the shared
// steps service, and render the OpenAPI error shape
// ({error:{code, message, fields?}}). Responses mirror the
// OpenAPI StepBucket schema.
package steps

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
	"app/services/steps"
)

// maxSummaryRangeDays bounds the derived summary range so one
// request cannot ask the service to zero-fill years of days.
const maxSummaryRangeDays = 366

// List is the delta pull: with updated_since, every row changed
// at or after that instant, tombstones included; without it, a
// full pull, tombstones included.
func List(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Steps.List(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(bucketListDTO(rows))
}

// Show returns one step bucket by id, including soft-deleted
// rows so clients can reconcile local state.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Steps.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(bucketDTO(row))
}

// Upsert creates a step bucket or replaces it in full. It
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

	bucketDate, err := date.Parse(form.Date)
	if err != nil {
		return validationFailed(map[string][]string{
			"date": {"The date field must be a valid date in YYYY-MM-DD format."},
		})
	}

	row, created, err := services.From(r).Steps.Upsert(r, steps.Input{
		ID:              bodyID,
		Date:            bucketDate,
		Hour:            form.Hour,
		Steps:           form.Steps,
		DistanceM:       form.DistanceM,
		ClientUpdatedAt: form.ClientUpdatedAt,
	})
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(bucketDTO(row))
	}

	return web.JSON(bucketDTO(row))
}

// Destroy soft-deletes a step bucket, last-write-wins on the
// optional client_updated_at query parameter (server receipt
// time when omitted).
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryTime(r.URL.Query(), "client_updated_at")
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Steps.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(bucketDTO(row))
}

// --- Derived summary (GET /api/steps/summary) ---

type summaryDayResponse struct {
	Date      date.Date `json:"date"`
	Steps     int64     `json:"steps"`
	DistanceM *float64  `json:"distance_m"`
}

type summaryHourResponse struct {
	Hour      int64    `json:"hour"`
	Steps     int64    `json:"steps"`
	DistanceM *float64 `json:"distance_m"`
}

type summaryWeekResponse struct {
	WeekStart date.Date `json:"week_start"`
	Steps     int64     `json:"steps"`
	DistanceM *float64  `json:"distance_m"`
}

type summaryResponse struct {
	From       date.Date             `json:"from"`
	To         date.Date             `json:"to"`
	On         date.Date             `json:"on"`
	Goal       *int64                `json:"goal"`
	TodaySteps int64                 `json:"today_steps"`
	Hourly     []summaryHourResponse `json:"hourly"`
	Daily      []summaryDayResponse  `json:"daily"`
	Weekly     []summaryWeekResponse `json:"weekly"`
}

// StepSummary is the derived read behind the dashboards: the
// fixed daily goal, today's total plus its 24 hourly buckets,
// daily totals for [from, to] (defaulting to the trailing
// seven days ending today), and the ISO weeks overlapping the
// range. `date` picks the hour-by-hour day (today by default).
func StepSummary(r *web.Request) *web.Response {
	query := r.URL.Query()

	today := date.Of(date.Now(r))
	from, to := today.AddDays(-6), today
	if parsed, present, resp := queryDate(query, "from"); resp != nil {
		return resp
	} else if present {
		from = parsed
	}
	if parsed, present, resp := queryDate(query, "to"); resp != nil {
		return resp
	} else if present {
		to = parsed
	}
	on := today
	if parsed, present, resp := queryDate(query, "date"); resp != nil {
		return resp
	} else if present {
		on = parsed
	}
	if to.Before(from) {
		return validationFailed(map[string][]string{
			"to": {"The to field must be on or after the from field."},
		})
	}
	if span := int(from.DaysUntil(to)) + 1; span > maxSummaryRangeDays {
		return validationFailed(map[string][]string{
			"from": {fmt.Sprintf("The from field range must not span more than %d days.", maxSummaryRangeDays)},
		})
	}

	svc := services.From(r)
	summary, err := svc.Steps.Summary(r, from, to, on)
	if err != nil {
		return web.Fail(err)
	}
	goal, err := svc.AppSettings.DailyStepGoal(r)
	if err != nil {
		return web.Fail(err)
	}

	hourly := make([]summaryHourResponse, 0, len(summary.Hourly))
	for _, h := range summary.Hourly {
		hourly = append(hourly, summaryHourResponse{Hour: h.Hour, Steps: h.Steps, DistanceM: h.DistanceM})
	}
	daily := make([]summaryDayResponse, 0, len(summary.Daily))
	for _, d := range summary.Daily {
		daily = append(daily, summaryDayResponse{Date: d.Date, Steps: d.Steps, DistanceM: d.DistanceM})
	}
	weekly := make([]summaryWeekResponse, 0, len(summary.Weekly))
	for _, w := range summary.Weekly {
		weekly = append(weekly, summaryWeekResponse{WeekStart: w.WeekStart, Steps: w.Steps, DistanceM: w.DistanceM})
	}

	return web.JSON(summaryResponse{
		From:       summary.From,
		To:         summary.To,
		On:         summary.On,
		Goal:       goal,
		TodaySteps: summary.TodaySteps,
		Hourly:     hourly,
		Daily:      daily,
		Weekly:     weekly,
	})
}

// SummaryDayView, SummaryHourView, SummaryWeekView, and
// SummaryView are the string-dated shapes the web dashboard
// renders; they carry the same numbers StepSummary returns.
type SummaryHourView struct {
	Hour      int64    `json:"hour"`
	Steps     int64    `json:"steps"`
	DistanceM *float64 `json:"distance_m"`
}

type SummaryDayView struct {
	Date      string   `json:"date"`
	Steps     int64    `json:"steps"`
	DistanceM *float64 `json:"distance_m"`
}

type SummaryWeekView struct {
	WeekStart string   `json:"week_start"`
	Steps     int64    `json:"steps"`
	DistanceM *float64 `json:"distance_m"`
}

type SummaryView struct {
	Goal       *int64            `json:"goal"`
	TodayDate  string            `json:"today_date"`
	TodaySteps int64             `json:"today_steps"`
	Hourly     []SummaryHourView `json:"hourly"`
	Daily      []SummaryDayView  `json:"daily"`
	Weekly     []SummaryWeekView `json:"weekly"`
}

// bucketResponse mirrors the OpenAPI StepBucket schema.
type bucketResponse struct {
	ID              uuid.UUID  `json:"id"`
	Date            date.Date  `json:"date"`
	Hour            int64      `json:"hour"`
	Steps           int64      `json:"steps"`
	DistanceM       *float64   `json:"distance_m"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func bucketDTO(row models.StepBucket) bucketResponse {
	return bucketResponse{
		ID:              row.ID,
		Date:            row.Date,
		Hour:            row.Hour,
		Steps:           row.Steps,
		DistanceM:       row.DistanceM,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func bucketListDTO(rows []models.StepBucket) []bucketResponse {
	out := make([]bucketResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, bucketDTO(row))
	}

	return out
}

type upsertForm struct {
	ID              string    `json:"id"`
	Date            string    `json:"date"`
	Hour            int64     `json:"hour"`
	Steps           int64     `json:"steps"`
	DistanceM       *float64  `json:"distance_m"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *upsertForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Date, rule.Required, rule.DateFormat("2006-01-02")),
		rule.Field(&f.Hour, rule.Between[int64](0, 23)),
		rule.Field(&f.Steps, rule.Min[int64](0)),
		rule.Field(&f.DistanceM, rule.Min[float64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id": true, "date": true, "hour": true, "steps": true,
	"distance_m": true, "client_updated_at": true,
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

// queryDate parses an optional YYYY-MM-DD query parameter. An
// absent parameter reports present=false; a malformed one is a
// 400 naming the parameter.
func queryDate(query url.Values, name string) (date.Date, bool, *web.Response) {
	raw := query.Get(name)
	if raw == "" {
		return date.Date{}, false, nil
	}

	parsed, err := date.Parse(raw)
	if err != nil {
		return date.Date{}, false, validationFailed(map[string][]string{
			name: {fmt.Sprintf("The %s field must be a valid date in YYYY-MM-DD format.", name)},
		})
	}

	return parsed, true, nil
}
