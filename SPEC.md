# Toro — Product & Technical Specification

## 1. Vision & Scope

Toro is a **personal, single-user** health and training platform that unifies **weightlifting** (MacroFactor Workouts style), **structured running** (Runna style), and **future Ironman triathlon training** inside one mobile-first native iOS app, paired with a desktop dashboard and a remote MCP server for AI agents.

### Core Principles
- **Single-user first:** No multi-tenant bloat, paywalls, social feeds, or App Store distribution constraints (shipped to personal iPhone via TestFlight on a personal Apple Developer license).
- **Unified training load:** Lifting and endurance share one calendar and one fatigue/readiness model.
- **Offline-first on iPhone:** Gym logging and pocket runs must work with zero signal and sync cleanly when online.
- **AI-assisted coaching with code guardrails:** AI agents generate and adapt training blocks via MCP, while deterministic backend rules enforce safe volume/intensity limits.
- **Tight feedback loop:** Every screen includes a fast way to log bugs or ideas while actually working out.

---

## 2. System Architecture

One **Laravel Go** binary serves all three surfaces from a single codebase and database:

```text
┌────────────────────────────────────────────────────────────────────┐
│                    Laravel Go (Single Binary)                      │
│                                                                    │
│  routes/web.go  ──► Inertia.js (Landing Page + Desktop Dashboard)  │
│  routes/api.go  ──► JSON REST API (Token Auth for Native SwiftUI)  │
│  routes/mcp.go  ──► Official Go MCP SDK (/mcp Streamable HTTP)     │
│                                                                    │
│  services/      ──► Shared Domain Logic (Plans, Progression, Load) │
│  models/        ──► Generics ORM + Migrations (SQLite / Postgres)  │
└───────────────┬────────────────────────────────────┬───────────────┘
                │                                    │
     ┌──────────▼──────────┐              ┌──────────▼──────────┐
     │  Native SwiftUI iOS │              │  AI Agents (MCP)    │
     │  - SwiftData Cache  │              │  - Plan Builder     │
     │  - CoreLocation GPS │              │  - Hybrid Coach     │
     │  - TTS Audio Cues   │              │  - Progress Analyst │
     │  - Live Activities  │              │  - Feedback Reader  │
     │  - HealthKit        │              └─────────────────────┘
     └─────────────────────┘
```

### Target Monorepo Structure (when implementation begins)

```text
toro/
├── backend/                 # Laravel Go + Inertia.js + /mcp endpoint
│   ├── routes/              # web.go, api.go, mcp.go
│   ├── services/            # workouts, progression, running, load, feedback
│   ├── models/              # ORM models + migrations
│   └── resources/js/        # Inertia.js landing page & desktop dashboard
├── ios/                     # Native SwiftUI Xcode project (iOS 18+)
│   ├── ToroApp/             # Views, SwiftData models, sync engine, GPS/TTS
│   └── ToroWidgets/         # Live Activities (Dynamic Island rest/run timers)
├── assets/logo/             # App icon & mascot assets
└── docs/                    # SPEC.md, DESIGN.md, laravel-go/ agent reference docs
```

> **Agent Note (Laravel Go):** Because Laravel Go launched in Dec 2026, keep official Laravel Go reference docs in `docs/laravel-go/` once scaffolding starts so coding agents write idiomatic Laravel Go instead of guessing PHP Laravel or generic Go frameworks.

---

## 3. Core Features

### 3.1 Strength Training (MacroFactor Workouts-inspired)
- **Programs & Mesocycles:** Structured multi-week blocks (hypertrophy, strength, maintenance during race peak) with planned deload weeks.
- **Gym Profiles:** Equipment presets (e.g., commercial gym, home setup, travel) that filter exercise swaps.
- **Exercise Library:** Seeded from an open exercise database + custom exercises, primary/secondary muscle group tags, technique cues, and optional reference video links.
- **Active Workout Logger:**
  - Clean set table showing previous performance, target weight/reps/RIR, and actuals.
  - Set types: warm-up, working, drop set, partial, superset grouping.
  - Auto-triggered customizable rest timers with **Dynamic Island / Live Activity** support and haptic alerts.
  - Quick exercise swap, plate calculator, and per-session notes.
