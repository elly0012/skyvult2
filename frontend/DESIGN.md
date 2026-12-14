# Skyvult design rules

How Skyvult looks, moves, sounds and reads. Follow these for every new screen. The tokens live in
`src/styles.css` (`:root`) and `src/designx/designx.css`; use them instead of raw values.

## 1. Principles

1. **The game comes first.** On Play, the chart and Up / Down are always visible without scrolling, on every
   phone size and when the phone is held sideways. Everything else makes room for them.
2. **Colour means something.** Lime = up / yes / on / your action. Coral = down. Everything else is neutral
   navy and grey. Never use lime or coral just to decorate.
3. **Calm, then a moment of joy.** The interface is quiet while you decide; results, points and badges get the motion,
   sound and stickers.
4. **Honest about points.** Points are free, virtual and have no cash value. No screen, message or animation may suggest
   money, buying, cashing out, real prizes or odds. Tournaments are free and prizes are badges.
5. **Works for everyone.** Phones first, keyboard reachable, readable at 200% zoom, nothing hidden behind motion or sound.

## 2. Colour

| Token | Value | Use |
|---|---|---|
| `--bg` | `#10132a` | Page background (also the browser theme colour) |
| `--panel` | `#171b38` | Cards, tab bar, sheets: solid, no blur |
| `--panel-2` | `#1f2447` | Raised items inside a card, chat bubbles |
| `--text` | `#f8fafc` | Main text |
| `--muted` | `#a6abc6` | Secondary text, hints |
| `--faint` | `#737998` | Placeholders and disabled labels only (not for anything people must read) |
| `--surface` / `-2` / `-3` | white at 4 / 7 / 11% | Hover, pressed and selected fills |
| `--line` / `--line-2` | white at 9 / 16% | Borders, dividers |
| `--accent` = `--up` | `#c1f162` Electric Lime | Up, primary buttons (`.cta`), on switches, the music toggle, focus |
| `--down` | `#ff9b8a` | Down, losses, failed |
| warning | `#ffd27a` | Offline notice, "costs more" warnings |

- Text on lime or coral is always `#10132a`, never white.
- Up and Down buttons stay neutral until picked: the colour is the *result*, not a hint.
- The chart line is white; the rocket and the outcome carry the colour.

## 3. Type

- **Inter** (variable), 14px / 1.45 body; `font-variant-numeric: tabular-nums` (`.num`) for any number that changes.
- Headings 600 weight, letter-spacing −0.02em. Screen titles 22px. Card titles (`h3`) 14px / 500.
- `.small` is 12px: captions only, never body text or buttons.
- The live chart value is the largest text on screen (36px phone, larger on desktop).
- **Form fields are 16px or more on touch screens**, or iPhones zoom in while you type (enforced in `responsive.css`).
  Never fix zoom with `maximum-scale` or `user-scalable=no`: people must still be able to pinch-zoom.
- Copy: short, plain, second person ("You passed", "Pick in 9s"). Sentence case. No jargon like "trade", "bet", "odds" or "wager".

## 4. Shape and space

- Radii: `--r-lg` 20px (cards, big buttons), `--r-md` 14px, `--r-sm` 10px; pills are fully round.
- Spacing on a 4px grid: 6, 8, 10, 12, 16 most often. Screen padding 16px on phones.
- Cards: `glass panel` = solid `--panel` with a `--line` border. No backdrop blur (it costs frames on budget phones).
- One primary action per view (`.cta`, lime). Others are `.btn-ghost` or `.link`.

## 5. Layout

- Phone below 960px: top bar plus floating tab bar (Play, Chat, Ranks, Wallet, More). Desktop from 960px: sidebar.
- **Play on phones:** the chart gives up height (110 to 189px) so Up / Down always fit; the promo strip hides
  on short screens. **Held sideways:** chart on the left, stats and Up / Down on the right.
- **Chat on phones:** fills exactly the visible screen with the message box pinned above the tab bar; the tab bar steps
  aside while typing so the box sits above the keyboard.
- No horizontal page scroll at 360px. Sideways scrolling is allowed only inside strips made for it (promo cards, chips, the round log).
- Respect notches: `env(safe-area-inset-*)` on the top bar and tab bar.
- Tap targets at least 44px on touch screens (36px minimum for secondary controls such as sliders).

## 6. Motion

- Easing tokens from DesignX: `--ease-out-expo` for things arriving, `--ease-in-quart` (faster, ~0.25s) for things
  leaving, `--ease-out-snappy` for tabs and segmented pills, `--ease-standard` for colour and border fades.
  Never the plain `ease` keyword.
- Pressed: `transform: scale(0.97)` over 0.12s.
- Anything that follows live data (chart, rocket tilt, values) uses a critically damped follower (`smoothDamp`),
  frame-rate independent, and never React state per frame.
- **Reduced motion:** followers jump to the target, stickers show their still frame, the rocket holds a short steady
  flame. Nothing is only understandable through motion.
- Budget: 60 fps on a 4× slowed CPU at phone size. Measure before and after any new animation.

### The chart and the rocket
- White line, soft fill under it, faint grid. The Skyvult rocket rides the newest value with its porthole exactly on it.
- It tilts with the line (eased, at most ±49°), and the flame stretches with how fast the line is moving.
- Size: 24px phone, 27px desktop. It is decoration: `aria-hidden`, and the value is always readable as text.

## 7. Sound

- On by default, at gentle levels; a master volume plus separate sound effects, notifications, sticker sounds and music.
  Music (Night Glide) is independent of sound effects, 15% by default, with 1.5s fades, and dips under results.
- Audio starts only after a tap (browser rule), pauses when the app is in the background, and is never the only signal.

## 8. Illustrations and stickers

- Use the existing art (`src/assets.ts`, `Art`, the avatars, `/skyvult/` logo assets). Don't mix in other icon sets
  except Lucide for UI icons (1.75 to 2 stroke).
- Animated stickers pick a smaller version on slow connections and modest phones instead of going still.
- Flags: emoji where the system draws them, the SVG flags elsewhere (Windows).

## 9. Accessibility checklist (every screen)

- Every button and link has a visible label or `aria-label`; icon-only buttons need one.
- Focus is visible: lime border or ring. Never `outline: none` without a replacement.
- Colour is never the only signal: Up / Down also have arrows and words; statuses have text.
- Live changes that matter (results, errors, "code sent") use `role="status"` or `aria-live`.
- Forms: labels on every field, errors in words next to the field, correct `inputmode` / `autocomplete`.

## 10. Messages (email and SMS)

- Same voice and colours as the app: navy card, lime button, white text. Templates live in `src/notifications/templates.ts`.
- Every non-account message says why it was sent and how to stop it. Texts fit one SMS, are plain ASCII, have no links in
  announcements, and end with "Opt out in Profile".
- Never include passwords; codes and links say when they expire.

## 11. Before you ship a screen

- Look at it at 360, 390 and 412px wide, phone held sideways, 768px (tablet) and 1280px, in Chromium, Firefox and WebKit.
- Check that there are no console errors, no sideways page scroll, no clipped text and no field under 16px on touch.
- Use it with the keyboard only, and with reduced motion on.
- `npx vite build` passes and the e2e suites pass.
