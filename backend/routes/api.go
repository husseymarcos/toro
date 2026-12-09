package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/services/apitokens"
)

// API registers the stateless JSON routes under /api. Every route
// requires a bearer token (see openapi.yaml); unauthenticated requests
// receive the contract's 401 error shape.
func API(route *routing.Router, cfg *config.Config) {
	route.Middleware(apitokens.Middleware()).Group(func(route *routing.Router) {
		route.Get("/version", version)
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
