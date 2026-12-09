package readinesscheckins

import (
	"errors"
	"net/http"

	"go.laravel.com/web"
)

// Contract error responses follow openapi.yaml: every API error is
// {"error":{"code":...,"message":...,"fields":{...}?}} with a
// machine-readable code instead of the framework's default JSON error
// shape. Validation failures are the 400 validation_failed body with
// per-field messages; unauthorized is handled by the token middleware.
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

// validationFailedFrom renders a validation or binding failure as the
// contract's 400 validation_failed body, carrying each failed field's
// messages under its request field name.
func validationFailedFrom(err error) *web.Response {
	fields := map[string][]string{}
	var inputErr *web.InputError
	if errors.As(err, &inputErr) {
		for _, field := range inputErr.Fields {
			fields[field.Field] = field.Messages
		}
	}

	return validationFailed(fields)
}

func notFound() *web.Response {
	return contractError(http.StatusNotFound, "not_found",
		"No resource found with the given id.", nil)
}

func dateConflict() *web.Response {
	message := "A readiness check-in already exists for this date."
	return contractError(http.StatusConflict, "conflict", message,
		map[string][]string{"date": {message}})
}
