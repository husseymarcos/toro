# Inertia integration

- Upstream: https://laravel.com/go/docs/0.x/inertia (retrieved 2026-12-09)

Inertia lets handlers render React, Vue, or Svelte page components directly
with props — no separate JSON API or client-side data fetching for web
pages. Support is built into the `inertia` package
(`go.laravel.com/inertia`). New apps come set up with React, TypeScript,
Tailwind, and Vite, with the Inertia middleware already appended to the
`web` group in `bootstrap/app.go` (after auth middleware; every field is
optional — new apps share the app name and session `status`, and render
errors with the `Error` page component).

## Rendering pages

```go
func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Posts/Show", inertia.Props{"post": post})
}
```

`inertia.Render("Posts/Show", ...)` renders `resources/js/pages/Posts/Show.tsx`,
which receives `post` as a prop. The root view is `resources/views/app.html`.

- Props: eager, deferred, lazy/load-when-visible, always/eager variants;
  partial reloads request only the named props. Shared data is merged into
  every page from the middleware.
- Client side: Inertia `<Link>`s and prefetching, forms (validation errors,
  flash data, redirects), polling, and live props over broadcasting channels
  with throttled refreshes.
- Error pages render the `Error` component; expired assets (version
  mismatch) force a full reload. Asset versioning is automatic via Vite
  builds.
- Server-side rendering: `npm run build:ssr` + `INERTIA_SSR=true`, running
  `node bootstrap/ssr/app.js` beside the binary.
- History encryption and DevTools inspection are covered upstream. Client
  features beyond this guide (persistent layouts, manual visits, scroll
  management, Vue/Svelte adapters) follow the Inertia.js v3 documentation.

Tests assert Inertia responses (component, props, partial reloads) — see
testing.md. Toro note: the desktop dashboard and landing page are Inertia
pages on web routes per `SPEC.md`; the iOS app uses the JSON API instead.
