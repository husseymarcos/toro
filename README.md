<p align="center">
  <img src="assets/logo/toro-app-icon-rounded.png" alt="Toro App Icon — Obsidian Ember" width="160" />
</p>

<h1 align="center">Toro</h1>

<p align="center">
  <strong>Personal all-in-one strength, running, and future Ironman training app.</strong><br/>
  Native SwiftUI on iOS · Laravel Go + Inertia.js on Desktop · Remote MCP Server for AI Coaching
</p>

---

## Why Toro?

Paid training apps like **Runna** and **MacroFactor Workouts** have great UX and domain logic, but they are expensive (~$32/mo combined) and siloed—neither knows you squatted heavy yesterday before today's tempo run, or that you're building toward an Ironman.

**Toro** is a personal, single-user training hub designed for hybrid athletes:
- **Strength & hypertrophy** (MacroFactor Workouts style): structured programs, gym profiles, RIR logging, rest timers, and smart auto-progression.
- **Structured running** (Runna style): personalized training blocks, interval/tempo/long-run workouts, pocket GPS tracking, and live audio pace cues over your music.
- **Ironman-ready**: unified multi-sport schema (`lift`, `run`, `bike`, `swim`, `brick`) so triathlon training plugs in cleanly later.
- **AI-native via MCP**: connect Toro directly to AI agents so your agent acts as both your hybrid coach (reading logs, building/adjusting plans inside safe guardrails) and your developer (reading in-app bug/feedback reports).
- **In-app feedback loop**: capture bugs, UX friction, and feature ideas mid-workout straight into your backlog.

## Stack

| Layer | Technology | Role |
|---|---|---|
| **Backend + DB** | [Laravel Go](https://laravel.com/blog/introducing-laravel-for-go) (SQLite / Postgres) | Single Go binary: ORM, migrations, auth, queues, REST API (`/api/*`) |
| **Desktop & Landing** | **Inertia.js** (React/TS) served by Laravel Go | Multi-week calendar, volume/pace/load charts, plan editor, feedback triage |
| **Mobile App** | **Native SwiftUI** (iOS, TestFlight) | Offline-first gym logger, Live Activities (Dynamic Island), pocket GPS + audio coaching, HealthKit |
| **Agent Integration** | **Go MCP SDK** (`modelcontextprotocol/go-sdk`) | Mounted at `/mcp` inside the same Laravel Go binary (Streamable HTTP + bearer auth) |

## Run the backend

Prerequisites: Go (see the `go` directive in [`backend/go.mod`](backend/go.mod)) and Git. The Laravel CLI is optional; every command below also works through the app binary itself.

```sh
cd backend
cp .env.example .env     # SQLite by default (storage/database.sqlite)
go run . key:generate    # writes APP_KEY into .env
go run . migrate         # creates the SQLite database and runs migrations
go run .                 # serves http://127.0.0.1:8000 — health check at GET /up
```

Run the tests (in-memory SQLite, no database setup needed):

```sh
cd backend
scripts/check.sh         # go vet + go test, sharing compiled packages between worktrees
```

For Postgres (production), set `DB_CONNECTION=pgsql` with `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, and `DB_PASSWORD` in `backend/.env` or the process environment — or set `DATABASE_URL=postgres://…` directly, which takes precedence. Build the single production binary with `go build -o app .` and run `./app` (plus `./app migrate --force` before serving new code).

## Connect an agent

Toro serves a remote MCP server at `/mcp` (Streamable HTTP, same binary) behind the same bearer tokens as `/api/*`. On a fresh install, create Toro's single user first (tokens belong to that user), then mint a token for your agent and register the endpoint with Claude Code:

```sh
cd backend
go run . user:create               # once, on a fresh install — prompts for name, email, password
# or unattended: printf '%s\n' "$PASSWORD" | go run . user:create --password-stdin "Your Name" you@example.com
go run . token:create claude-mcp   # prints the toro_… token once — store it now
claude mcp add --transport http toro http://127.0.0.1:8000/mcp \
  --header "Authorization: Bearer toro_…"
```

Restart the agent session and ask it to call the `ping` tool — it replies `pong`. Agents can also triage in-app feedback on this endpoint: `list_feedback(status?, category?)` reads live items with their capture context and screenshot reference, and `update_feedback(id, status, notes, github_issue_url?)` moves an item forward through triage (`open -> in_progress -> done`), appends a triage note, and links a GitHub issue. The training read tools from [`SPEC.md`](SPEC.md) §3.5 (`get_training_summary`, `get_plan`, `get_workout_detail`, `get_exercise_history`, `get_readiness_log`) share the REST services, and the coach write tools build and adjust plans inside the same guardrails: `create_training_block(spec)` creates a block with its planned workouts in one all-or-nothing transaction, `upsert_planned_workout(workout)` adds, reschedules (send only `id` and `scheduled_date`), or edits one workout, and `suggest_progression(exercise_id)` returns next-session load/rep targets. Guardrail errors (weekly running ramp, deload cadence) reject a write unless `override_reason` is set — the reason is then recorded in the written workouts' notes — while warnings (heavy lower-body lift next to a hard run) return alongside success in `guardrail_warnings`. Any MCP client that speaks Streamable HTTP works: point it at `<your Toro URL>/mcp` with an `Authorization: Bearer …` header.

## Docs

- [`SPEC.md`](SPEC.md) — Full product, architecture, data model, MCP tool contract, and phased roadmap.
- [`openapi.yaml`](openapi.yaml) — OpenAPI 3.1 contract for `/api/*` (ADR-0001 offline sync). Lint with `npx @redocly/cli lint openapi.yaml`.
- [`DESIGN.md`](DESIGN.md) — **Obsidian Ember** color palette, typography, and **Toro** mascot guidelines.
- [`assets/logo/toro-app-icon.png`](assets/logo/toro-app-icon.png) — Selected Obsidian Ember app icon concept.
- **GitHub Issues** — Full breakdown of epics and build tasks (no code uploaded yet).
