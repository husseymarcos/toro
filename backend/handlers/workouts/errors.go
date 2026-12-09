package workouts

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	workoutsvc "app/services/workouts"
)

// Contract error responses follow openapi.yaml: every API error is
// {"error":{"code":...,"message":...,"fields":{...}?}}.
type errorBody struct {
	Code    string              `json:"code"`
	Message string              `json:"message"`
	Fields  map[string][]string `json:"fields,omitempty"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

func contractError(status int, code, message string, fields map[string][]string) *web.Response {
	return web.JSON(errorEnvelope{Error: errorBody{
		Code:    code,
		Message: message,
		Fields:  fields,
	}}).WithStatus(status)
}

func validationFailed(fields map[string][]string) *web.Response {
	return contractError(http.StatusBadRequest, "validation_failed",
		"The given data failed validation.", fields)
}

// fail renders validation and service errors in the contract shape:
// validation failures are 400 validation_failed with per-field
// messages, a missing row is 404 not_found.
func fail(err error) *web.Response {
	var inputErr *web.InputError
	if errors.As(err, &inputErr) {
		fields := map[string][]string{}
		for _, field := range inputErr.Fields {
			fields[field.Field] = field.Messages
		}

		return validationFailed(fields)
	}

	var validationErr *workoutsvc.ValidationError
	if errors.As(err, &validationErr) {
		return validationFailed(validationErr.Fields)
	}

	if errors.Is(err, workoutsvc.ErrNotFound) {
		return notFound()
	}

	return web.Fail(err)
}

func notFound() *web.Response {
	return contractError(http.StatusNotFound, "not_found",
		"No resource found with the given id.", nil)
}
