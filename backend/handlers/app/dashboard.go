package app

import (
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	steppages "app/handlers/steps"
	"app/services"
)

// Dashboard shows the protected landing page after sign-in:
// today's steps hour-by-hour plus the trailing week against
// the fixed daily goal (#80), through the same steps service
// GET /api/steps/summary serves.
func Dashboard(r *web.Request) *web.Response {
	today := date.Of(date.Now(r))
	from, to := today.AddDays(-6), today

	svc := services.From(r)
	summary, err := svc.Steps.Summary(r, from, to, today)
	if err != nil {
		return web.Fail(err)
	}
	goal, err := svc.AppSettings.DailyStepGoal(r)
	if err != nil {
		return web.Fail(err)
	}

	hourly := make([]steppages.SummaryHourView, 0, len(summary.Hourly))
	for _, h := range summary.Hourly {
		hourly = append(hourly, steppages.SummaryHourView{Hour: h.Hour, Steps: h.Steps, DistanceM: h.DistanceM})
	}
	daily := make([]steppages.SummaryDayView, 0, len(summary.Daily))
	for _, d := range summary.Daily {
		daily = append(daily, steppages.SummaryDayView{Date: d.Date.String(), Steps: d.Steps, DistanceM: d.DistanceM})
	}
	weekly := make([]steppages.SummaryWeekView, 0, len(summary.Weekly))
	for _, w := range summary.Weekly {
		weekly = append(weekly, steppages.SummaryWeekView{WeekStart: w.WeekStart.String(), Steps: w.Steps, DistanceM: w.DistanceM})
	}

	return inertia.Render("Dashboard", inertia.Props{
		"steps": steppages.SummaryView{
			Goal:       goal,
			TodayDate:  today.String(),
			TodaySteps: summary.TodaySteps,
			Hourly:     hourly,
			Daily:      daily,
			Weekly:     weekly,
		},
	})
}

// stepGoalForm is the dashboard's goal editor payload. An
// empty/absent goal clears it; a present one must be positive.
type stepGoalForm struct {
	DailyStepGoal *int64 `json:"daily_step_goal"`
}

func (f *stepGoalForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.DailyStepGoal, rule.Min[int64](1)),
	)
}

// SetStepGoal saves the fixed daily step goal from the
// dashboard form and lands back on the dashboard.
func SetStepGoal(r *web.Request) *web.Response {
	form, err := r.Validate[stepGoalForm]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := services.From(r).AppSettings.SetDailyStepGoal(r, form.DailyStepGoal); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/dashboard")
}
