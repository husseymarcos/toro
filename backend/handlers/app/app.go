// Package app holds Toro's authenticated desktop shell pages. Each page is
// an Inertia component inside the session-only app layout; the section
// contents land in later tickets.
package app

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	analyticsHandler "app/handlers/analytics"
	"app/services"
	workoutsvc "app/services/workouts"
)

// Analytics shows training progress: the same derived snapshot
// GET /api/analytics serves, resolved from the from/to/
// exercise_id query the page's controls set. An invalid query
// is a plain 400, rendered by the Inertia error page.
func Analytics(r *web.Request) *web.Response {
	from, to, exerciseID, fields := analyticsHandler.ParseQuery(r.URL.Query())
	if len(fields) > 0 {
		return web.Abort(http.StatusBadRequest)
	}

	resolvedFrom, resolvedTo, err := services.From(r).Workouts.ResolveAnalyticsRange(r, from, to)
	if err != nil {
		return web.Abort(http.StatusBadRequest)
	}

	snapshot, err := services.From(r).Workouts.Analytics(r, resolvedFrom, resolvedTo, exerciseID)
	if err != nil {
		var validationErr *workoutsvc.ValidationError
		if errors.As(err, &validationErr) {
			return web.Abort(http.StatusBadRequest)
		}

		return web.Fail(err)
	}

	return inertia.Render("Analytics", inertia.Props{
		"analytics": analyticsHandler.DTO(snapshot),
	})
}
