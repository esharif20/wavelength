# Type and text consistency pass (owner, 2026-12-04 18:40Z)
The owner showed the Steer radar's spoke label: "EXPERIENCE SUPPORTING SOFTWARE DEPLOYM…". It is uppercase, letter-spaced, wrapped onto two lines and still truncated. "Small things like this: how text is formatted and presented isn't consistent or good UI."

## 1. Audit first (write .tsf/review/type-pass.md)
In sample mode at 1512 and 2560, light and dark, walk Jobs (Steer, Why it fits, Job overview, Live dock), Search, Queue and Profile. List every text style in use: font, size, weight, case, tracking and truncation. Flag:
- truncation with an ellipsis on meaningful text;
- uppercase on anything longer than 3 words;
- more than one style for the same role (label, meta, body, data, title);
- body under 13 px or line-height under 1.45;
- text under 4.5:1 contrast;
- labels that wrap and also truncate.

## 2. Fix with one set of rules (put them in index.css next to the .t-* classes; extend the scaffold, no one-off styles)
- **Roles:** title, eyebrow (uppercase only up to 3 words), label, body, meta, data (mono, tabular). Every text node uses one role.
- **Short labels are derived, not cut.**
  - Spoke, chip and axis labels are at most 3 words, taken from the source text by the same rule as C3's axis labels (reuse it: services/tailor and web lib; find it).
  - The full text sits in a tooltip / accessible name.
  - Sentence case, never truncated mid-word.
  - Do not hand-write label lists.
- **Ellipsis** only on user content in fixed rows (titles in lists), never on labels or buttons.
- **Consistent spacing:** use the scaffold's spacing tokens, so labels sit on a common baseline grid.

## Constraints
- Files: web/src/components/jobs/** EXCEPT TailorEditor.tsx (lane jobs), web/src/components/cover/** (lane cover), web/src/components/shell/**, web/src/components/search*, the Profile/Queue views, web/src/index.css (type roles section only; other lanes append their component rules at the end of the file), plus the label-shortening util and their tests.
- Merge main often; index.css is shared.
- Verify: make test-web; before/after shots in .tsf/review/type-pass/; fps.js (.tsf/review/fps.js, prod build) holds p95 ≤ 17.5 ms.
- Commit on lane/ui and end with `lane ui ready <sha>: ready.sh PASS`.

## Sound (owner 19:20Z: "the sound effects… we're still not using them when we need to")
Every interaction you add or touch plays a sound through the existing engine (cue() in web/src/lib/sound/engine.ts and sounds.ts; useSteerSound in jobs). Covered: drag tick and release, lock and unlock, accept and reject, a variant flip, an evidence swap, a claim flagged and cleared, a rewrite landing, and a limit reached. All gated by the header toggle, nothing on page load, at most one sound per 60 ms. Add a test that each of these handlers calls cue(). If a needed sound doesn't exist, add it to sounds.ts by synthesis, with no new audio files.
