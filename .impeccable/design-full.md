---
name: DevEx Harness hub
description: The local web hub (port 4400) that runs and watches the harness tools; a dense, quiet zinc workbench in dark and light.
colors:
  night-bg: "hsl(240 10% 3.9%)"
  night-card: "hsl(240 10% 5.5%)"
  night-soft: "hsl(240 3.7% 15.9%)"
  night-fg: "hsl(0 0% 98%)"
  night-muted: "hsl(240 5% 64.9%)"
  night-ring: "hsl(240 4.9% 83.9%)"
  night-accent: "hsl(217.2 91.2% 63.5%)"
  night-ok: "hsl(142 71% 45%)"
  night-warn: "hsl(38 92% 50%)"
  night-err: "hsl(0 72% 65%)"
  day-bg: "hsl(0 0% 100%)"
  day-soft: "hsl(240 4.8% 95.9%)"
  day-line: "hsl(240 5.9% 90%)"
  day-fg: "hsl(240 10% 3.9%)"
  day-ink: "hsl(240 5.9% 10%)"
  day-muted: "hsl(240 3.8% 45%)"
  day-accent: "hsl(221.2 83.2% 50%)"
  day-ok: "hsl(142 72% 27%)"
  day-warn: "hsl(32 95% 31%)"
  day-err: "hsl(0 72% 44%)"
typography:
  hero:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "clamp(20px, 2.4vw, 28px)"
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: "-0.02em"
  metric:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "22px"
    fontWeight: 700
    letterSpacing: "-0.02em"
    fontFeature: "tnum"
  card-title:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "16px"
    fontWeight: 600
  section-title:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "14px"
    fontWeight: 600
    lineHeight: 1.35
  body:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.5
  control:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "13px"
    fontWeight: 500
  small:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "12px"
    fontWeight: 400
    lineHeight: 1.4
  eyebrow:
    fontFamily: "Atkinson Hyperlegible Next, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "11px"
    fontWeight: 600
    letterSpacing: "0.06em"
  mono:
    fontFamily: "Atkinson Hyperlegible Mono, ui-monospace, SFMono-Regular, Menlo, monospace"
    fontSize: "12.5px"
    fontWeight: 400
    lineHeight: 1.5
rounded:
  xs: "4px"
  sm: "6px"
  md: "8px"
  lg: "12px"
  pill: "999px"
spacing:
  "2xs": "2px"
  xs: "4px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  xl: "20px"
  "2xl": "24px"
components:
  button-primary:
    backgroundColor: "{colors.night-fg}"
    textColor: "{colors.day-ink}"
    typography: "{typography.control}"
    rounded: "{rounded.sm}"
    padding: "0 12px"
    height: "32px"
  button-secondary:
    textColor: "{colors.night-fg}"
    typography: "{typography.control}"
    rounded: "{rounded.sm}"
    padding: "0 12px"
    height: "32px"
  button-secondary-hover:
    backgroundColor: "{colors.night-soft}"
  button-icon:
    rounded: "{rounded.sm}"
    size: "32px"
  input:
    textColor: "{colors.night-fg}"
    typography: "{typography.control}"
    rounded: "{rounded.sm}"
    padding: "0 12px"
    height: "36px"
  card:
    backgroundColor: "{colors.night-card}"
    rounded: "{rounded.lg}"
    padding: "20px"
  rail-tab:
    textColor: "{colors.night-muted}"
    typography: "{typography.control}"
    rounded: "{rounded.sm}"
    padding: "6px 10px"
    height: "32px"
  rail-tab-hover:
    backgroundColor: "{colors.night-soft}"
    textColor: "{colors.night-fg}"
  badge:
    typography: "{typography.small}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  toast:
    backgroundColor: "{colors.night-fg}"
    textColor: "{colors.night-bg}"
    rounded: "{rounded.pill}"
    padding: "8px 14px"
---

# Design System: DevEx Harness hub

This file is the visual system of the hub UI, written from the shipped code: `web/shell.css` (with the self-hosted fonts in `web/fonts/`), `internal/uikit/kit.css`, `internal/uikit/icons.js`, `web/shell.js` and `web/remotesetup.js`. Architecture and the original plan live in [ARCHITECTURE.md](ARCHITECTURE.md). When this file and the CSS disagree, the CSS wins and this file is stale.

## Overview

**Creative North Star: "The Quiet Workbench"**

