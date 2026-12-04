# Cover note steering: why first-time users cannot steer (read-only investigation)

Sources: `web/src/components/cover/SpaceshipWriter.tsx`, `lib/spaceship/{writer,hold,drag,futureknobs,pointer,statusline}.ts`. Sample mode (`?jobs=sample`) works with no network
and no model: it plays a canned 61-word letter (banner "SAMPLE NOTE, NO MODEL"; "14 of 16 left today" is sample data). Screenshots, 1512x982, sample data only, in `.tsf/research/cover-steering/`:
02 first words arriving (knob = the small ⊙ at the end of the text), 03 letter done, 05 future knobs fan (warmth / technical / length arc), 07 V endings, 08 focus.
The cap-spent state was NOT reproducible in sample mode; it is read from code (below).

## Steering actions

| Action | How found | Gesture | Feedback | Problem |
|---|---|---|---|---|
| Read/scrub back and forth | Knob pulses twice, once per browser (`nudgeOnce`, localStorage), only after autoplay ends untouched. Otherwise only the aria-label | Drag the 14px knob (`.sp-main`) along the text; arrows move a word, Home/End | Text past the knob hides/shows word by word; ticks sound | Knob is a 14px dot with no label; the pulse is shown once ever |
| Rewrite from here | Aria-label only | Drag back, rest ~100 ms (DWELL_MS); the text ahead is discarded and written again | Stream restarts at the knob | Destructive and invisible: dragging back to look also deletes the rest |
| Pull forward (steer by vector) | None (nothing says the page past the knob is pressable) | Mouse/pen only: press on empty page past the knob; knob closes 2.5x the gap per second (3-40 words/s), a vector line with ticks every 5 words | Crosshair, tether and tick vector, brackets on the last word | No touch support (pointer.ts: `pointerType === "touch"` is ignored); no affordance; the owner's "vector stuff" |
| Future knobs (the dials) | Aria-label only; the +warmth/+technical/+length tray buttons add knobs a different way | Double click, then press the second click and hold still ~500 ms (100 ms delay + 400 ms sweep; second press within 400 ms and 8 px); then drag along the fan arc (warmth / technical / length) | Ring fills, fan with ruler opens (shot 05), text ahead pre-writes at snapped stops | Hardest gesture in the app: timing + stillness + tolerance. A slow double click or a 5 px wobble silently cancels. Fan opens below the knob and flips by viewport |
| Delete future knobs | Aria-label of the knob ("double click to delete") | Quick double click on the main knob (detaches all) or on a future knob | Knobs vanish | Same double click that begins a hold: easy to detach by accident |
| Add knob from tray | Visible: "+warmth +technical +length" | Click | A future knob appears (`addKnob`) | Tiny text at the foot of the card, below the fold when facts show; no hint what it does; faint (shot 05 shows it fading) |
| Other endings | Aria-label only | Hold still 500 ms on the knob, or press `v` with the knob focused | `.sp-scrub` list "asking for endings…", then 4 variants, "← → to pick, Enter to take, Esc to keep" | Needs focus on the knob for V (Tab to a 14px dot); returns nothing if still generating; hold-still collides with "rest to rewrite" |
| Tone/base dials | Right rail "Dials" radar + stretch slider; the Tone spokes (CoverHandoff) | Drag spokes | `invalidate()`: everything past the knob rewritten | Lives in another panel; not linked visually to the letter |
| Focus mode | Visible primary "Focus" button | Click; Esc leaves | Full-screen dark popover | Only visible action; it hides nothing about steering, adds no hints |
| Sound | "♪ on" in the tray | Click | | Fine |
| Fact-check reading | Hover a sentence (FocusRail "Point at one"); green boxes = backed | Hover | Rail meters | Passive; unrelated to steering but competes for attention |
| Export / Own model | Visible ghost buttons | Click | Menus | Fine |

## Top 5 reasons a first-time user cannot steer

1. Nothing visible says the letter is steerable. Every gesture lives in one 14px knob's aria-label; the single pulse is stored in localStorage and may already be spent.
2. The main steering gesture (future knobs) is double click + still hold + drag: ~500 ms of timed stillness, cancelled silently by a 4-8 px wobble. Nothing teaches it and nothing says why it failed.
3. The vector pull (press past the knob) has no affordance and works only for mouse/pen; touch and trackpad-tap users never get it.
4. Gestures overload one object: drag scrubs, rest rewrites, still-hold opens endings, double-click detaches, double-hold spawns dials. A drag back to look destroys text.
5. The tray (+warmth/+technical/+length, status, "?") is tiny and faint, and the readings (words, "14 of 16 left today") compete with it. "+warmth" adds a knob but never explains that you then drag it.

