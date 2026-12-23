package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	apppages "app/handlers/app"
	webauth "app/handlers/auth"
	"app/handlers/designsystem"
	"app/handlers/feedback"
	"app/handlers/plans"
	"app/handlers/welcome"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	// The component catalogue is a development tool, served only locally and in tests.
	if cfg.App.Env == config.Local || cfg.App.Env == config.Testing {
		route.Get("/design-system", designsystem.Show).Name("design_system")
	}

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", webauth.ShowLogin).Name("login")
		route.Post("/login", webauth.Login).
			Middleware(middleware.ThrottlePerMinute(5).WithBucket("login")).
			Name("login.store")
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", apppages.Dashboard).Name("dashboard")
		route.Post("/dashboard/step-goal", apppages.SetStepGoal).Name("dashboard.step_goal")
		route.Get("/calendar", apppages.Calendar).Name("calendar")
		route.Post("/calendar/workouts/{id}/reschedule", apppages.RescheduleWorkout).Name("calendar.workouts.reschedule")
		route.Get("/plans", plans.Index).Name("plans")
		route.Get("/plans/new", plans.New).Name("plans.new")
		route.Get("/plans/{id}", plans.Edit).Where("id", routing.UUID).Name("plans.edit")
		route.Post("/plans/{id}/save", plans.Save).Where("id", routing.UUID).Name("plans.save")
		route.Get("/analytics", apppages.Analytics).Name("analytics")
		route.Get("/feedback", apppages.Feedback).Name("feedback")
		route.Post("/feedback/{id}/status", apppages.FeedbackStatus).Where("id", routing.UUID).Name("feedback.status")
		route.Post("/feedback/{id}/notes", apppages.FeedbackNotes).Where("id", routing.UUID).Name("feedback.notes")
		route.Post("/feedback/{id}/mirror", apppages.FeedbackMirror).Where("id", routing.UUID).Name("feedback.mirror")
		route.Get("/feedback/{id}/screenshot", apppages.FeedbackScreenshot).Where("id", routing.UUID).Name("feedback.screenshot")
		route.Post("/feedback", feedback.Store).Name("feedback.store")
		route.Post("/logout", webauth.Logout).Name("logout")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
