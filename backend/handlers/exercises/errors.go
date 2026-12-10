package exercises

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/services/exercises"
	"app/services/progression"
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

// fail renders validation and service errors in the contract shape.
func fail(err error) *web.Response {
	var inputErr *web.InputError
	if errors.As(err, &inputErr) {
		fields := map[string][]string{}
		for _, field := range inputErr.Fields {
			fields[field.Field] = field.Messages
		}

		return validationFailed(fields)
	}

	if errors.Is(err, exercises.ErrNotFound) {
		return notFound()
	}

	if errors.Is(err, exercises.ErrGymProfileNotFound) {
		return validationFailed(map[string][]string{
			"gym_profile_id": {"The selected gym profile does not exist."},
		})
	}

	if errors.Is(err, progression.ErrNotFound) {
		return notFound()
	}
	return web.Fail(err)
}

func notFound() *web.Response {
	return contractError(http.StatusNotFound, "not_found",
		"No resource found with the given id.", nil)
}
