# Toro — Brand & Design Direction (Obsidian Ember)

> **Where the system lives (web):** every token is defined once in
> [`backend/resources/css/system.css`](backend/resources/css/system.css) and every component in
> [`backend/resources/js/components/system.tsx`](backend/resources/js/components/system.tsx).
> Run the backend locally and open **`/design-system`** to see all of it live. The route only exists
> when `APP_ENV` is `local` or `testing`, and shows every component in light and dark. Tailwind's default palette is turned off, so only the colors
> below can be used. A hex value anywhere else in `resources/js` is a bug.

<p>
  <img src="assets/logo/toro-app-icon.png" alt="Toro Obsidian Ember Icon" width="128" />
</p>

## Brand Personality

- **Mascot-first & indie-crafted:** Playful, warm, and confident—inspired by Apple Design Award indie iOS apps (clean silhouettes, big expressive eyes, tactile lighting).
- **Anti-gym-bro:** No aggressive chrome, dark-red clichés, or cluttered metric walls. Quiet dark surfaces let data and Toro's warm glow breathe.
- **Unifying symbol:** Toro is a friendly, sturdy little bull—built for heavy lifting, long miles, and relentless Ironman endurance.

---

## Look: Glossy

Things you press are **raised and glossy**: a top highlight, a soft bottom shade and a hairline
ring, like a candy key. Things you type into are **sunken wells**. Cards are glossy slabs with a top
sheen. Three finishes cover every raised control:

| Finish | Light | Dark | Use |
|---|---|---|---|
| `gloss` | white → `#F1F1F4` | `#2A2A33` → `#1C1C23` | Secondary buttons, chips, selected thumbs |
| `ink` | near-black glass | white glass | The strong neutral: save, toasts |
| `accent` | ember glass `#FF9A6E` → `#F2471A` | same | The one primary action per view, PRs |

---

## Color System (Light + Dark)

Thirteen colors. Every one is semantic and switches with `data-theme` on `<html>` (or on any
element, which renders that subtree in the other theme). The default follows the system setting;
the user can pin light or dark, stored in `localStorage` under `toro-theme`.

| Token | Light | Dark | Usage |
|---|---|---|---|
| `canvas` | `#F4F4F5` | `#09090D` | App background |
| `surface` | `#FFFFFF` | `#131318` | Cards, menus |
| `raised` | `#FAFAFA` | `#1B1B22` | Hover and disabled fills |
| `line` | `#E4E4E7` | `#26262E` | Hairlines |
| `line-strong` | `#D4D4D8` | `#36363F` | Hovered borders |
| `fg` | `#0C0C0F` | `#F7F6F3` | Text and numbers |
| `muted` | `#71717A` | `#9B9BA6` | Labels, metadata |
| `subtle` | `#A1A1AA` | `#63636E` | Placeholders only |
| `accent` | `#FF5B2E` | `#FF5B2E` | Ember: primary action, focus, active |
| `accent-fg` | `#2B0A00` | `#2B0A00` | Text on ember |
| `ok` | `#15803D` | `#4ADE80` | Done, synced |
| `warn` | `#B45309` | `#FBBF24` | Needs a look |
| `danger` | `#DC2626` | `#F87171` | Failed, destructive |

Badges and notices derive their tint and text from one mid tone per state
(`neutral`, `accent`, `ok`, `warn`, `danger`) with `color-mix`, so no extra tokens exist for them.

### Color Rules
- **One accent.** Ember is the only brand color in the UI. Amber and gold are gone; the gloss
  gradient is ember to a lighter ember.
- **Disciplines have no color.** Lift, run, bike, swim and brick are told apart by icon and name
  (`DisciplineChip`). This removed five colors and the green/yellow clashes with
  the status tones.
- **Color never carries meaning alone.** A status color always sits next to its word.
- **Text on ember is dark** (`accent-fg`). Cream on `#FF5B2E` is about 2.9:1 and fails contrast.

---

## Typography

