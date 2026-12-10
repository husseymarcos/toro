# Installation & project layout

- Upstream: https://laravel.com/go/docs/0.x/installation (retrieved 2026-12-09)
- Also upstream: https://laravel.com/go/docs/0.x/structure (retrieved 2026-12-09)

Laravel for Go is a full-stack framework built directly on Go's standard
`net/http`: an app is an `http.Handler`, each request embeds `*http.Request`,
and standard Go middleware works unchanged. It is in beta (0.x); breaking
changes before 1.0 are possible.

## Prerequisites and CLI

- Go 1.27 or later, Node.js LTS (frontend), Git.
- Install the Laravel CLI on macOS/Linux with
  `curl -fsSL https://laravel.com/install.sh | sh` (puts `laravel` in
  `~/.laravel/bin`). Verify with `laravel --version`; output should start
  with `Laravel CLI`. Herd or the old Composer installer also ship a
  `laravel` command — check `which -a laravel` if versions conflict.
- Create an app with `laravel new example-app` (pass `--go` to skip the
  language prompt). The CLI creates the project, its `.env` (including a
  generated `APP_KEY`), installs frontend dependencies, and compiles it.
  The Go module is always named `app`, so local packages import as
  `app/models`, `app/handlers/...`, etc.

## Database and running

- New apps default to PostgreSQL via `DATABASE_URL` in `.env`
  (e.g. `postgres://postgres@127.0.0.1/laravel`). SQLite/MySQL/MariaDB are
  supported by swapping the driver package in `bootstrap/app.go` and running
  `go mod tidy`.
- Run migrations with `laravel migrate` (offers to create a missing database).
- Run everything (server + queue worker + Vite) with `laravel dev`; the app
  serves at `http://127.0.0.1:8000` and rebuilds on `.go`/`.env` changes.
- Run app console commands through the CLI from inside the app tree, e.g.
  `laravel route:list`, `laravel list`.
- Production: `npm run build && go build -o app . && ./app` (single binary);
  `INERTIA_SSR=true` + `npm run build:ssr` if using SSR. Health check at
  `/up` (path set in `bootstrap/app.go`).

## Directory structure

| Path | Holds |
| --- | --- |
| `main.go`, `go.mod`/`go.sum` | Entry point; module `app` and dependencies |
| `bootstrap/` | App wiring: `Options()` with routes, middleware, drivers |
| `routes/` | `Web` and `API` route registration functions |
| `handlers/` | Named handler functions, one package per resource area |
| `models/` | ORM models, one file per model |
| `database/migrations/`, `database/seeders/`, `database/factories/` | Schema, seed data, test factories |
| `resources/js/` | Inertia entry point and page components |
| `resources/views/` | Root view (`app.html`) and other views |
| `public/build/` | Vite-built assets (git-ignored build output) |
| `storage/` | Runtime-writable files (uploads, logs); git-ignored paths include the `app` binary, `node_modules/`, `.env` |
| `tests/` | Feature tests |

Toro note: `SPEC.md` targets this layout with `routes/web.go` (Inertia),
`routes/api.go` (token-auth JSON API for SwiftUI), and shared `services/`.
