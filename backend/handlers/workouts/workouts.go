// Package workouts holds the REST handlers for workouts and their
// nested children (workout exercises with sets, endurance steps).
// The handlers stay thin: they validate input, call the shared
// workout service, and render the OpenAPI error shape
// ({error:{code, message, fields?}}).
package workouts

import (
	"fmt"
	"net/url"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"
	"uuid"

	"app/services"
	workoutsvc "app/services/workouts"
)

// List returns workouts. With updated_since it is an ADR-0001
// delta pull (tombstones included, other filters still apply);
// from/to (aliases from_date/to_date, start_date/end_date) filter
// on scheduled_date inclusively and discipline on the discipline,
// over live rows. Without any filter it is a full pull.
func List(r *web.Request) *web.Response {
	filters, resp := listFilters(r.URL.Query())
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Workouts.List(r, filters)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(workoutListDTO(rows))
}

// Show returns one workout by id, including a soft-deleted row,
// with its nested exercises, sets, and steps.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Workouts.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(workoutDTO(row))
}

// Upsert creates a workout aggregate or reconciles it against the
// stored one (see the service for the per-row rules). It answers
// 201 for a newly created workout and 200 otherwise.
func Upsert(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[workoutForm]()
	if err != nil {
		return fail(err)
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

	fields := map[string][]string{}
	fields = mergeFields(fields, requiredArrayFields(r, "workout_exercises", "endurance_steps"))
	fields = mergeFields(fields, unknownWorkoutFields(r))
	if form.WorkoutExercises != nil {
		fields = mergeFields(fields, crossCheckExercises(*form.WorkoutExercises, &bodyID, func(i int) string {
			return fmt.Sprintf("workout_exercises.%d.", i)
		}))
	}
	if form.EnduranceSteps != nil {
		fields = mergeFields(fields, crossCheckSteps(*form.EnduranceSteps, &bodyID, func(i int) string {
			return fmt.Sprintf("endurance_steps.%d.", i)
		}))
	}
	if form.BrickLegs != nil {
		fields = mergeFields(fields, crossCheckLegs(*form.BrickLegs, &bodyID, func(i int) string {
			return fmt.Sprintf("brick_legs.%d.", i)
		}))
	}
	if len(fields) > 0 {
		return validationFailed(fields)
	}

	in, convFields := workoutInput(form)
	if len(convFields) > 0 {
		return validationFailed(convFields)
	}

	row, created, warnings, err := services.From(r).Workouts.UpsertWorkout(r, in)
	if err != nil {
		return fail(err)
	}

	dto := workoutDTO(row)
	dto.GuardrailWarnings = warnings

	if created {
		return web.Created(dto)
	}

	return web.JSON(dto)
}

// Destroy soft-deletes a workout, last-write-wins on the optional
// client_updated_at query parameter (server receipt time when
// omitted). Child rows are left untouched.
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryClientTime(r.URL.Query())
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Workouts.DeleteWorkout(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(workoutDTO(row))
}

func pathID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))

	return id, err == nil
}

// queryClientTime parses the optional client_updated_at deletion
// time. Absent is nil (server receipt time); malformed is a 400.
func queryClientTime(query url.Values) (*time.Time, *web.Response) {
	return queryTime(query, "client_updated_at")
}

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

// listFilters parses and validates the workout list query
// parameters. A malformed parameter is a contract error (400), not
// something to silently drop.
func listFilters(query url.Values) (workoutsvc.ListFilters, *web.Response) {
	var filters workoutsvc.ListFilters

	updatedSince, resp := queryTime(query, "updated_since")
	if resp != nil {
		return filters, resp
	}
	filters.UpdatedSince = updatedSince

	from, resp := queryDate(query, "from", "from_date", "start_date")
	if resp != nil {
		return filters, resp
	}
	filters.From = from

	to, resp := queryDate(query, "to", "to_date", "end_date")
	if resp != nil {
		return filters, resp
	}
	filters.To = to

	if discipline := query.Get("discipline"); discipline != "" {
		if !slices.Contains(disciplines, discipline) {
			return filters, validationFailed(map[string][]string{
				"discipline": {"The selected discipline is invalid."},
			})
		}
		filters.Discipline = &discipline
	}

	return filters, nil
}

// queryDate reads the first present query parameter among names as
// a YYYY-MM-DD date.
func queryDate(query url.Values, names ...string) (*date.Date, *web.Response) {
	for _, name := range names {
		raw := query.Get(name)
		if raw == "" {
			continue
		}
		parsed, err := date.Parse(raw)
		if err != nil {
			return nil, validationFailed(map[string][]string{
				name: {"The " + name + " field must be a valid date in YYYY-MM-DD format."},
			})
		}

		return &parsed, nil
	}

	return nil, nil
}