- **iOS (SwiftUI):**
  - **Display & Big Numerals** (rest timer, pace, weight, PRs): `SF Pro Rounded` (`.rounded` design) to echo Toro's soft rounded form.
  - **Body & Tables** (sets, reps, splits): `SF Pro` with `.monospacedDigit()` on all dynamic numbers.
- **Web:** **Geist** and **Geist Mono**, Vercel's faces, self-hosted and bundled into the binary.
  Mono is for labels, units and code. `tabular-nums` on every changing number.

### Type Roles
One scale for both platforms. On the web each role is a utility (`type-numeral`, `type-title`, ...).

| Role | Size / line height | Weight | Use |
|---|---|---|---|
| `numeral` | 48 / 52 | 600, tabular, −4.5% tracking | Rest timer, pace, weight, stats |
| `title` | 26 / 32 | 600, −3.5% tracking | Page titles |
| `heading` | 15 / 22 | 600 | Card and section headings |
| `body` | 14 / 21 | 400 | Running text |
| `label` | 11 / 16 | Mono 500, caps | Field groups, stat labels |
| `caption` | 12.5 / 18 | 400 | Metadata, timestamps, hints |

---

## Shape, Depth & Motion

- **Radius:** pills for buttons, chips, segmented controls and toasts; 10px for fields; 14px for
  notices; 18px for cards.
- **Spacing:** 4pt grid (Tailwind's default spacing scale).
- **Motion:** springs (`cubic-bezier(0.34, 1.56, 0.64, 1)`) for things that move to a new place:
  segmented thumbs, switches, menus popping open, checks. `ease-out-soft` for fills and
  fades. Presses sink 1px and scale to ~0.98. Everything respects `prefers-reduced-motion`.
- **Cards:** one group of content. Never nest a card in a card.

## Components (one version each)

Each component has one look; the catalogue at `/design-system` shows all of them.

| Component | Look |
|---|---|
| Badge | Glossy candy pill in the state's color, always with a word |
| Discipline | Glossy chip with the discipline's icon and name |
| Input | Sunken well; ember focus ring; red ring when invalid |
| Select | Toro's own glossy listbox, never the native one |
| Textarea | Composer: grows with its text, actions in its footer |
| SegmentedControl | Ember thumb that springs between segments |
| Card | Glossy slab with top highlight and sheen |
| Stat | Tabular number; the change sits in a candy badge |
| Progress | Segments: one pill per step, done ones in ember |
| Notice | Tinted banner on the page; ink toast for quick confirmations |

Not in the system: tabs (use SegmentedControl), progress bars and rings, colored discipline tiles.

## Mascot Guidelines & Poses

Toro keeps a **single recognizable silhouette** (glowing coral-orange to amber body, smooth cream crescent horns, bright white pill eyes, golden nose ring) with no text or logos on the character.

### Pose Kit (SwiftUI + Web)
Transparent and glow-free, so every pose works on light and dark. In SwiftUI use
`Image("mascot-<pose>")`; on the web import `resources/images/mascot/mascot-<pose>.webp`.
All poses share one canvas, and `idle` and `blink` line up exactly. The poses are cut from the
app icon: regenerate with `assets/mascot/export_mascot.py`, never edit the exports by hand
(see [`assets/mascot/README.md`](assets/mascot/README.md)).

![Pose sheet](assets/mascot/pose-sheet.png)

1. `idle` — Today tab header & calm resting state
2. `blink` — Subtle life loop
3. `hello` — Onboarding & welcome
4. `thinking` — Syncing workouts or waiting on MCP coach updates
5. `celebrate` — PR unlocked, workout finished, weekly target hit
6. `sleeping` — Rest days & deload weeks
7. `oops` — Offline/error state & inside the in-app feedback sheet

### App Icon
- Done: character padded to 90% scale on `#09090D` (~9 points more horizontal
  margin) and exported as an Xcode `AppIcon.appiconset` plus web favicons.
  See [`assets/logo/README.md`](assets/logo/README.md) — regenerate with
  `assets/logo/export-icons.sh`, never edit the exports by hand.
