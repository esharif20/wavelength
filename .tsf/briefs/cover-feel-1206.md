# Cover: centred, written live from the knob, real vectors on hold (owner, 2026-12-06 ~10:00Z)

The owner tried Cover on their own account (release 2 + f41ea32). They said:

1. **"Layout is so weird. It should be centred."**
   - The letter column sits at the far left of a wide panel, with a big empty area on the right.
   - The rail, the text and the pins should form one centred stage, as upstream's page is centred.
2. **"Should it be fully prewritten? Then the real-time thing's not worth it. Use the prewritten [text to keep] cost down, but to a user it shouldn't seem like that."**
   - Today the whole letter appears at once, so the knob feels like an afterthought.
3. **"It's saying the same [thing]."**
   - A saved letter shows a literal `Version 1` line as its first body line.
   - It also repeats its first sentence word for word ("I developed X… I developed X…").
4. **"It's not using the vector stuff like the Spaceship guy."**
   - Holding near the knob opened the OLD CV-material spokes fan: an empty dashed arc with "Finding spokes…", stuck.
   - It did not open upstream's dimension fan (vectors).

## Build (lane cfeel, one Opus builder)

**A. Centre the stage.**
- The letter column is centred in the Cover panel at every width ≥1024 px.
- The left rail and the right pin gutter sit symmetrically around it.
- Header and toolbar rows align to the same column.
- Keep 390 px working.

**B. Written live from the knob (prewritten, but revealed in real time).**
- On open, a stored or prewritten letter body is not dumped. The knob starts at the start of the body and writes the cached text on at stream speed (upstream sim pace, about 40–60 words/s), with the word-tick sound.
- Dragging forward reveals cached text instantly. Dragging back rewinds. Letting go after a steer regenerates from the knob as now.
- No model call for the reveal; the cost stays at the prewrite.
- Header lines (address, date, greeting) show at once; only the body writes on.
- "Write note" streams as now.
- A returning user who already saw this letter today sees it at once, with the knob at the end. Store a seen flag per letter.

**C. Hold opens the vector fan.**
- A press-hold near the knob opens upstream's dimension fan (lookahead dims: job axes first, then catalogue) with the pole arc, direction and strength, and the parked vector. This is the same path as the double press-hold today.
- Retire the CV-material spokes fan from the hold gesture and remove its "Finding spokes…" path.
- If any spoke feature stays, it must be reachable another way and never hang. Any pending fan times out within 3 s to the last dims or a clear "No options yet".

**D. Clean saved letters.**
- Find why a body line `Version 1` reached the owner's letter. Suspects:
  - the new versions strip leaking its label into the text;
  - an old draft that bypassed `letter.unlabel` / `is_meta` on the serve path;
  - the `alts` "Version N of M" label.
- Fix the cause.
- On serve and on save, strip meta lines and drop an exact or near-exact repeated sentence (the same sentence twice in a row, or within a paragraph).
- The draft guard also refuses a draft that repeats a sentence.
- Failing tests first, with fictional text.

## Verify
- `make test-py test-web`.
- Sample-mode shots at 1512 px and 390 px under `.tsf/review/cover-feel/`: centred stage, body writing on (3 frames), hold showing the dimension fan.
- Parity replay and cost tally still pass.
- A 6x-CPU scrub with p95 ≤16.7 ms.

Never use the owner's screenshots, CV text or personal details in fixtures, shots or commits.
