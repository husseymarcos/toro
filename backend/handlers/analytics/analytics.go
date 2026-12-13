// Package analytics holds the REST handler for the derived
// analytics snapshot (issue #59): weekly weighted sets per
// muscle, an estimated-1RM trend per chosen exercise, weekly
// running kilometres, the easy-run pace trend, and combined
// weekly session-RPE load. The handler stays thin: it parses
// and validates the from/to/exercise_id query, calls the shared
// workout service, and renders the OpenAPI error shape. The web
// Analytics page resolves the same query through ParseQuery and
// the same service, so both surfaces chart identical numbers.
package analytics

import (
	"net/url"

	"go.laravel.com/date"
	"go.laravel.com/web"
	"uuid"

	"app/services"
)

// Analytics returns the trend snapshot for the requested range
// (GET /api/analytics?from=&to=&exercise_id=). Omitted bounds
// resolve to the default twelve-week window; a malformed bound
// or an inverted or over-wide range is a 400 validation_failed.
func Analytics(r *web.Request) *web.Response {
	from, to, exerciseID, fields := ParseQuery(r.URL.Query())
	if len(fields) > 0 {
		return validationFailed(fields)
	}

	resolvedFrom, resolvedTo, err := services.From(r).Workouts.ResolveAnalyticsRange(r, from, to)
	if err != nil {
		return fail(err)
	}

	snapshot, err := services.From(r).Workouts.Analytics(r, resolvedFrom, resolvedTo, exerciseID)
	if err != nil {
		return fail(err)
	}

	return web.JSON(DTO(snapshot))
}

// ParseQuery reads the analytics query parameters: from and to
// as YYYY-MM-DD dates and exercise_id as a UUID, each optional.
// It returns per-field validation messages instead of a
// response so the web page handler can answer in its own idiom.
func ParseQuery(query url.Values) (from, to *date.Date, exerciseID *uuid.UUID, fields map[string][]string) {
	fields = map[string][]string{}

	if raw := query.Get("from"); raw != "" {
		parsed, err := date.Parse(raw)
		if err != nil {
			fields["from"] = []string{"The from field must be a valid date in YYYY-MM-DD format."}
		} else {
			from = &parsed
		}
	}
	if raw := query.Get("to"); raw != "" {
		parsed, err := date.Parse(raw)
		if err != nil {
			fields["to"] = []string{"The to field must be a valid date in YYYY-MM-DD format."}
		} else {
			to = &parsed
		}
	}
	if raw := query.Get("exercise_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			fields["exercise_id"] = []string{"The exercise_id field must be a valid UUID."}
		} else {
			exerciseID = &parsed
		}
	}

	return from, to, exerciseID, fields
}
