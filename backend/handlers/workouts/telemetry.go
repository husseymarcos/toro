package workouts

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	workoutsvc "app/services/workouts"
)

// Telemetry upload limits from the contract (see openapi.yaml):
// the encoded route polyline carries at most 200000 characters and
// a splits document at most 10000 entries. A marathon route at one
// GPS point per second encodes well under the polyline limit.
const (
	maxRoutePolylineLen = 200000
	maxSplits           = 10000
)

// Standalone endurance-telemetry endpoints: the same per-row
// last-write-wins upserts as every synced resource, plus the
// nested upload under its workout (PUT /workouts/{id}/telemetry)
// that the recorder posts after a run. Any change through them
// advances the owning workout's updated_at (service side), and
// shoe mileage derives from the stored distances on read.

func ListTelemetry(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Workouts.ListTelemetry(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(telemetryListDTO(rows))
}

func ShowTelemetry(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Workouts.GetTelemetry(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(telemetryDTO(row))
}

func UpsertTelemetry(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[telemetryForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFlatFields(r, telemetryKeys); len(fields) > 0 {
		return validationFailed(fields)
	}

	bodyID, parseErr := uuid.Parse(form.ID)
	if parseErr != nil {
		return validationFailed(map[string][]string{
			"id": {"The id field must be a valid UUID."},
		})
	}
	if bodyID != id {
		return validationFailed(map[string][]string{
			"id": {"The id field must match the id in the path."},
		})
	}

	splits := rawSplits(r)
	fields := map[string][]string{}
	in := telemetryInput(form.DistanceM, form.AvgPaceSecKm, form.ElevationGainM,
		form.AvgHR, splits, form.RoutePolyline, form.ClientUpdatedAt, fields)
	in.ID = bodyID
	in.WorkoutID = parseUUID(form.WorkoutID, "workout_id", fields)
	mergeFields(fields, telemetryPayloadFields(form.RoutePolyline, splits))
	if len(fields) > 0 {
		return validationFailed(fields)
	}

	row, created, err := services.From(r).Workouts.UpsertTelemetry(r, in)
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(telemetryDTO(row))
	}

	return web.JSON(telemetryDTO(row))
}

func DestroyTelemetry(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryClientTime(r.URL.Query())
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Workouts.DeleteTelemetry(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(telemetryDTO(row))
}

// UpsertWorkoutTelemetry is the recorder's upload: it stores the
// recorded distance, average pace, elevation gain, average heart
// rate, splits, and encoded polyline under the workout named in
// the path. The body's workout_id is optional there and, when
// present, must match the path.
func UpsertWorkoutTelemetry(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[workoutTelemetryForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFlatFields(r, telemetryKeys); len(fields) > 0 {
		return validationFailed(fields)
	}

	fields := map[string][]string{}
	bodyID := parseUUID(form.ID, "id", fields)
	if form.WorkoutID != nil {
		if wid := parseOptionalUUID(form.WorkoutID, "workout_id", fields); wid != nil && *wid != id {
			fields["workout_id"] = []string{"The workout id field must match the id in the path."}
		}
	}
	splits := rawSplits(r)
	in := telemetryInput(form.DistanceM, form.AvgPaceSecKm, form.ElevationGainM,
		form.AvgHR, splits, form.RoutePolyline, form.ClientUpdatedAt, fields)
	in.ID = bodyID
	in.WorkoutID = id
	mergeFields(fields, telemetryPayloadFields(form.RoutePolyline, splits))
	if len(fields) > 0 {
		return validationFailed(fields)
	}

	row, created, err := services.From(r).Workouts.UpsertTelemetry(r, in)
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(telemetryDTO(row))
	}

	return web.JSON(telemetryDTO(row))
}

// telemetryForm is the PUT /api/endurance-telemetry/{id} payload.
type telemetryForm struct {
	ID              string    `json:"id"`
	WorkoutID       string    `json:"workout_id"`
	DistanceM       *float64  `json:"distance_m"`
	AvgPaceSecKm    *float64  `json:"avg_pace_sec_km"`
	ElevationGainM  *float64  `json:"elevation_gain_m"`
	AvgHR           *float64  `json:"avg_hr"`
	RoutePolyline   *string   `json:"route_polyline"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *telemetryForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.WorkoutID, rule.Required, rule.UUID),
		rule.Field(&f.DistanceM, rule.Min[float64](0)),
		rule.Field(&f.AvgPaceSecKm, rule.Min[float64](0)),
		rule.Field(&f.AvgHR, rule.Min[float64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

// workoutTelemetryForm is the PUT /api/workouts/{id}/telemetry
// payload: the workout comes from the path, so workout_id is
// optional (and must match the path when present).
type workoutTelemetryForm struct {
	ID              string    `json:"id"`
	WorkoutID       *string   `json:"workout_id"`
	DistanceM       *float64  `json:"distance_m"`
	AvgPaceSecKm    *float64  `json:"avg_pace_sec_km"`
	ElevationGainM  *float64  `json:"elevation_gain_m"`
	AvgHR           *float64  `json:"avg_hr"`
	RoutePolyline   *string   `json:"route_polyline"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *workoutTelemetryForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.DistanceM, rule.Min[float64](0)),
		rule.Field(&f.AvgPaceSecKm, rule.Min[float64](0)),
		rule.Field(&f.AvgHR, rule.Min[float64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var telemetryKeys = []string{
	"id", "workout_id", "distance_m", "avg_pace_sec_km", "elevation_gain_m",
	"avg_hr", "splits", "route_polyline", "client_updated_at",
}

// rawSplits extracts the splits document exactly as sent. It is
// read from the raw body rather than bound through the form: the
// validation binder maps a []byte field element-wise and cannot
// hold an arbitrary JSON document, same as the unknown-key checks
// in this package that re-read the body. Null or absent is nil.
func rawSplits(r *web.Request) *models.RawJSON {
	raw, err := r.JSON[map[string]json.RawMessage]()
	if err != nil {
		return nil
	}
	value, ok := raw["splits"]
	if !ok || string(value) == "null" {
		return nil
	}
	doc := models.RawJSON(append([]byte(nil), value...))

	return &doc
}

func telemetryInput(distanceM, avgPaceSecKm, elevationGainM, avgHR *float64,
	splits *models.RawJSON, routePolyline *string, clientUpdatedAt time.Time,
	_ map[string][]string) workoutsvc.TelemetryInput {
	// A JSON null splits document binds as a present RawJSON on
	// some paths; normalize it to absent so reads emit [].
	if splits != nil && strings.TrimSpace(string(*splits)) == "null" {
		splits = nil
	}

	return workoutsvc.TelemetryInput{
		DistanceM:       distanceM,
		AvgPaceSecKm:    avgPaceSecKm,
		ElevationGainM:  elevationGainM,
		AvgHR:           avgHR,
		Splits:          splits,
		RoutePolyline:   routePolyline,
		ClientUpdatedAt: clientUpdatedAt,
	}
}

// telemetryPayloadFields validates the recorded payload shapes the
// form rules cannot express: the encoded polyline must decode as
// Google encoded polyline (precision 5) within the size limit,
// and splits must be an array of split objects within its limit.
func telemetryPayloadFields(routePolyline *string, splits *models.RawJSON) map[string][]string {
	fields := map[string][]string{}

	if routePolyline != nil {
		if len(*routePolyline) > maxRoutePolylineLen {
			fields["route_polyline"] = []string{
				fmt.Sprintf("The route polyline field must not exceed %d characters.", maxRoutePolylineLen),
			}
		} else if !validPolyline(*routePolyline) {
			fields["route_polyline"] = []string{
				"The route polyline field must be a valid Google encoded polyline (precision 5).",
			}
		}
	}

	if splits != nil {
		mergeFields(fields, splitFields(*splits))
	}

	return fields
}

// validPolyline reports whether s decodes as a Google encoded
// polyline at precision 5: every byte in [63, 126], no dangling
// continuation chunk, and whole latitude/longitude pairs. The
// empty string (no points) is valid.
func validPolyline(s string) bool {
	values := 0
	pending := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 63 || c > 126 {
			return false
		}
		if (c-63)&0x20 != 0 {
			pending = true
		} else {
			values++
			pending = false
		}
	}

	return !pending && values%2 == 0
}

// splitFields validates a splits document against the Split
// schema: an array of objects, each with a required non-negative
// integer index and optional non-negative numeric measures.
// Recorder keys beyond the Split shape are preserved verbatim in
// storage, so they are not rejected here.
func splitFields(raw []byte) map[string][]string {
	fields := map[string][]string{}
	fail := func(key, message string) {
		fields[key] = []string{message}
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		fail("splits", "The splits field must be an array of split objects.")

		return fields
	}
	if len(items) > maxSplits {
		fail("splits", fmt.Sprintf("The splits field must not contain more than %d entries.", maxSplits))

		return fields
	}

	for i, item := range items {
		prefix := fmt.Sprintf("splits.%d.", i)
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(item, &obj); err != nil || obj == nil {
			fail("splits", "The splits field must be an array of split objects.")

			return fields
		}

		indexRaw, ok := obj["index"]
		if !ok {
			fail(prefix+"index", "The index field is required.")
		} else if index, err := strconv.ParseInt(strings.TrimSpace(string(indexRaw)), 10, 64); err != nil {
			fail(prefix+"index", "The index field must be an integer.")
		} else if index < 0 {
			fail(prefix+"index", "The index field must be at least 0.")
		}

		for _, key := range []string{"distance_m", "duration_sec", "avg_pace_sec_km", "avg_hr"} {
			valueRaw, present := obj[key]
			if !present || strings.TrimSpace(string(valueRaw)) == "null" {
				continue
			}
			var value float64
			if err := json.Unmarshal(valueRaw, &value); err != nil {
				fail(prefix+key, "The "+key+" field must be a number.")
			} else if value < 0 {
				fail(prefix+key, "The "+key+" field must be at least 0.")
			}
		}
	}

	return fields
}

// telemetryResponse mirrors the OpenAPI EnduranceTelemetry schema.
// Splits is the stored document verbatim, emitted as [] when the
// recorder captured none (the schema types it as an array).
type telemetryResponse struct {
	ID              uuid.UUID       `json:"id"`
	WorkoutID       uuid.UUID       `json:"workout_id"`
	DistanceM       *float64        `json:"distance_m"`
	AvgPaceSecKm    *float64        `json:"avg_pace_sec_km"`
	ElevationGainM  *float64        `json:"elevation_gain_m"`
	AvgHR           *float64        `json:"avg_hr"`
	Splits          json.RawMessage `json:"splits"`
	RoutePolyline   *string         `json:"route_polyline"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	DeletedAt       *time.Time      `json:"deleted_at"`
	ClientUpdatedAt time.Time       `json:"client_updated_at"`
}

func telemetryDTO(row models.EnduranceTelemetry) telemetryResponse {
	splits := json.RawMessage("[]")
	if row.Splits != nil && strings.TrimSpace(string(*row.Splits)) != "null" {
		splits = json.RawMessage(*row.Splits)
	}

	return telemetryResponse{
		ID:              row.ID,
		WorkoutID:       row.WorkoutID,
		DistanceM:       row.DistanceM,
		AvgPaceSecKm:    row.AvgPaceSecKm,
		ElevationGainM:  row.ElevationGainM,
		AvgHR:           row.AvgHR,
		Splits:          splits,
		RoutePolyline:   row.RoutePolyline,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func telemetryListDTO(rows []models.EnduranceTelemetry) []telemetryResponse {
	out := make([]telemetryResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, telemetryDTO(row))
	}

	return out
}