- **Smart Auto-Progression:**
  - Double progression and RIR-based target recommendations for the next session.
  - Post-workout summary: muscle group volume, PRs, estimated 1RM trends.

### 3.2 Structured Running (Runna-inspired, Phone-in-Pocket First)
- **Running Plans:** Goal-based blocks (5K, 10K, Half, Marathon, base building) with easy runs, intervals, tempo/threshold, hill repeats, and long runs.
- **Structured Workout Steps:** Ordered step list (`warmup`, `interval`, `recovery`, `steady`, `cooldown`) with target duration/distance and target pace range.
- **Pocket Running Mode (Native iOS):**
  - Background GPS recording via `CoreLocation` (`allowsBackgroundLocationUpdates = true`).
  - Spoken coaching cues via `AVSpeechSynthesizer` with `AVAudioSession` ducking so music/podcasts gently dip while Toro announces interval starts, pace drift ("speed up slightly" / "on target"), splits, and rests.
  - Lock-screen Live Activity showing current step, elapsed time/distance, and live pace.
- **Post-Run Review:** Splits, pace vs. target comparison, route map, elevation, RPE, and shoe mileage tracking.

### 3.3 Unified Hybrid Load & Future Ironman Support
- **One Calendar:** Lift, run, and future `bike`, `swim`, and `brick` workouts live on the same timeline.
- **Readiness & Fatigue:** Quick daily check-in (sleep, soreness, energy, bodyweight) + session RPE load so lifting and endurance balance each other.
- **Future Watch & Ironman Extensions:**
  - HealthKit bidirectional workout/biometric sync.
  - Optional Intervals.icu / Strava / Garmin sync once a watch is added.
  - Triathlon-specific fields: swim distance/pace per 100m, bike power/cadence/TSS, brick transitions, and race fueling notes.

### 3.4 Desktop Web App (Inertia.js)
- **Landing / Personal Home:** Clean overview of Toro's Obsidian Ember identity and quick entry to the dashboard.
- **Training Calendar:** Month/week view with color-coded discipline dots (Lift, Run, Bike, Swim) and drag/reschedule support.
- **Analytics & Insights:** Weekly muscle-group volume, estimated 1RM progression, weekly running mileage, pace trends, and combined load.
- **Plan & Block Editor:** Comfortable big-screen editing of multi-week lifting and running programs.
- **Feedback Triage Board:** View, filter, and close issues reported from the iOS app.

### 3.5 Remote MCP Server (`/mcp`)
Mounted directly on Laravel Go's `net/http` server using `github.com/modelcontextprotocol/go-sdk/mcp` behind bearer-token auth.

#### Planned MCP Tools
- **Read Context:**
  - `get_training_summary(days)` — Recent lifts, runs, volume, mileage, and fatigue trend.
  - `get_plan(start_date, end_date)` — Upcoming scheduled workouts and active training block.
  - `get_workout_detail(workout_id)` — Full set-by-set lift log or interval/split run breakdown.
  - `get_exercise_history(exercise_id)` — Historical sets, PRs, and progression trend.
  - `get_readiness_log(days)` — Daily check-ins, soreness, bodyweight, sleep.
- **Coach Actions (Plan Management):**
  - `create_training_block(spec)` — Create a multi-week lifting, running, or hybrid block (validated against safety guardrails).
  - `upsert_planned_workout(workout)` — Add, reschedule, or adjust a single workout (e.g., around travel or soreness).
  - `suggest_progression(exercise_id)` — Compute next-session load/rep targets.
- **Feedback & Self-Improvement Loop:**
  - `list_feedback(status)` — Read bugs, UX friction, and feature ideas logged from the iOS app.
  - `update_feedback(id, status, notes)` — Mark feedback resolved or linked to a fix.

#### Hard Coaching Guardrails (Enforced in Go Services)
- Cap weekly running mileage ramp rate (default max ~10–15% week-over-week, configurable with explicit override).
- Prevent back-to-back high-intensity lower-body sessions + hard speedwork without an explicit warning flag.
- Schedule periodic deload weeks in multi-week blocks.

