package workouts

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/services"
	workoutsvc "app/services/workouts"
)

// rescheduleForm is the POST /api/workouts/{id}/reschedule
// payload: the day to move to, plus the usual sync write time
// (server receipt time when omitted) and guardrail override.
type rescheduleForm struct {
	ScheduledDate   string     `json:"scheduled_date"`
	ClientUpdatedAt *time.Time `json:"client_updated_at"`
	OverrideReason  *string    `json:"override_reason"`
}

func (f *rescheduleForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ScheduledDate, rule.Required),
	)
}

// Reschedule moves one planned workout to another day. Only the
// scheduled date changes. Guardrail errors block the move (422
// guardrail_violation) unless override_reason is given;
// warnings ride along on the 200 response. Completed or skipped
// workouts are not reschedulable (409 not_reschedulable).
func Reschedule(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[rescheduleForm]()
	if err != nil {
		return fail(err)
	}

	moved, parseErr := date.Parse(form.ScheduledDate)
	if parseErr != nil {
		return validationFailed(map[string][]string{
			"scheduled_date": {"The scheduled_date field must be a valid date in YYYY-MM-DD format."},
		})
	}

	var clientUpdatedAt time.Time
	if form.ClientUpdatedAt != nil {
		clientUpdatedAt = *form.ClientUpdatedAt
	}
	override := ""
	if form.OverrideReason != nil {
		override = *form.OverrideReason
	}

	row, warnings, err := services.From(r).Workouts.Reschedule(r, id, moved, clientUpdatedAt, override)
	if errors.Is(err, workoutsvc.ErrNotReschedulable) {
		return contractError(http.StatusConflict, "not_reschedulable",
			"Only planned workouts can be rescheduled.", nil)
	}
	if err != nil {
		return fail(err)
	}

	dto := workoutDTO(row)
	dto.GuardrailWarnings = warnings

	return web.JSON(dto)
}
