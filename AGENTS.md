# AGENTS.md

## Backend conventions

Laravel Go is new (beta, 0.x) and agents have little training data on it.
Before writing backend code, read the vendored reference summaries in
[docs/laravel-go/](docs/laravel-go/README.md) — one file per topic
(installation, routing, models, migrations, seeders, auth, validation,
testing, Inertia, configuration, deployment), each citing its upstream URL.
Follow those idioms (plain Go structs, `net/http`, explicit wiring in
`bootstrap/app.go`) instead of guessing PHP Laravel or generic Go APIs.
