package app

import (
	"errors"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	"app/services/guardrails"
	workoutsvc "app/services/workouts"
)

// Calendar views, chosen with the ?view= parameter. Anything else
// (including a missing parameter) is the month view.
const (
	calendarViewWeek  = "week"
	calendarViewMonth = "month"
)

// calendarWorkout is the slim row the Calendar page renders: a
// chip needs the title, the discipline, the status, and — for a
// brick — the sports its legs cover. Workout contents are out of
// scope here (issue #57); editing lives elsewhere.
type calendarWorkout struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Discipline    string   `json:"discipline"`
	Status        string   `json:"status"`
	ScheduledDate *string  `json:"scheduled_date"`
	BrickLegs     []string `json:"brick_legs"`
}

// Calendar shows the unified training timeline: every workout in
// the visible week or month, loaded server-side for the anchor
// day (?date=YYYY-MM-DD, today by default). Weeks start on Monday.
func Calendar(r *web.Request) *web.Response {
	view, anchor := calendarParams(r)
	from, to := calendarRange(view, anchor)

	rows, err := services.From(r).Workouts.List(r, workoutsvc.ListFilters{From: &from, To: &to})
	if err != nil {
		return web.Fail(err)
	}

	workouts := make([]calendarWorkout, 0, len(rows))
	for _, row := range rows {
		workouts = append(workouts, calendarDTO(row))
	}

	return inertia.Render("Calendar", inertia.Props{
		"workouts": workouts,
		"view":     view,
		"date":     anchor.String(),
		"today":    date.Of(date.Now(r)).String(),
	})
}

func calendarDTO(row models.Workout) calendarWorkout {
	var scheduled *string
	if row.ScheduledDate != nil {
		s := row.ScheduledDate.String()
		scheduled = &s
	}

	legs := make([]string, 0, len(row.BrickLegs))
	for _, leg := range row.BrickLegs {
		legs = append(legs, leg.Discipline)
	}

	return calendarWorkout{
		ID:            row.ID.String(),
		Title:         row.Title,
		Discipline:    row.Discipline,
		Status:        row.Status,
		ScheduledDate: scheduled,
		BrickLegs:     legs,
	}
}

// calendarParams reads the view and anchor day from the query,
// falling back to the month view around today for anything
// unrecognised so a stale bookmark never breaks the page.
func calendarParams(r *web.Request) (string, date.Date) {
	view := r.URL.Query().Get("view")
	if view != calendarViewWeek && view != calendarViewMonth {
		view = calendarViewMonth
	}

	anchor := date.Of(date.Now(r))
	if raw := r.URL.Query().Get("date"); raw != "" {
		if parsed, err := date.Parse(raw); err == nil {
			anchor = parsed
		}
	}

	return view, anchor
}

// calendarRange returns the inclusive day span the page must load:
// the Monday-start week holding anchor, or the six Monday-start
// weeks covering anchor's month.
func calendarRange(view string, anchor date.Date) (date.Date, date.Date) {
	monday := anchor.AddDays(-((int(anchor.Weekday()) + 6) % 7))

	if view == calendarViewWeek {
		return monday, monday.AddDays(6)
	}

	first := date.Date{Year: anchor.Year, Month: anchor.Month, Day: 1}
	start := first.AddDays(-((int(first.Weekday()) + 6) % 7))

	return start, start.AddDays(41)
}

// rescheduleForm is the web calendar's move payload. View and
// date say where to land back afterwards; the server re-derives
// both safely rather than trusting them as a redirect target.
type rescheduleForm struct {
	ScheduledDate  string  `json:"scheduled_date"`
	View           string  `json:"view"`
	Date           string  `json:"date"`
	OverrideReason *string `json:"override_reason"`
}

func (f *rescheduleForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ScheduledDate, rule.Required),
	)
}

// rescheduleFlash tells the Calendar page how a move ended. The
// page renders moved notices with their guardrail warnings, and
// blocked moves with the guardrail errors that stopped them.
type rescheduleFlash struct {
	Status        string   `json:"status"`
	Title         string   `json:"title"`
	WorkoutID     string   `json:"workout_id"`
	ScheduledDate string   `json:"scheduled_date,omitempty"`
	Warnings      []string `json:"warnings"`
	Errors        []string `json:"errors"`
}

// RescheduleWorkout moves one planned workout to another day from
// the calendar (drag or the keyboard move form). It runs the same
// service and guardrails as the API reschedule endpoint, then
// redirects back to the same calendar view carrying the outcome
// as flash data: warnings on a landed move, errors on a blocked
// one. Nothing is persisted when guardrails block the move.
func RescheduleWorkout(r *web.Request) *web.Response {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return web.Fail(workoutsvc.ErrNotFound)
	}

	form, err := r.Validate[rescheduleForm]()
	if err != nil {
		return web.Fail(err)
	}

	back := calendarReturnURL(form.View, form.Date, r)

	failFlash := func(status, title string, messages []string) *web.Response {
		inertia.Flash(r, "reschedule", rescheduleFlash{
			Status:    status,
			Title:     title,
			WorkoutID: id.String(),
			Warnings:  []string{},
			Errors:    messages,
		})

		return web.Redirect(back)
	}

	moved, parseErr := date.Parse(form.ScheduledDate)
	if parseErr != nil {
		return failFlash("error", "", []string{"Pick a valid day to move this workout to."})
	}

	override := ""
	if form.OverrideReason != nil {
		override = *form.OverrideReason
	}

	row, warnings, svcErr := services.From(r).Workouts.Reschedule(r, id, moved, time.Time{}, override)
	if errors.Is(svcErr, workoutsvc.ErrNotReschedulable) {
		return failFlash("error", row.Title, []string{"Only planned workouts can be moved. Completed workouts stay where they happened."})
	}
	if errors.Is(svcErr, workoutsvc.ErrNotFound) {
		return failFlash("error", "", []string{"That workout no longer exists."})
	}
	var guardrailErr *guardrails.Error
	if errors.As(svcErr, &guardrailErr) {
		messages := make([]string, 0, len(guardrailErr.Violations))
		for _, v := range guardrailErr.Violations {
			messages = append(messages, v.Message)
		}

		return failFlash("blocked", row.Title, messages)
	}
	if svcErr != nil {
		return web.Fail(svcErr)
	}

	messages := make([]string, 0, len(warnings))
	for _, v := range warnings {
		messages = append(messages, v.Message)
	}

	inertia.Flash(r, "reschedule", rescheduleFlash{
		Status:        "moved",
		Title:         row.Title,
		WorkoutID:     row.ID.String(),
		ScheduledDate: moved.String(),
		Warnings:      messages,
		Errors:        []string{},
	})

	return web.Redirect(back)
}

// calendarReturnURL rebuilds the calendar URL for a view and
// anchor day, applying the same fallbacks as Calendar so the
// redirect can never leave the calendar page.
func calendarReturnURL(view, rawDate string, r *web.Request) string {
	if view != calendarViewWeek && view != calendarViewMonth {
		view = calendarViewMonth
	}

	anchor := date.Of(date.Now(r))
	if parsed, err := date.Parse(rawDate); err == nil {
		anchor = parsed
	}

	return "/calendar?view=" + view + "&date=" + anchor.String()
}
