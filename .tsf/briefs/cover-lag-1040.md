# Owner, 10:40Z on live a6556dc: "still lags when I hover over these things" (knob, Write on / Endings / Clear dials chips)
The earlier fix measured p95 16.8 ms at 6x CPU, but on a SAMPLE letter with no emphasis boxes. The owner's letter is long (~6 paragraphs), has 2–3 emphasis boxes (multi-line) and has the Requirement map on. Reproduce THAT: a fictional ~450-word letter, 3 boxes (one spanning a line break), the map shown, at 1512 px, on a prod build, at 1x AND 4x CPU. Trace hover over the knob, each chip, and boxed words. Find the long tasks (style recalc, layout, CSS Highlight registry updates, the box layer redrawing every box per pointer move, map links recomputing getClientRects, React re-renders). Fix the root cause: no per-move layout reads after writes, nothing redrawn unless it changed. Target p95 ≤16.7 ms at 4x CPU with 0 long tasks during a 5 s hover sweep.

Visual bugs in the same shots (describe only; the owner's text is not to be copied):
1. **While the fan is opening, "Finding spokes…" renders twice.** An orange filled label, clipped at both ends ("nding spoke"), overlaps a second plain line "Finding spokes…: ⇔" just below. Show one plain line only.
2. **Emphasis boxes are drawn as orange outlines broken at odd places.**
   - One starts mid-word: the box begins inside "detection", splitting it into "dete|ction".
   - There are bracket ticks at the corners.
   - A box spanning a line wrap draws as two disjoint rectangles with a gap.

   Boxes must snap to whole words, and wrapped boxes must read as one highlight: a soft fill per line, with no corner ticks.
3. **The crosshair** (a full-height vertical orange line plus a full-width horizontal line) shows during hover, not only while held. Show it only while the knob is actually held or dragged.
4. **The Endings popup is unclear.**
   - Today it shows "as is | 1 | 2 | 3 | 4", the text, the hint "← → to pick, Enter to take, Esc to keep", a disabled "Take" and "Keep".
   - Make it the 3–4 endings as a vertical list of the actual text, clickable and hover-previewed in place. Remove the "as is" tab, the numbered tabs and the disabled button. Esc closes it.
5. The chips row (Write on · Endings · Clear dials) under the knob overlaps the horizontal rule line. Give it room.

Files: web/src/components/cover/**, web/src/lib/spaceship/**, index.css (cover rules). make test-web. Commit on lane/cover2 and run ready.sh. Ready lines with before/after trace numbers and shots (sample letter only) under .tsf/review/cover-lag/.
