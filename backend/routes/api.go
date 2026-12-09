package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/feedback"
	"app/handlers/readinesscheckins"
	"app/services/apitokens"
)

// API registers the stateless JSON routes under /api. Every route
// requires a bearer token (see openapi.yaml); unauthenticated requests
// receive the contract's 401 error shape.
func API(route *routing.Router, cfg *config.Config) {
	route.Middleware(apitokens.Middleware()).Group(func(route *routing.Router) {
		route.Get("/version", version)
		feedbackRoutes(route, "/feedback-items")
		// Alias: the issue #51 brief spells the resource /api/feedback.
		// Both prefixes serve the same handlers; /feedback-items is
		// the canonical name in openapi.yaml.
		feedbackRoutes(route, "/feedback")

		route.Get("/readiness-checkins", readinesscheckins.List)
		route.Put("/readiness-checkins/{id}", readinesscheckins.Upsert)
		route.Get("/readiness-checkins/{id}", readinesscheckins.Show)
		route.Delete("/readiness-checkins/{id}", readinesscheckins.Destroy)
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
