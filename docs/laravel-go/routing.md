# Routing (web + API)

- Upstream: https://laravel.com/go/docs/0.x/routing (retrieved 2026-12-09)

Routes are registered in two functions in the `routes` package, `Web` and
`API`, passed to Laravel in `bootstrap/app.go` via `laravel.Options`:

```go
func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Health: "/up",
		},
	}
}
```

## Web vs API routes

- `routes/web.go` (`Web`): browser pages. Runs in the `web` middleware group:
  encrypted cookies, session, CSRF protection.
- `routes/api.go` (`API`): other apps/scripts/services. Stateless, runs in the
  (by default empty) `api` middleware group. Laravel prefixes every path with
  `/api` (configurable via `APIPrefix`, e.g. for versioning), and errors are
  always JSON. Omit `API` if the app has no API.

## Registering routes

A route pairs a method + path with a handler. Prefer named handlers in
packages under `handlers/` over inline literals as the app grows:

```go
func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/users", users.Index)
	route.Get("/users/{user}", users.Show)
	route.Post("/users", users.Store)
}
```

- Methods: `Get` (also answers `HEAD`), `Post`, `Put`, `Patch`, `Delete`,
  `Options`, plus `Match([]string{...}, ...)` and `Any(...)`. Standard
  `http.Handler`s mount with `route.Handle`.
- Parameters: `{user}` required, `{year?}` optional, `{path...}` wildcard.
  Constrain values with `.Where("user", routing.Number)` or
  `.Where("slug", routing.Matches("[a-z0-9-]+"))`.
- Route model binding: a `{post}` parameter can resolve to a model inside
  the handler with `model.FromRoute[models.Post](r, "post")` (404 on missing
  row or unparseable key).
- Named routes: `.Name("users.show")`; generate URLs with the URL helpers
  (`web.RedirectRoute("posts.show", "post", post.ID)`).
- Groups: prefixes, middleware (`.Middleware(...)`), name prefixes, and
  domain routing; `route.Resource("photos", routing.Resource{...})` and
  `route.Singleton(...)` register RESTful sets, with per-action middleware.
- Extras: redirect/view/Inertia route shortcuts, fallback routes, form
  method spoofing, current-route access via `r.Route()`, request limits and
  timeouts, CORS, and the `/up` health route. List routes with
  `laravel route:list`.

Toro note: SwiftUI traffic belongs on API routes with token auth; Inertia
pages on web routes. See authentication.md for the request-guard pattern.
