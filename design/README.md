# Design tokens — source of truth

`tokens.json` encodes every token in [DESIGN.md](../DESIGN.md) (Obsidian Ember,
light + dark) once. A stdlib-only Python generator turns it into the files each
platform imports. Wiring those files into the Xcode project (#27) and the
Inertia app (#54) is those tickets' job; this directory only produces them.

## Files

| File | What |
|---|---|
| `tokens.json` | Source of truth: 13 semantic colors (light + dark), gradients, tones, fonts, type roles, radius, motion |
| `generate_tokens.py` | Generator + drift/staleness check (stdlib only) |
| `generated/ToroTokens.swift` | SwiftUI: `Color` extensions (adaptive + pinned light/dark), `LinearGradient` finishes, `Font.toroDisplay(size:)` + one helper per type role |
| `generated/toro-tokens.css` | CSS custom properties: one `--<token>` per color per theme (`:root`/`[data-theme='light']` and `[data-theme='dark']`), plus gradients, radius, easing |
| `generated/tailwind-theme.css` | Tailwind v4 `@theme inline` mapping (`--color-canvas: var(--canvas)`, …) — the v4 equivalent of `theme.extend.colors` — plus one `@utility type-*` per type role |
| `test_tokens.py` | Unit tests for the generator and outputs |

## Regenerate and check

```bash
python3 design/generate_tokens.py           # rewrite generated/
python3 design/generate_tokens.py --check   # exit 1 if generated/ is stale or tokens drift
python3 -m unittest discover -s design      # tests
swiftc -typecheck design/generated/ToroTokens.swift
```

`--check` fails when a generated file differs from a fresh render, when a hex
in DESIGN.md is missing from `tokens.json` (or a token color is absent from
DESIGN.md), or when the 13 colors drift from the live web values in
`backend/resources/css/system.css`. CI runs all of this on changes under
`design/`, DESIGN.md, or `system.css`.

## Consumer notes

- **iOS (#27):** add `ToroTokens.swift` to the app target. Use `Color.canvas`
  (adapts to light/dark) or `Color.canvasDark` to pin a mode.
  `Font.toroDisplay(size:)` is SF Pro Rounded for big numerals; apply
  `.monospacedDigit()` to every dynamic number (timer, pace, weight).
- **Web (#54):** `@import` `toro-tokens.css`, then `tailwind-theme.css`, after
  Tailwind. Utilities come out as `bg-canvas`, `text-fg`, `border-line`, …

## Decisions (issue #12 brief vs. current DESIGN.md)

Issue #12 was written against the original dark-only DESIGN.md. PR #91 replaced
that system before this ticket ran, so tokens follow the current DESIGN.md:

- **Discipline colors removed.** The old `discipline-lift/run/bike/swim`
  accents are gone ("Disciplines have no color" — icon + name via
  `DisciplineChip`). `tokens.json` keeps an explicitly empty `"discipline": {}`.
- **Amber and gold removed.** The old hero gradient `#FF5B2E → #FFB347` is
  replaced by `gradient.accent` `#FF5B2E → #FF9A6E`; the glossy primary finish
  is `gloss-accent` `#FF9A6E → #FF6A3D → #F2471A` (DESIGN.md lists the
  endpoints; the mid stop comes from `system.css`).
- **Light mode is now part of the system** (13 colors × light/dark), so every
  color token carries both values instead of the brief's single hex.
- **Fonts:** web is Geist/Geist Mono (not Plus Jakarta Sans/Inter); iOS keeps
  SF Pro Rounded display + SF Pro body with `.monospacedDigit()`.
- **Tailwind v4:** the repo uses `@tailwindcss/vite` v4, so instead of a
  `tailwind.config` `theme.extend`, the generator emits an `@theme inline`
  CSS block keyed by the same token names — matching `system.css`.
- Old→new color mapping: `bg-obsidian`→`canvas` (dark `#09090D` unchanged),
  `bg-surface`→`surface`, `bg-elevated`→`raised`, `border-subtle`→`line`,
  `brand-ember`→`accent`, `text-cream`→`fg`, `text-muted`→`muted`.
