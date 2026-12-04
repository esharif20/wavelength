# Tailor v3: see the CV change live (owner, 2026-12-04 18:30Z)
Owner, on Tailor: "text looks too close together; I don't really know what's happening or how it's tailoring; not very clear; shouldn't we see the changes in real time? A lot of empty layout."
Note: the owner's shots came from a stale tab (pre tailor-v2). Read tailor-v2 as built first (TailorEditor.tsx, lib/tailorv2.ts, .tsf/review/tailor-v2/ shots), then fix what still applies:
- **The CV is the stage.** The paper preview is the main surface: an HTML render of the CV, not a PDF that needs Render. Changed bullets swap **instantly** on the paper as you steer, with the changed words highlighted, so cause and effect are in one place (.tsf/research/spaceship-gap.md item 1). The PDF is for export only.
- **The control list sits beside the paper,** not instead of it. Each row is aligned with its bullet on the paper; hovering a row highlights the bullet and vice versa.
- **One line says what is happening:** "Leaning 4 bullets toward this job · 2 accepted · match 50 → 54". No "Step 3 of 5", "version 1 of 3" or "Show the maths" on the surface (fold them).
- **Spacing:** use the scaffold (.kv, .steps, .expand, 13 px+ body, line-height ≥1.5, row gaps ≥12 px). No empty half-screens: the layout fits the content at 1512 and 2560.
- **Live progress** while ladders build.
- Same rules: no model on drag, 60 FPS at 6x (fps.js on a prod build), fictional data only, Gemini ladder default, TAILOR_FAST still off.
Files: web/src/components/jobs/TailorEditor.tsx, web/src/lib/tailorv2.ts, the CV paper/preview components, and their tests.
Verify: make test-web; sample shots at 1512 and 2560 under .tsf/review/tailor-v3/; fps.js. Commit on lane/jobs; end with `lane jobs ready <sha>: ready.sh PASS`.

## Sound (owner 19:20Z: "the sound effects… we're still not using them when we need to")
Every interaction you add or touch plays a sound through the existing engine (cue() in web/src/lib/sound/engine.ts and sounds.ts; useSteerSound in jobs). Covered: drag tick and release, lock and unlock, accept and reject, a variant flip, an evidence swap, a claim flagged and cleared, a rewrite landing, and a limit reached. All gated by the header toggle, nothing on page load, at most one sound per 60 ms. Add a test that each of these handlers calls cue(). If a needed sound doesn't exist, add it to sounds.ts by synthesis, with no new audio files.
