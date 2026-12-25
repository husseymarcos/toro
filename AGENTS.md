# AGENTS.md

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues for `husseymarcos/toro`, via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default triage labels (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.

## Backend conventions

Laravel Go is new (beta, 0.x) and agents have little training data on it.
Before writing backend code, read the vendored reference summaries in
[docs/laravel-go/](docs/laravel-go/README.md) — one file per topic
(installation, routing, models, migrations, seeders, auth, validation,
testing, Inertia, configuration, deployment), each citing its upstream URL.
Follow those idioms (plain Go structs, `net/http`, explicit wiring in
`bootstrap/app.go`) instead of guessing PHP Laravel or generic Go APIs.

## iOS conventions

Before changing iOS tests or CI, read [docs/ios-testing.md](docs/ios-testing.md):
which gates run on pull requests/`main` vs the nightly simulator shards,
and the XCUITest synchronization rules (conditions over fixed sleeps).

Run local iOS builds and UI tests only through `scripts/ios.sh`, never raw
`xcodebuild`: it queues heavy work across worktrees so parallel agents do not
overload the Mac or share a simulator.
