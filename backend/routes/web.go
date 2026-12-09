package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	webauth "app/handlers/auth"
	"app/handlers/welcome"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", webauth.ShowLogin).Name("login")
		route.Post("/login", webauth.Login).
			Middleware(middleware.ThrottlePerMinute(5).WithBucket("login")).
			Name("login.store")
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", webauth.Dashboard).Name("dashboard")
		route.Post("/logout", webauth.Logout).Name("logout")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