## Empty / cap-spent state (code path)

- `SpaceshipWriter` mounts with `initial` (cached draft) or not. Cached: no autoplay, no `start()`, text shown at once, knob at the end; header and sign-off use `initialLetter`. Not cached: `autoplay` + `w.start()` on a 0-ms timer; the model streams while the knob walks.
- Cap spent: `write()` throws an `ApiRequestError` 429 `budget_exhausted`/`budget`; `isCap` marks it `final` so the writer stops retrying. `setError(msg)` then renders in `.sp-aside`, below the card: `capLine()` returns "Daily limit reached" (or "Monthly limit reached") plus a `?` Help that explains reset at 00:00 UTC and "Own model still works".
- Result: the card shows header, "Dear Hiring Manager,", a lone ⊙ knob, then "Kind regards," (empty `.sp-text`, `empty` true, Export disabled), and the cap line is a small red `t-meta` line outside and under the card. It reads as a bug, and the only way forward (Own model) is not mentioned in the visible line.
- Also: `data-testid="cover-header"` draft frame shows when only `draftFrame` exists.

## Redesign proposal: "the letter is a dial pad"

One idea: steering is dragging a visible handle, with live rewrite, no hidden timing.

1. Margin handles on the letter (always visible, 28px hit targets, no text). Right margin, aligned to each paragraph: a vertical thumb (length) and, when hovering the paragraph, a small 2-axis pad (x warmth, y technical). Drag = the paragraph re-streams live, ghost diff preview (word diff already exists, `worddiff.ts`) while dragging, commit on release, Esc/undo to revert. This replaces double-click-hold and the fan; the fan arc becomes the pad's drag trail.
2. Preview on hover: hovering a handle for 200 ms shows the already pre-written stops (the `prewrite` cache) as faint ghost text under the paragraph; pressing is not required to see what the knob will do. Pre-writing already runs on drag; start it on hover.
3. Make the knob a clear playhead: 22px, with a visible bar line across the letter and two hairline arrows. Dragging it only reads (scrub); it never deletes. "Rewrite from here" becomes an explicit button on the playhead (a small "write on" chip appears when the knob is behind the end) instead of an implicit rest.
4. Keep the pull vector but make it discoverable: while hovering the empty page beyond the knob, show the ghost vector and tick line (already drawn); also accept touch.
5. Endings: a "↻" chip on the sentence under the pointer (hover), click opens the 4 variants as an inline list; V stays as an accelerator for the keyboard (global while the writer is focused, not only on the knob).
6. Tray: replace the +dial text with three icons-with-labels on a bar that is always at full opacity and sticks to the card bottom; first use shows one 2-second Spaceship-style ghost animation (a thumb moving and the words changing), replayed from a "?" at any time. Drop the localStorage once-only nudge in favor of the ghost animation until the first successful steer.
7. Keep Focus; make the handles larger there. Keep sound.

## Better empty / limit state

- Never draw the letter shell empty. With no text and no stream: replace the body with a single quiet card, centred in the page, the ⊙ drawn as a faded ghost line and one action row: for cap, "Daily limit reached · back at 00:00 UTC (in 6 h)" with two buttons, "Use own model" and "Write it myself" (opens the cached or paste editor). The countdown is live, no paragraph of help text. The Export menu stays disabled; header/sign-off dim.
- Put the limit message where the letter is, not under the card: same red-neutral line inside the page area, and the "calls left" figure in the tray turns into "0 left" instead of vanishing.
- If a cached draft exists, show it with a small "Cached" mark and the same limit line; knobs are disabled (visibly greyed) rather than silently doing nothing, and a tap on a greyed handle shakes it once and shows the limit line.
- While waiting for the first token (not cached, not capped): skeleton lines pulsing in the text area, knob parked at the start, rather than a blank page.

## Quick wins (no redesign)

- Make the nudge repeat until the first successful steer; add a persistent 4-icon legend in the tray (drag = read, hold+drag = dials, V = endings).
- Raise the hold-to-open tolerance (STILL_TOLERANCE_PX 4 to ~10, secondPressWithin 400 to ~600) and show a cancel reason ("hold still").
- Move the cap line into the page and mention "Own model".