The hub is where a developer watches an agent work, for hours at a time, next to an IDE. It borrows the shadcn/ui zinc palette and keeps it almost colourless: near-black (or white) surfaces, hairline borders, one blue accent for "you are here", and four status hues that appear only when something needs reading. Density is high (13px controls, 32px rows), and chrome stays out of the way so the work (chat, code, logs, the trail) is what you see.

Both themes are first class. The choice comes from `localStorage.theme`, then `prefers-color-scheme`, and is set on `<html data-theme>` before first paint, so there is no flash. Embedded tools get the theme too: the shell posts it to their frames.

**Key Characteristics:**
- Zinc neutrals, one accent, status colours only for status.
- Hairline 1px borders and tonal layering; shadows are barely there on cards and real only on things that float.
- 13px controls, 14px body, Atkinson Hyperlegible Next and Mono, self-hosted.
- Two sidebars around a fluid main area; the right one becomes a drawer on phones.
- Short copy: one line up front, detail behind an ⓘ.

## Colors

Two themes on the same token names in `web/shell.css` (`:root` is dark, `:root[data-theme="light"]` is light). Components use the semantic tokens (`--bg`, `--panel`, `--card`, `--fg`, `--muted`, `--border`, `--input`, `--secondary`, `--ring`, `--primary`, `--primary-fg`, `--accent`, `--ok`, `--warn`, `--err`), never raw values. `kit.css` re-maps them to `--k-*` with the dark values as fallbacks, so Kit pieces look right on a bare page.

### Neutral