### 3.6 In-App Feedback & Issue Reporting
- Accessible from a persistent button (and optional shake gesture) in iOS and desktop.
- Captures: category (`bug | ux | idea | coach`), freeform note, current screen/route, app version, device info, optional screenshot, and active workout ID (if mid-session).
- Stored in the backend `feedback_items` table, viewable in Inertia.js, readable via MCP, and optionally mirrored to GitHub Issues.

---

## 4. Unified Data Model (Draft)

- `training_blocks` — `id, name, goal, discipline_focus, start_date, end_date, status`
- `workouts` — `id, block_id, discipline (lift|run|bike|swim|brick), title, scheduled_date, status (planned|completed|skipped), started_at, ended_at, duration_sec, rpe, notes, fueling_notes, external_source, external_id, swim_pool_length_m, swim_environment (pool|open_water), swim_pace_sec_per_100m, bike_avg_power_w, bike_normalized_power_w, bike_avg_cadence_rpm, bike_environment (indoor|outdoor), bike_tss`
- `brick_legs` — `id, workout_id, leg_index, discipline (bike|run), transition_time_sec` (ordered legs of a brick workout; `transition_time_sec` is the transition into that leg)
- `padel_matches` — `id, played_date, status (planned|completed|skipped), duration_sec, rpe, partner_name, opponent_names_json, result (won|lost), score_text, notes` (own synced activity, separate from workout disciplines; completed matches contribute session RPE × duration to training load)
- `exercises` — `id, name, primary_muscle, secondary_muscles_json, equipment, cue_notes, video_url, is_custom`
- `gym_profiles` — `id, name, equipment_json`
- `workout_exercises` — `id, workout_id, exercise_id, order_index, superset_group, target_sets, target_rep_min, target_rep_max, target_rir, rest_sec`
- `workout_sets` — `id, workout_exercise_id, set_index, set_type (warmup|working|drop|partial), weight_kg, reps, rir, completed_at`
- `endurance_steps` — `id, workout_id, step_index, step_type (warmup|interval|recovery|steady|cooldown), target_type (time|distance), target_value, pace_min_sec_km, pace_max_sec_km, hr_zone`
- `endurance_telemetry` — `id, workout_id, distance_m, avg_pace_sec_km, elevation_gain_m, avg_hr, splits_json, route_polyline`
- `readiness_checkins` — `id, date, bodyweight_kg, sleep_hours, soreness_1_5, energy_1_5, notes`
- `feedback_items` — `id, category, message, screen_name, context_json, screenshot_path, status (open|in_progress|done), github_issue_url, created_at`
- `step_buckets` — `id, date, hour (0-23), steps, distance_m` (hourly step buckets imported from Apple Health; daily/weekly totals are sums over buckets; context only, never feeds training load)
- `app_settings` — `id, daily_step_goal` (synced singleton settings row; the fixed daily step goal, constant regardless of training days)

---

## 5. Phased Roadmap

1. **Phase 0 — Brand & Foundation:** Finalize Obsidian Ember icon safe-zone, Toro mascot poses, and scaffold Laravel Go + Inertia.js + SwiftUI monorepo.
2. **Phase 1 — Core Gym + Unified Calendar + Feedback:** Offline-first iOS strength logger, rest timer Live Activity, auto-progression, Inertia desktop calendar, and in-app feedback button.
3. **Phase 2 — MCP Server & AI Coach:** Mount `/mcp` in Laravel Go, wire coaching guardrails, connect agents to build/adjust hybrid plans and read feedback.
4. **Phase 3 — Pocket Running Mode:** Structured running workouts, background GPS (`CoreLocation`), audio pace/interval coaching over music (`AVSpeechSynthesizer`), and post-run splits/maps.
5. **Phase 4 — Watch Sync & Ironman Mode:** HealthKit / Intervals.icu / Garmin sync, swim/bike/brick workouts, multi-sport training load (CTL/ATL/TSB), and race fueling notes.
