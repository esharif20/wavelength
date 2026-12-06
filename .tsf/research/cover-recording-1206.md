# The owner's Cover screen recording (2026-12-06, about 17:26–17:28Z, live 3b2d0a7)

This is an 80 s recording at 2560×1440, on the owner's own account. The frames stay local, and none of the owner's text appears here. Times are seconds into the recording.

## What the frames show

1. **Accidental holds (0–12 s, 38–50 s).**
   - The owner meant to drag the knob, but the press-and-hold opened the vector fan. They said: "you naturally hold down… pressing it without meaning to".
   - The fan opened twice mid-drag. At about 6 s it showed an emphasis axis with an orange chip. At about 41 s it showed specificity.
2. **Drag selects page text (8–26 s).**
   - Dragging the knob upward created a native browser text selection over the header lines (date, recipient, subject).
   - The blue selection stayed on screen for about 15 s, and may have been taken as an emphasis box.
3. **Floating labels.**
   - Parked vector labels ("confidence: assured", "emphasis: … from the ad") float in empty space far from the knob, joined by long dotted leaders.
   - At 13 s the label sits on top of the body text and masks words in line 1.
4. **The knob guide line.** A red vertical rule runs through the whole letter at 30–36 s and 62 s, crossing every line of text.
5. **Off-screen fan.** At 26 s the knob is low on the page and the fan is cut off by the bottom of the viewport. Nothing scrolls the knob into view.
6. **A wall of text.**
   - Paragraph 1 is about 200 words.
   - Paragraph 2 repeats paragraph 1's claims.
   - There are seam glitches where a regeneration joined.
7. **The end (63–79 s, Focus mode).**
   - The knob was dragged back to the first line.
   - Every hold then showed an empty dashed arc labelled **"No options yet"**.
   - Dragging forward wrote nothing for about 15 s; the letter stayed at 14 words.
8. **No sense of what drives the text.** The owner said: "you still don't have the IDE thing where you highlight things and see they're contributing to what's generated".
   - Sentences carry tints and the rail has meters.
   - But nothing shows, *while text is generated*, which box or vector each new sentence answers to.

## Correction after the advisor (17:28:05–17:28:35)
- The end stall is **not** the guard. After the drag-back the web sent **no `/stream` at all**, only axes, links, realize, check, warm and lookahead 429s. It's a client state bug: dragging forward from a drag-back point with no cached future and lookahead refused never asks to write.
- The 429 is `cap`. No `cover fast rate-limited` warning was logged, so the owner's day share at `pre` priority was spent. Live writes still worked.
- Lookahead re-fires every 1–2 s, often in pairs, with no backoff after a cap refusal.
- Upstream vectors use a **double** press, then hold (100 + 400 ms; parity §4). Our cover-feel-1206 C made a single hold open them, which is the accidental opening.

## Server logs for the same minutes (tailor)

- **All lookahead calls failed.** Every `/cover/lookahead` call from 17:26 to 17:28 returned **429** (36 of 147 today), at `pre` priority. This is `parity.Unavailable("cap"|"rate_limited")`.
  - That gives no dims, so the fan shows "No options yet", and no phrases, so there are no automatic boxes.
  - The catalogue dims need no call, yet the fan still came up empty.
- **The repeat guard trimmed most of each continuation.** Steered continuations hit the letter-wide repeat guard `{"repeat": 8}`, `{"repeat": 7}`, `{"repeat": 6}`. The model keeps restating the letter, so the guard cut most of each pass.
  - The short calls (about 2 KB in, 57–104 bytes out) are a separate small call, not trimmed continuations.
  - It also explains the repeated paragraph: the near-repeats that got through.
