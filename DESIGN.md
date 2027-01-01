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

<!-- impeccable:design-map -->
Name: DevEx Harness hub
Colors: primary: night-accent hsl(217.2 91.2% 63.5%); neutral: night-bg hsl(240 10% 3.9%); status: night-ok hsl(142 71% 45%); primary: day-accent hsl(221.2 83.2% 50%) (+16 more in the sidecar)
Fonts: Atkinson Hyperlegible Next (hero, metric, card-title, section-title, body, control, small, eyebrow); Atkinson Hyperlegible Mono (mono)
Type sizes: hero clamp(20px, 2.4vw, 28px), metric 22px, card-title 16px, section-title 14px, body 14px, control 13px, small 12px, eyebrow 11px, mono 12.5px
Spacing: 2xs 2px, xs 4px, sm 8px, md 12px, lg 16px, xl 20px, 2xl 24px
Radius: xs 4px, sm 6px, md 8px, lg 12px, pill 999px
North Star: "The Quiet Workbench"
Rules:
- The 4.5 Floor Rule. `--muted`, `--accent` and the status colours are set so text in them reads at 4.5:1 or better on `--bg`, `--card` and `--secondary`, and on their own 10 to 16% tints, in both themes.
- The Icon Carries It Rule. A status is never colour alone: `say()` puts an icon (check, info, warning, stop) in front of the text and colours only the icon; the text stays `--fg`.
- The One Accent Rule. Blue means "selected or current".
- The Float Earns Shadow Rule. If it does not sit over other content, it gets `--shadow-sm` or nothing.
Don't:
- Don't use colour as the only signal; pair it with an icon or a word.
- Don't use the accent for decoration or fill large areas with it.
- Don't add shadows to things that do not float; cards get `--shadow-sm` at most.
- Don't put long explanations in a card body; move them behind ⓘ.
- Don't remove an outline without the ring replacing it.
- Don't write "..." (use "…") or vague errors ("Invalid input", "Something went wrong").
Do:
- Do use the semantic tokens (`--fg`, `--muted`, `--border`, `--accent`, `--ok`, `--warn`, `--err`) so both themes work; check new colours in light and dark.
- Do build buttons with `Kit.button()` and labels from `Kit.ACTIONS`, icon after the text, `aria-label` with the subject when labels repeat.
- Do give every card a `cardHead()`: title, one-line summary, the rest behind ⓘ.
- Do report results with `say()`: ✓ for done, ✗ for failed, "…" for in progress, inside an `aria-live="polite"` node.
- (+4 more)
Components (16): Buttons, Inputs and fields, Cards, Status lines, Left rail, Explorer (right sidebar), Setup stepper (Remotes), Toasts, Primary Button, Secondary Button, Input Field, Settings Card, Status Line (warn), Rail Tab, Badge, Toast
Map: web/shell.css
Map: web/fonts/
Map: internal/uikit/kit.css
Map: internal/uikit/icons.js
Map: web/shell.js
Map: web/remotesetup.js
Map: ARCHITECTURE.md
Map: site/assets/fonts/
Full: .impeccable/design-full.md (read a section when you need its detail)
