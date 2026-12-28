package workouts

import (
	"go.laravel.com/web"
	"uuid"

	"app/services"
	"app/services/planauthoring"
)

// Standalone child endpoints: the same per-row last-write-wins
// upserts as the nested workout payload, one row at a time. Any
// change advances the owning workout's updated_at (service side).

func ListExercises(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Workouts.ListExercises(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(exerciseListDTO(rows))
}

func ShowExercise(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Workouts.GetExercise(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(exerciseDTO(row))
}

func UpsertExercise(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[exerciseForm]()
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

	fields := unknownExerciseFields(r)
	if form.WorkoutSets == nil {
		fields["workout_sets"] = []string{"The workout sets field is required."}
	}
	if len(fields) > 0 {
		return validationFailed(fields)
	}

	convFields := map[string][]string{}
	in := exerciseInput(form, "", convFields)
	if len(convFields) > 0 {
		return validationFailed(convFields)
	}
	if vfields := planauthoring.ValidateExerciseInput(in, ""); len(vfields) > 0 {
		return validationFailed(vfields)
	}

	row, created, warnings, err := services.From(r).Workouts.UpsertExercise(r, in)
	if err != nil {
		return fail(err)
	}

	dto := exerciseDTO(row)
	dto.GuardrailWarnings = warnings

	if created {
		return web.Created(dto)
	}

	return web.JSON(dto)
}

func DestroyExercise(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryClientTime(r.URL.Query())
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Workouts.DeleteExercise(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(exerciseDTO(row))
}

func ListSets(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Workouts.ListSets(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(setListDTO(rows))
}

func ShowSet(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Workouts.GetSet(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(setDTO(row))
}

func UpsertSet(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[setForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFlatFields(r, setKeys); len(fields) > 0 {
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

	convFields := map[string][]string{}
	in := setInput(form, "", convFields)
	if len(convFields) > 0 {
		return validationFailed(convFields)
	}

	row, created, err := services.From(r).Workouts.UpsertSet(r, in)
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(setDTO(row))
	}

	return web.JSON(setDTO(row))
}

func DestroySet(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryClientTime(r.URL.Query())
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Workouts.DeleteSet(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(setDTO(row))
}

func ListSteps(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Workouts.ListSteps(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(stepListDTO(rows))
}

func ShowStep(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Workouts.GetStep(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(stepDTO(row))
}

func UpsertStep(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[stepForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFlatFields(r, stepStandaloneKeys); len(fields) > 0 {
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

	convFields := map[string][]string{}
	in := stepInput(form, "", convFields)
	if len(convFields) > 0 {
		return validationFailed(convFields)
	}

	row, created, warnings, err := services.From(r).Workouts.UpsertStep(r, in)
	if err != nil {
		return fail(err)
	}

	dto := stepDTO(row)
	dto.GuardrailWarnings = warnings

	if created {
		return web.Created(dto)
	}

	return web.JSON(dto)
}

func DestroyStep(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryClientTime(r.URL.Query())
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Workouts.DeleteStep(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(stepDTO(row))
}

func ListLegs(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Workouts.ListLegs(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(legListDTO(rows))
}

func ShowLeg(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Workouts.GetLeg(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(legDTO(row))
}

func UpsertLeg(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[legForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFlatFields(r, legKeys); len(fields) > 0 {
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

	convFields := map[string][]string{}
	in := legInput(form, "", convFields)
	if len(convFields) > 0 {
		return validationFailed(convFields)
	}

	row, created, err := services.From(r).Workouts.UpsertLeg(r, in)
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(legDTO(row))
	}

	return web.JSON(legDTO(row))
}

func DestroyLeg(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryClientTime(r.URL.Query())
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Workouts.DeleteLeg(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(legDTO(row))
}
