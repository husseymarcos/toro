package workouts

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/services/guardrails"
	"app/services/planauthoring"
	workoutsvc "app/services/workouts"
)

// Contract error responses follow openapi.yaml: every API error is
// {"error":{"code":...,"message":...,"fields":{...}?}}.
type errorBody struct {
	Code       string                 `json:"code"`
	Message    string                 `json:"message"`
	Fields     map[string][]string    `json:"fields,omitempty"`
	Violations []guardrails.Violation `json:"violations,omitempty"`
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

// guardrailViolation renders a blocked plan write: 422 with the
// error-severity violations that must be fixed or overridden with
// an explicit override_reason on the request.
func guardrailViolation(violations []guardrails.Violation) *web.Response {
	return web.JSON(errorEnvelope{Error: errorBody{
		Code:       "guardrail_violation",
		Message:    "The plan violates coaching guardrails.",
		Violations: violations,
	}}).WithStatus(http.StatusUnprocessableEntity)
}

func validationFailed(fields map[string][]string) *web.Response {
	return contractError(http.StatusBadRequest, "validation_failed",
		"The given data failed validation.", fields)
}

// fail renders validation and service errors in the contract shape:
// validation failures are 400 validation_failed with per-field
// messages, guardrail blocks are 422 guardrail_violation with the
// violations, and a missing row is 404 not_found.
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

	var authoringErr *planauthoring.ValidationError
	if errors.As(err, &authoringErr) {
		return validationFailed(authoringErr.Fields)
	}

	var guardrailErr *guardrails.Error
	if errors.As(err, &guardrailErr) {
		return guardrailViolation(guardrailErr.Violations)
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
