package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/analytics"
	"app/handlers/appsettings"
	"app/handlers/exercises"
	"app/handlers/feedback"
	"app/handlers/gymprofiles"
	"app/handlers/padel"
	"app/handlers/readinesscheckins"
	"app/handlers/shoes"
	"app/handlers/steps"
	"app/handlers/trainingblocks"
	"app/handlers/workouts"
	"app/services/apitokens"
)

// API registers the stateless JSON routes under /api. Every route
// requires a bearer token (see openapi.yaml); unauthenticated requests
// receive the contract's 401 error shape.
func API(route *routing.Router, cfg *config.Config) {
	route.Middleware(apitokens.Middleware()).Group(func(route *routing.Router) {
		route.Get("/version", version)
		route.Get("/analytics", analytics.Analytics)
		feedbackRoutes(route, "/feedback-items")
		// Alias: the issue #51 brief spells the resource /api/feedback.
		// Both prefixes serve the same handlers; /feedback-items is
		// the canonical name in openapi.yaml.
		feedbackRoutes(route, "/feedback")

		route.Get("/readiness-checkins", readinesscheckins.List)
		route.Put("/readiness-checkins/{id}", readinesscheckins.Upsert)
		route.Get("/readiness-checkins/{id}", readinesscheckins.Show)
		route.Delete("/readiness-checkins/{id}", readinesscheckins.Destroy)

		route.Get("/training-blocks", trainingblocks.List)
		route.Put("/training-blocks/{id}", trainingblocks.Upsert).Where("id", routing.UUID)
		route.Get("/training-blocks/{id}", trainingblocks.Show).Where("id", routing.UUID)
		route.Delete("/training-blocks/{id}", trainingblocks.Destroy).Where("id", routing.UUID)

		route.Get("/workouts", workouts.List)
		route.Put("/workouts/{id}", workouts.Upsert).Where("id", routing.UUID)
		route.Post("/workouts/{id}/reschedule", workouts.Reschedule).Where("id", routing.UUID)
		route.Get("/workouts/{id}", workouts.Show).Where("id", routing.UUID)
		route.Get("/workouts/{id}/summary", workouts.Summary).Where("id", routing.UUID)
		route.Delete("/workouts/{id}", workouts.Destroy).Where("id", routing.UUID)

		route.Get("/workout-exercises", workouts.ListExercises)
		route.Put("/workout-exercises/{id}", workouts.UpsertExercise).Where("id", routing.UUID)
		route.Get("/workout-exercises/{id}", workouts.ShowExercise).Where("id", routing.UUID)
		route.Delete("/workout-exercises/{id}", workouts.DestroyExercise).Where("id", routing.UUID)

		route.Get("/workout-sets", workouts.ListSets)
		route.Put("/workout-sets/{id}", workouts.UpsertSet).Where("id", routing.UUID)
		route.Get("/workout-sets/{id}", workouts.ShowSet).Where("id", routing.UUID)
		route.Delete("/workout-sets/{id}", workouts.DestroySet).Where("id", routing.UUID)

		route.Get("/exercises", exercises.List)
		route.Put("/exercises/{id}", exercises.Upsert).Where("id", routing.UUID)
		route.Get("/exercises/{id}", exercises.Show).Where("id", routing.UUID)
		route.Delete("/exercises/{id}", exercises.Destroy).Where("id", routing.UUID)

		// Canonical name in openapi.yaml. The issue #31 brief
		// spells the derived read /progression; both paths
		// serve the same handler, like the feedback alias above.
		route.Get("/exercises/{id}/progression-suggestion", exercises.Progression).Where("id", routing.UUID)
		route.Get("/exercises/{id}/progression", exercises.Progression).Where("id", routing.UUID)

		route.Get("/gym-profiles", gymprofiles.List)
		route.Put("/gym-profiles/{id}", gymprofiles.Upsert).Where("id", routing.UUID)
		route.Get("/gym-profiles/{id}", gymprofiles.Show).Where("id", routing.UUID)
		route.Delete("/gym-profiles/{id}", gymprofiles.Destroy).Where("id", routing.UUID)

		route.Get("/shoes", shoes.List)
		route.Put("/shoes/{id}", shoes.Upsert).Where("id", routing.UUID)
		route.Get("/shoes/{id}", shoes.Show).Where("id", routing.UUID)
		route.Delete("/shoes/{id}", shoes.Destroy).Where("id", routing.UUID)

		route.Get("/endurance-telemetry", workouts.ListTelemetry)
		route.Put("/endurance-telemetry/{id}", workouts.UpsertTelemetry).Where("id", routing.UUID)
		route.Get("/endurance-telemetry/{id}", workouts.ShowTelemetry).Where("id", routing.UUID)
		route.Delete("/endurance-telemetry/{id}", workouts.DestroyTelemetry).Where("id", routing.UUID)

		// Nested telemetry upload under its workout: the same
		// record the standalone resource serves, addressed by
		// the workout that owns it (issue #39 brief).
		route.Put("/workouts/{id}/telemetry", workouts.UpsertWorkoutTelemetry).Where("id", routing.UUID)

		route.Get("/endurance-steps", workouts.ListSteps)
		route.Put("/endurance-steps/{id}", workouts.UpsertStep).Where("id", routing.UUID)
		route.Get("/endurance-steps/{id}", workouts.ShowStep).Where("id", routing.UUID)
		route.Delete("/endurance-steps/{id}", workouts.DestroyStep).Where("id", routing.UUID)

		route.Get("/padel-matches", padel.List)
		route.Put("/padel-matches/{id}", padel.Upsert).Where("id", routing.UUID)
		route.Get("/padel-matches/{id}", padel.Show).Where("id", routing.UUID)
		route.Delete("/padel-matches/{id}", padel.Destroy).Where("id", routing.UUID)

		route.Get("/step-buckets", steps.List)
		route.Put("/step-buckets/{id}", steps.Upsert).Where("id", routing.UUID)
		route.Get("/step-buckets/{id}", steps.Show).Where("id", routing.UUID)
		route.Delete("/step-buckets/{id}", steps.Destroy).Where("id", routing.UUID)
		route.Get("/steps/summary", steps.StepSummary)

		route.Get("/app-settings", appsettings.List)
		route.Put("/app-settings/{id}", appsettings.Upsert).Where("id", routing.UUID)
		route.Get("/app-settings/{id}", appsettings.Show).Where("id", routing.UUID)
		route.Delete("/app-settings/{id}", appsettings.Destroy).Where("id", routing.UUID)

		route.Get("/brick-legs", workouts.ListLegs)
		route.Put("/brick-legs/{id}", workouts.UpsertLeg).Where("id", routing.UUID)
		route.Get("/brick-legs/{id}", workouts.ShowLeg).Where("id", routing.UUID)
		route.Delete("/brick-legs/{id}", workouts.DestroyLeg).Where("id", routing.UUID)
	})
}

func feedbackRoutes(route *routing.Router, prefix string) {
	route.Get(prefix, feedback.Index)
	route.Get(prefix+"/{id}", feedback.Show).Where("id", routing.UUID)
	route.Put(prefix+"/{id}", feedback.Upsert).Where("id", routing.UUID)
	route.Patch(prefix+"/{id}", feedback.Patch).Where("id", routing.UUID)
	route.Delete(prefix+"/{id}", feedback.Destroy).Where("id", routing.UUID)
	route.Post(prefix+"/{id}/screenshot", feedback.Screenshot).Where("id", routing.UUID)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
