# Cover feel 2 (owner, 2026-12-06 ~12:00Z, after 84268f5)

The owner's screenshot (never pass it on) shows these problems.

1. **"Why is it doing this?"**
   - Holding the knob opened the vector fan **over the letter**. The knob sat in the third body line because the write-on had just started.
   - The semicircle, rings and ruler covered the header, subject, greeting and body.
   - Several words were masked by blank blocks (the backdrop cut holes in the text).
   - The readout said `confidence: midway between modest and assured 100%`, which reads as a contradiction.
2. **"It doesn't do the highlighting of steering like Spaceship."** In the video:
   - phrases are shaded as boxes, with the key word underlined and thin lines to the knob;
   - steered output is visibly tied to its vector (pins level with the sentence).

   Ours shows boxes only after a double-click. A steered pass doesn't show which words changed, or which sentence carries which vector.
3. **"It starts writing straight away."** The write-on from 84268f5 autoplays on open. In Spaceship, **you** move the knob forward to write.

## Build (lane cfeel2, one Opus builder)

**A. The fan never covers the letter.**
- Open the vector fan in the free space **below the knob's line** (upstream's future floor).
- While a fan is open:
  - text past the knob (the future) is hidden;
  - the sign-off and the rows under the letter move down to make room, then return on close.
- Never mask words with backdrop blocks. Nothing above the knob's line changes or is covered.
- **Readout:**
  - show the chosen pole and strength in words, e.g. `confidence: assured · moderate`;
  - the centre of the arc reads `confidence: neutral` with no strength shown;
  - a percentage only appears beside a pole.
- **Tests:** a Playwright check that no fan element overlaps any letter line above the knob, with the knob mid-letter and at the end, at 1512 and 1280 px.

**B. Highlighting like Spaceship.**
- **Automatic attention:** when the knob rests and the cached lookahead phrases come back, shade them as boxes automatically, with the key word underlined and lines to the knob.
  - Use the prefetch that already happens, with no extra call.
  - Double-click still collapses or expands.
  - Boxes the user made stay stronger than automatic ones.
- **After a steered pass:**
  - words that changed against the unsteered text are underlined with the word-diff ghost (`worddiff.ts`), fading after about 4 s;
  - each realised vector tints its sentence softly, in that vector's colour, beside its margin pin.
- **Rule:** no React render per frame; use the CSS Highlight API, as the boxes do.

**C. The user writes, not autoplay.**
- On first open of a stored or prewritten letter:
  - the header shows;
  - the knob sits at the start of the body;
  - the body past the knob is hidden.
- **Dragging forward** writes on from the cache (no call) with ticks. **Dragging back** rewinds.
- A small `▶ Write` chip (and the Space key) plays it at stream speed. Pressing again pauses.
- **First-time hint:** the knob pulses gently with the line "Drag ⊙ forward to write", which disappears after the first drag or play.
- Letters already seen today still open complete, with the knob at the end.

## Verify
- `make test-py test-web`.
- `qa/cover-feel.mjs`, extended for A, B and C.
- Parity replay.
- Cost tally (no new calls).
- 6x-CPU scrub p95 ≤16.7 ms.
- Shots under `.tsf/review/cover-feel-2/`:
  - fan open with the knob mid-letter;
  - automatic boxes;
  - post-steer highlight;
  - first open with the hint.

Use fictional fixtures only.

## D. Emphasis by selection, in the letter and in the ad (owner follow-up)

The owner asked for this to be "very much similar to Spaceship".

**In the letter**
- Selecting words makes an emphasis box, as upstream does: a shaded box with the key word underlined and a line to the knob. The next text attends to it, sent as a lead in the KEY PHRASES block.
- The old "select to rewrite" becomes a small `Rewrite` chip that appears on the selection, so a selection no longer starts a rewrite by itself.
- A box can be dragged to move its key word, and a double-click on it deletes it, as upstream.

**In the job ad**
- Selecting a phrase in the job panel (the ad text or requirement rows) adds it as an emphasis box from the ad.
- It shows as a chip above the letter tagged "from the ad", with a line to the knob.
- It is sent as a lead with `source: "ad"`, which the server writes as "emphasise: <phrase>" in KEY PHRASES. Allow at most 5 leads in total.
- Server: accept `leads[].source` of "letter" or "ad" (Lead approves this small contract change). An ad lead's phrase need not appear in the letter. Redaction stays as it is.

**The rail shows what is activated**
- Hovering a box focuses the rail on it, as upstream does.
- Hovering a parked vector focuses the rail on that vector: each line's meter shows the realisation `p` of its sentences for that control. That `p` comes from the realize results you already have, so there is no new call.
- With nothing hovered, the rail shows the connection to the next sentence, as now.
- The meters animate as upstream's left rail does.

**Tests and shots**
- Vitest for the lead source and the rail-focus switching.
- Playwright: select in the letter gives a box; select in the ad gives a chip; hovering a vector changes the rail.
- Shots in `.tsf/review/cover-feel-2/`.
