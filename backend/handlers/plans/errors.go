package plans

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/services/guardrails"
	"app/services/planauthoring"
	"app/services/trainingblocks"
	workoutsvc "app/services/workouts"
)

// The web save endpoint answers JSON in the same contract shape
// as the REST plan endpoints ({error:{code,message,fields?,
// violations?}}), so the editor renders validation and guardrail
// failures without a page reload.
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

	if errors.Is(err, trainingblocks.ErrNotFound) || errors.Is(err, workoutsvc.ErrNotFound) {
		return notFound()
	}

	return web.Fail(err)
}

func notFound() *web.Response {
	return contractError(http.StatusNotFound, "not_found",
		"No resource found with the given id.", nil)
}