| Token | Dark | Light | Job |
|---|---|---|---|
| `--bg` / `--background` | Night (`hsl(240 10% 3.9%)`, #09090b) | Day (`hsl(0 0% 100%)`) | Page; input fills in older forms |
| `--panel` / `--card` | Night card (`hsl(240 10% 5.5%)`, #0d0d0f) | white | Top bar, rail, sidebar, cards |
| `--secondary` | Soft zinc (`hsl(240 3.7% 15.9%)`, #27272a) | `hsl(240 4.8% 95.9%)` | Hover fills, assistant bubbles, step numbers |
| `--border` | same as soft zinc | Day line (`hsl(240 5.9% 90%)`) | Every hairline |
| `--input` | same as soft zinc | Day line | Control borders, secondary button border |
| `--fg` | `hsl(0 0% 98%)` | `hsl(240 10% 3.9%)` | Text |
| `--muted` | Muted zinc (`hsl(240 5% 64.9%)`, 7.8:1 on bg) | `hsl(240 3.8% 45%)` (5.0:1, 4.6:1 on `--secondary`) | Labels, hints, summaries, inactive tabs |
| `--ring` | `hsl(240 4.9% 83.9%)` | `hsl(240 5.9% 10%)` | Focus ring, hover border on cards |
| `--primary` / `--primary-fg` | white on ink | ink on white | Primary button, user chat bubble, counters |

### Primary accent

- **Signal Blue** (`--accent`; dark `hsl(217.2 91.2% 63.5%)` #4d8ef7, light `hsl(221.2 83.2% 50%)` #1558ea): links, the active rail tab (14% tint plus a 2px inset bar), the current setup step, the ⓘ button when open, `info` status icons, kit focus outlines. Never a large fill.

### Status

- **ok** (dark `hsl(142 71% 45%)`, light `hsl(142 72% 27%)`): done, running, connected.
- **warn** (dark `hsl(38 92% 50%)`, light `hsl(32 95% 31%)`): needs attention, not broken; also a starting tool's dot.
- **err** (dark `hsl(0 72% 65%)`, light `hsl(0 72% 44%)`): failed, over budget, invalid field.

**The 4.5 Floor Rule.** `--muted`, `--accent` and the status colours are set so text in them reads at 4.5:1 or better on `--bg`, `--card` and `--secondary`, and on their own 10 to 16% tints, in both themes. Change a lightness, re-measure all of them. Text on a solid accent or err fill uses `--bg`, not white (the setup step mark, the destructive button, the error toast).

Tints are always `color-mix(in srgb, <status> N%, transparent)`: about 9 to 10% for box fills, 35 to 45% for their borders, 14% for the active tab, 18 to 25% for dot halos.

**The Icon Carries It Rule.** A status is never colour alone: `say()` puts an icon (check, info, warning, stop) in front of the text and colours only the icon; the text stays `--fg`. Dots and badges pair with a word.

**The One Accent Rule.** Blue means "selected or current". Do not use it for decoration or as a second brand colour.

## Typography

**Sans:** Atkinson Hyperlegible Next (`--sans`), falling back to `ui-sans-serif`, `system-ui`. **Mono:** Atkinson Hyperlegible Mono (`--mono`), falling back to `ui-monospace`, SFMono-Regular, Menlo. Both are SIL OFL 1.1, self-hosted from `web/fonts/` (embedded in the binary, served as `font/woff2`) and `site/assets/fonts/`: one variable woff2 each, cut to weights 400 to 700, `font-display: swap`, the sans preloaded. No CDN. Body is set on `body` at 14px/1.5 with antialiasing; controls drop to 13px. Every stack goes through `--sans` / `--mono`; Kit and the toast fall back to the system stacks on pages without them.

Why this pair: the hub is read for hours at 11 to 14px, full of paths, ids, counts and logs, where I, l and 1 or 0 and O get confused. Atkinson Hyperlegible (Braille Institute) is drawn for exactly that: a serifed I, a tailed l, a slashed 0, open apertures, and a `tnum` set. Sans and mono are one family, so they sit together without tuning, and it is calmer than it is quirky at UI sizes. Considered and passed over: Red Hat Text + Red Hat Mono (handsome, but I and l are the same stroke) and Fira Sans + Fira Code (clear, but wide at 13px and a static family, so more files). Geist and Inter are on the overused list.

The xterm terminal keeps the system mono (`ui-monospace`, SFMono-Regular, Menlo): Atkinson Mono has no box-drawing or block glyphs, and TUIs need them in one width.

### Hierarchy

- **Hero** (700, `clamp(20px, 2.4vw, 28px)`, 1.2, -0.02em, max 30ch, `text-wrap: balance`): the Overview headline only.
- **Metric** (700, 22px, tabular numbers): stat cards.
- **Card title** (600, 16px): settings cards (`.hif-form-title`). Setup step titles use 15px/600.
- **Section title** (600, 14px): Overview cards, Kit card titles, `.ide-head` at 13px/600.
- **Body** (400, 14px/1.5; prose capped at 70ch).
- **Control** (500, 13px): buttons, tabs, inputs, menus.
- **Small** (400, 12 to 12.5px): hints, field labels, status messages, tooltips.
- **Eyebrow** (600, 11px, 0.06em, uppercase, muted): rail group names, pane titles, Kit group titles. The sidebar heading is an 11px mono eyebrow at 0.1em.
- **Mono** (12 to 12.5px): file tree, token counts, paths, prompts. The terminal uses the system mono (see above).

Numbers that change or line up (counts, clocks, costs, step numbers) use `font-variant-numeric: tabular-nums`.

## Layout

The page is a 56px top bar over a `.workspace` flex row: left **rail** (200px, `--panel`, border right), **main** (fluid, 16px padding, scrolls), right **sidebar** (Explorer, 280px, min 220px, 14px padding, sections are remembered `<details>`). Both sidebars fold from top-bar icon buttons (`aria-expanded`, state kept in `localStorage`). The terminal dock is fixed to the bottom and pads the workspace by its height.

Spacing steps in use: 2, 4, 6, 8, 10, 12, 16, 20, 24px. Gaps inside rows are 6 to 8px, between cards 12 to 16px, card padding 16 to 20px.

| Width | What changes |
|---|---|
| 390 (phone) | Everything in the 768 row, plus: Kit pipeline and stepper go one column (≤560), the setup stepper hides step names and keeps 28px marks (container ≤620), terminal tabs cap at 160px, tables become stacked rows (≤640). |
| ≤768 | Top bar stacks. The rail becomes a wrapping row of tabs across the top (group names hidden). The Explorer becomes a drawer: fixed right, `min(320px, 88vw)`, z 60, opened by its top-bar button, closed by the button, Escape (focus returns to the button) or a click outside; it always starts closed. Main padding 12px. |
| ≤900 | Overview flow and app grids drop to two or one column; Explorer IDE grid stacks. |
| 1280 | Library split is three columns (list 280, reader, provenance 260) from 1280 up, two below. |
| 1440 | No rule of its own. Settings caps at 1320px and flows cards into 360px columns (`columns: 360px`), so the count follows the space left between the two sidebars. |

Containers, not the viewport, size the remote cards and the setup wizard (`container-type: inline-size`): fields go two to a row at 460 to 560px of card width, never three.

## Elevation & Depth

Mostly flat. Depth comes from tone (`--card` on `--bg`) and hairlines. One shadow token exists, `--shadow-sm` (dark `0 1px 2px 0 rgb(0 0 0 / .3)`, light `0 1px 2px 0 rgb(0 0 0 / .05)`), used on cards, inputs and segmented tabs.

**Shadow Vocabulary** (literal values in the CSS; only floating layers get them):
- Info tooltip (z 30): `0 10px 28px rgb(0 0 0 / .18)`.
- Terminal menu (z 40): `0 12px 32px rgba(0,0,0,.35)`.
- Terminal dock (z 50): `0 -8px 24px rgba(0,0,0,.25)`.
- Explorer drawer (z 60): `-12px 0 32px rgb(0 0 0 / .25)`.
- Toast (z 1000): `0 4px 16px rgba(0,0,0,.3)`.

**The Float Earns Shadow Rule.** If it does not sit over other content, it gets `--shadow-sm` or nothing.

**Motion.** Transitions are 0.14 to 0.2s on colour, opacity and box-shadow. Loops (thinking dots, spinners, running pulses) stop or slow under `prefers-reduced-motion`, which also turns transitions off globally.

## Shapes

`--radius` is 8px. Controls use `calc(var(--radius) - 2px)` (6px), cards `calc(var(--radius) + 4px)` (12px), rows, steps and popovers 8px, code chips and kbd 4px. Pills (999px) are for badges, session and instance chips, map chips and the toast; dots and step marks are circles. Borders are 1px; a dashed border means empty (Kit empty state) or skipped (setup step).

## Components

Icons come from `Kit.icon(name)`: 24×24 line icons, `currentColor`, stroke 2, drawn at 14 to 16px, always `aria-hidden`. Buttons come from `Kit.button(action, subject, onclick)`: the label is from the fixed `Kit.ACTIONS` vocabulary (Launch, Stop, Save, Test, Copy command…), the icon goes after the text, and `subject` adds an `aria-label` such as "Launch Floorplan" where many buttons share a word.

### Buttons

Quiet and compact. `button.btn`: 32px high, 0 12px, 13px/500, 6px radius, 6px icon gap.
- **Primary** (`.btn`): `--primary` fill, `--primary-fg` text; hover drops opacity to .9.
- **Secondary** (`.btn.secondary`, the Kit default): transparent, `--input` border; hover fills `--secondary`.
- **Icon** (`.btn.icon`): 32×32, 16px icon, `aria-label` and `title` required.
- **Disabled:** opacity .5, no pointer events.
- **Focus:** the shared ring, `0 0 0 2px var(--background), 0 0 0 4px var(--ring)`.
Kit's `.k-btn` matches these sizes and grows to 44px on coarse pointers.

### Inputs and fields

Every input, select and textarea: 36px high (textarea min 64px), 0 12px, 13px, `--input` border, 6px radius, transparent fill, `--shadow-sm`, muted placeholder. Selects use their own chevron (`--chevron`, per theme). Focus uses the shared ring. Labels sit above (12 to 13px), tied by `for`/`id` (`field()`, `labelFor()`). In the setup wizard an invalid field gets `aria-invalid="true"`, an `--err` border and an error line under it wired by `aria-describedby`; on submit the first bad field takes focus.

### Cards

`.harness-input-form` is the settings card: `--card`, 1px `--border`, 12px radius, 20px padding, `--shadow-sm`, max 520px (full width inside the settings columns). `cardHead()` builds its top: the title (16px/600) on the left, an ⓘ info button (32×32, muted, accent on hover and when open) at the top right, then a one-line muted summary (13px/1.45). The ⓘ opens a 320px tooltip (`role="tooltip"`, `aria-describedby`) on hover, keyboard focus or tap; Escape and blur close it. Other cards (`.ov-card`, `.ide-card`, `.k-card`) share the border, radius and fill.

### Status lines

`say(node, text, kind)` is the one way to report a result. Kinds: **ok** (green check), **info** (blue info), **busy** (muted text, no icon; text ends in "…"), **warn** and **err** (icon plus a tinted box: 8px 10px padding, 8px radius, 10%/9% fill, 35% border). A leading ✓ or ✗ in the text becomes the ok or err kind. Containers that `say()` writes to carry `aria-live="polite"`. Empty lines collapse.

### Left rail

Tabs are 32px rows (icon, label), 13px/500, muted. Hover fills `--secondary`. Active: accent 14% tint, `--fg` text, accent icon, 2px inset accent bar on the left. Groups are `<details>` with eyebrow summaries and ▾/▸ marks; Settings sits at the bottom.

### Explorer (right sidebar)

`--panel`, sections as `<details>` with a rotating caret and an inset ring on focus. Holds the work folder picker (accent border and 3px accent halo on focus), file tree (mono 12.5px) and token counts. Drawer behaviour on phones is in Layout.

### Setup stepper (Remotes)

`web/remotesetup.js`, inline in the card. Seven marks (30px circles) joined by a hairline that turns green after done steps. States: **active** (accent fill, `--bg` number, bold name, `aria-current="step"`), **done** (green border and icon), **skipped** (dashed border), **disabled**. Below it, one step at a time: 15px title (takes focus on step change), muted lead, fields, and an action row split left/right over a hairline. A count line ("Step 3 of 7: Connect the store") is `aria-live`, and Close sits beside it.

### Terminal menu and dock

The menu drops from its button: 244 to 320px, 6px padding, 8px radius, `--card`, the menu shadow. Items are 36px+ two-line rows (13px/600 title, 11.5px hint), `--secondary` on hover and focus. The dock has 28px tabs (active: accent border and 10% tint; ended: struck-through label), a 6px resize grip that tints accent on hover/focus, and 28px tool buttons.

### Toasts

`Kit.toast(text, isError)`: one pill at a time, bottom right (20px in), max 420px, 13px, inverted colours (`--fg` fill, `--bg` text), check or stop icon, `role="status"` with `aria-live="polite"`. 2s for success, 4s for errors (`--err` fill, `--bg` text, so it follows the theme). Fades and lifts 8px in .15s; no motion under reduced motion.

### Badges, chips and dots

Badges: pill, 1px border, 12px/600 (Kit: 20px high, 11px, status-tinted border). Chips: 28 to 30px, pill or 8px radius, pressed chips invert. Dots: 8px circles in a status colour, always next to a word.

## Do's and Don'ts

### Do:
- **Do** use the semantic tokens (`--fg`, `--muted`, `--border`, `--accent`, `--ok`, `--warn`, `--err`) so both themes work; check new colours in light and dark.
- **Do** build buttons with `Kit.button()` and labels from `Kit.ACTIONS`, icon after the text, `aria-label` with the subject when labels repeat.
- **Do** give every card a `cardHead()`: title, one-line summary, the rest behind ⓘ.
- **Do** report results with `say()`: ✓ for done, ✗ for failed, "…" for in progress, inside an `aria-live="polite"` node.
- **Do** write errors that say what happened and how to fix it ("Could not reach the store: check the address, and that it is deployed and running."), as `plainError()` does.
- **Do** keep the shared focus ring on anything you can tab to; `aria-label` on icon-only buttons; `aria-expanded` on toggles.
- **Do** keep 32px controls on desktop and 44px on coarse pointers (as `.k-*` does).
- **Do** use tabular numbers for counts, clocks and costs.

### Don't:
- **Don't** use colour as the only signal; pair it with an icon or a word.
- **Don't** use the accent for decoration or fill large areas with it.
- **Don't** add shadows to things that do not float; cards get `--shadow-sm` at most.
- **Don't** put long explanations in a card body; move them behind ⓘ.
- **Don't** remove an outline without the ring replacing it.
- **Don't** write "..." (use "…") or vague errors ("Invalid input", "Something went wrong").

## Known gaps

What the code does today that this system does not yet cover or that breaks its own rules:
1. **44px targets only in Kit.** The shell's `.btn`, rail tabs and ⓘ (32px), terminal tabs (28px) and instance chips (26px) have no coarse-pointer override.
2. **Three focus styles:** the two-ring box-shadow on native controls, a 2px accent outline in Kit, the ⓘ, the stepper and the terminal, and an inset ring on `<details>` summaries.
3. **Primary hover lowers contrast** (opacity .9) instead of raising it.
4. **Drawer focus:** opening the Explorer drawer does not move focus into it (Escape does return focus).
5. **Two input looks:** older `.field` and `.hif-*` inputs use `--border`, 8px padding and a `--bg` fill; the global input rule uses `--input` on transparent.
6. **One shadow token.** Floating-layer shadows are literals, and tooltip, menu and drawer use different ones.
7. Breakpoints are spread across 560, 600, 640, 720, 760, 768, 900, 1100 and 1280 with no shared scale.
