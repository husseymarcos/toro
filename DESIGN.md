# Toro — Brand & Design Direction (Obsidian Ember)

<p>
  <img src="assets/logo/toro-app-icon.png" alt="Toro Obsidian Ember Icon" width="128" />
</p>

## Brand Personality

- **Mascot-first & indie-crafted:** Playful, warm, and confident—inspired by Apple Design Award indie iOS apps (clean silhouettes, big expressive eyes, tactile lighting).
- **Anti-gym-bro:** No aggressive chrome, dark-red clichés, or cluttered metric walls. Quiet dark surfaces let data and Toro's warm glow breathe.
- **Unifying symbol:** Toro is a friendly, sturdy little bull—built for heavy lifting, long miles, and relentless Ironman endurance.

---

## Color System (Dark-First)

### Surfaces
| Token | Hex | Usage |
|---|---|---|
| `bg-obsidian` | `#09090D` | App canvas & icon background |
| `bg-surface` | `#14141C` | Primary cards, bottom sheets, sidebar |
| `bg-elevated` | `#1E1E2A` | Active workout row, modals, hover states |
| `border-subtle` | `#2A2A38` | Hairline dividers & inputs |

### Brand & Text
| Token | Hex | Usage |
|---|---|---|
| `brand-ember` | `#FF5B2E` | Primary CTAs, active set highlight, brand accent |
| `brand-amber` | `#FFB347` | Hero gradient endpoint (`#FF5B2E → #FFB347`) for PRs & completion |
| `brand-gold` | `#FFB82E` | PR badges, streaks, Toro's nose-ring accent |
| `text-cream` | `#FAF7F2` | Primary text (warmer and easier on eyes than pure white) |
| `text-muted` | `#9A9AA8` | Labels, timestamps, secondary metadata |

### Discipline Accents
| Discipline | Token | Hex |
|---|---|---|
| **Lift (Strength)** | `discipline-lift` | `#FF5B2E` (Ember) |
| **Run** | `discipline-run` | `#34D399` (Mint) |
| **Bike (Ironman)** | `discipline-bike` | `#FFB82E` (Gold) |
| **Swim (Ironman)** | `discipline-swim` | `#38BDF8` (Pool Blue) |

---

## Typography

- **iOS (SwiftUI):**
  - **Display & Big Numerals** (rest timer, pace, weight, PRs): `SF Pro Rounded` (`.rounded` design) to echo Toro's soft rounded form.
  - **Body & Tables** (sets, reps, splits): `SF Pro` with `.monospacedDigit()` on all dynamic numbers.
- **Desktop (Inertia.js):**
  - `Plus Jakarta Sans` or `Inter` with `font-variant-numeric: tabular-nums` on charts, tables, and calendars.

---

## Mascot Guidelines & Planned Poses

Toro keeps a **single recognizable silhouette** (glowing coral-orange to amber body, smooth cream crescent horns, bright white pill eyes, golden nose ring) with no text or logos on the character.

### Planned Pose Kit (SwiftUI + Web)
1. `idle` — Today tab header & calm resting state
2. `blink` — Subtle life loop
3. `hello` — Onboarding & welcome
4. `thinking` — Syncing workouts or waiting on MCP coach updates
5. `celebrate` — PR unlocked, workout finished, weekly target hit
6. `sleeping` — Rest days & deload weeks
7. `oops` — Offline/error state & inside the in-app feedback sheet

### App Icon Polish TODO
- Slightly tighten character scale (~8–10% extra breathing room on left/right edges) before exporting final Xcode `AppIcon.appiconset` so iOS squircle masking keeps generous margins.
