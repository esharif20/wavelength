# Tailor v2: see the CV move toward the job (owner, 2026-12-04)

Owner: "the CV tailoring bullet point needs a real fix… confusing to the user about what's going on… most useful and most visually understandable… make the vectors easy to see."

Read first: .tsf/research/tailor-ux.md and its shots in .tsf/research/tailor-ux/ (sample data).

## Build: one page, no jargon
- Show one **Match ring** at the top, "62 → 81": the fit before and with the accepted rewrites, scaled 0–100 and explained only behind "?". Replace every raw "+0.25" and "0.83 vs 0.69" with this scale.
- List **all bullets** in one place, not 4 of 8. Each row has:
  - a **PullBar** (the shared component) showing that bullet's pull toward the job, which moves live as you steer;
  - a word-diff of the rewrite;
  - Accept and Reject on the row.
- One **Me ↔ Job** slider steers. It has a visible label at both ends and a short tooltip.
- The spider becomes **requirement meters** beside the list: each job requirement shows its coverage before and after, and clicking one highlights the bullets that draw on it.
- **Refusals** show as ghost rows with a short reason ("claim not in your CV"), never as a silent snap-back.
- **Progress** is honest and live while the ladder builds: rows fill in as they arrive, with no blind wait on a disabled dial.
- Choices **persist** per job (server or localStorage), so closing the editor never loses them.
- Export stays as today.

## Shared PullBar
Build one `PullBar` component (signed, animated meter) and use it here and on the cover note's three dials. The cover note side is in cover-v3 C2: each dial is a signed meter, with a rule beside the sentences it will touch.

## Models
- **Default, no approval needed:** the ladder stays on Gemini, with the truth guard local and claim checks on Gemini in the background. Accept is blocked on a row until its check clears.
- **Only once the Lead confirms the owner said "yes, Cerebras for tailoring":** per-bullet live steering and shortening (and maybe the first-pass ladder) go through services/tailor/fast.py with the same PII redaction as cover rewrites, inside the Cerebras money share. Claim checks stay on Gemini. Build the switch behind an env flag (TAILOR_FAST=0 by default) so the code can land first.
- Count tailoring in the letters/day model only if it calls Gemini for a whole-CV pass. A Cerebras rewrite never counts.

## Verify
- `make test-web test-py`.
- Playwright shots in sample mode under .tsf/review/tailor-v2/ at 1512 px.
- A 6x-CPU trace on slider drag with no model call during the drag.
- Commit on lane/jobs and report a ready line. This comes after cover-v3 C2.
