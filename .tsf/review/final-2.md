⚠️ DEGRADED: single-context (the lane brief forbids review subagents, so the review and the walk ran in one context)

# Final live check 2 (2026-12-03, after the 68be094 deploy)

## Setup

- **Site:** https://wavelength-es01.web.app, signed in as `wl-e2e` only. The password was read from Secret Manager into an env var and never printed. The CV is fictional ("Alex Example").
- **What was deployed:**
  - api and tailor run 68be094; their revisions were created at 23:33 and 23:42 UTC.
  - **The web is still 27a56c5.** The GitHub deploy runs for 27a56c5 and 68be094 both failed in their `web` job. `deploy/web.sh` failed when the Firestore indexes request (`.../collectionGroups/-/indexes`) errored. So the scrubber (df185b4) is not live.
- **Viewports:** Chrome at 1512x982 and 1280x800. Screenshots are `final-2/<width>-<step>.png`. `fix-focus-long-letter-mock.png` shows the focus fix on the mock.
- **Model calls: about 8** (cap 15):
  - 1 aim proposal.
  - 1 Cover draft, which includes the research call and the claim check.
  - 2 rewrites past the knob, each with its claim check.
  - The 1280 pass made none.
  - The tailor's Cover daily counter read 33 of 40 left after the draft and 29 after the rewrites.
- **Undone on wl-e2e:**
  - Each Steer drag saved new weights (PATCH /profile). I set them back to the pre-walk values, robotics-software 0.5 and compilers 0.25, after each pass. The profile now matches the baseline apart from `last_active_at`.
  - The walk's saved cover note on the Validus tailoring was the `cover` field, created 23:45:43. I removed only that field.
  - Aim proposals were not added.
  - "Runna" discovery creates shared ingest sources, not account data, so there was nothing to undo there.

## Pass/fail per step

| Step | 1512 | 1280 | Timing / note |
|---|---|---|---|
| Jobs: picked list | PASS | PASS | 5 picked; 189 ms / 807 ms after load |
| Live dock (radar + pipeline) | PASS | PASS | Shows in 2.6 s; Today 36, Above bar 5, Removed 31; family sectors labelled (`*-02-live-dock.png`) |
| Steer drag | PASS | PASS | 9 dials; the picked list re-ranks during the drag; the drag saves weights (undone) |
| Company chips | FAIL | FAIL | `/companies/signals` answers now (it was 404 before the api deploy), but no chip shows on the 5 picked jobs or on Search results |
| Search: live typing "ai engineer" | PASS | PASS | Results line after 1.0 s of typing (server 0.6 to 0.8 s) |
| Search: typo "mahcine lerning engneer" | PASS | PASS | 13 jobs, 2 over the bar, 0.4 to 0.6 s |
| Search: "ai engineer runna" | PASS | PASS | "at Runna" read from the query; 0 jobs: 11 removed by rules (Graduate). The step took 40 s in my harness but the results line says 0.5 s; I did not find where the rest went |
| Market | PASS | PASS | "What to learn": 15 jobs, 4 over the bar |
| Profile: CV opens at once | PASS | PASS | 293 ms / 198 ms to the printed CV image |
| Profile: aim sentence to chips | PASS | (skipped) | 2.3 s: "AI engineering", "forward deployed" and "data", each with Primary/Open to/Maybe and Add |
| Profile: Edit source | PASS | PASS | Editor in 0.8 s, paper in 1.6 s |
| Tailor: diff and Covers chips | PASS | PASS | Me ↔ Job to the job end; Covers chip "Proven ability to lead…, covered" |
| Tailor: PDF | PASS | PASS | 3.2 s / 3.7 s |
| Cover: draft | PASS | **FAIL (P1, fixed)** | 1512: first word 450 ms, whole letter 5.7 s server-side, checked at 8.4 s; 1 sentence unbacked. 1280 (reopening the saved letter): the page failed to draw |
| Cover: facts with sources | PASS | (blocked by the crash) | 6 facts with 12 source chips (leadiq.com, wbresearch.com, businesswire.com, ...) |
| Cover: Cerebras rewrite | **FAIL (P1, fixed in scripts; needs a grant)** | n/a | Every rewrite ran on Gemini: first word 416 to 433 ms, whole 1.8 to 1.9 s. The tailor has no CEREBRAS_* env |
| Cover: scrubber | BLOCKED | BLOCKED | Not in the deployed web (27a56c5) |
| Cover: Focus mode | **FAIL (P1, fixed)** | (blocked by the crash) | Opens and Esc leaves, but a full-length letter runs under the sign-off, the status line and the facts (`1512-18-focus-on.png`). The page selection in that shot comes from my harness (the mouse stayed down after the scrub step failed) |
| Page errors | WARN | **FAIL** | 404 `/google/connections` on every load; 1280 also shows the Cover crash |

## P1s found and fixed on lane/mail (not yet deployed)

1. **Reopening a saved Cover crashed the page.**
   - **Live:** "Something on this page failed to draw: Cannot read properties of null (reading 'length')" at 1280 (`1280-14-cover-draft-failed.png`).
   - **Cause:** Firestore stores the letter's empty lists (`lint`, and a check's `unsupported`) and reads them back as nil, so the api sends `null`. `CoverNote` passed the saved letter to the writer without the parser.
   - **Fix:** `web/src/components/jobs/CoverNote.tsx:33` runs saved letters through `letterOf` and saved checks through a normaliser.
   - **Test:** `jobs.test.tsx`, "a saved letter whose empty lists came back null". It fails without the fix.
2. **Focus mode squeezed a long letter.**
   - **Cause:** in focus, `.sp` is a viewport-high flex column, so `.sp-page` shrank below its set height. The text then overflowed under the sign-off, the status line and the facts.
   - **Fix:** `web/src/index.css:845` adds `flex-shrink: 0`. Also, `web/src/lib/spaceship/writer.ts:254` now breaks the lines again with the new font after a resize.
   - **Proof:** the heavy mock now writes a full-length letter (`web/src/lib/jobstore.ts:110`, about 540 words). In focus at 1512, before the fix the text ended at 1860 px and the page at 672. After the fix, the page ends at 2068 and the sign-off at 2076, below the text's end at 1860.
3. **The tailor never got the Cerebras key.**
   - **Cause:** CI deploys as `wl-deployer`, which has no Secret Manager role, so `deploy/services.sh:120` (`g secrets describe CEREBRAS_API_KEY`) always fails and the Cerebras flags are skipped without a word.
   - **Fix:**
     - `deploy/bootstrap.sh` grants the deployer `roles/secretmanager.viewer` on that one secret. Viewer reads metadata only, never the value.
     - `deploy/services.sh` now logs when it skips.
   - **Needs the Lead:** I could not apply the grant myself (the tool refused a live IAM change). Run:
     `gcloud secrets add-iam-policy-binding CEREBRAS_API_KEY --project demo1-ff0f7 --member serviceAccount:wl-deployer@demo1-ff0f7.iam.gserviceaccount.com --role roles/secretmanager.viewer`
     then redeploy the tailor.
4. **The letter's header was indented, with a stray blank line.**
   - **Cause:** the Workable job's company name came as `"\n      Validus Risk Management\n    "`.
   - **Fix:** `services/tailor/letter.py:141` (`_one_line`) puts the company, place and title on one line.
   - **Test:** `tests/test_letter.py::test_frame_puts_padded_board_fields_on_one_line`.

## Others (not fixed here)

- **[P1, Lead/infra] Web deploys fail.** `deploy/web.sh` fails at the Firestore rules/indexes step: "Failed to make request to .../collectionGroups/-/indexes". Seen in the 27a56c5 and 68be094 runs. Until it is fixed, no web change since 27a56c5 is live, including these fixes.
- **[P2] `/google/connections` 404s on every page load.** The OAuth secrets do not exist, so the api never registers the route (`services/api/internal/gconnect/routes.go:48`), but the web asks anyway (`web/src/lib/jobsapi.ts:219`). The UI copes ("Set up"), but the console shows an error each load. It should read 404 as "not configured". The same deployer-visibility gap in `deploy/services.sh:151` will hide the secrets once they exist; the `bootstrap.sh` grant should cover them too.
- **[P2] Company chips never show.** `web/src/components/jobs/CompanyChip.tsx:11` returns nothing when a company has no facts. None of the 10 or so companies seen live had any, so either the signals archive is empty or the ids do not match. Owner of the company-signal change (0e9691e).
- **[P2] Fact source links are Google grounding redirects.** The chips show the publisher's domain, but each link goes to `vertexaisearch.cloud.google.com/grounding-api-redirect/...` (`services/tailor/research.py:69`). These redirects expire, while the facts are cached for 7 days. I did not change it, because resolving them would mean fetching the links.
- **[P2] The model under-writes the two long paragraphs.** Live lengths: ¶2 112/140–180 and ¶4 90/110–150 (`1512-15-cover-facts.png`). The check shows them in red, as the bake-off predicted. The prompt's ranges (`services/tailor/letter.py:16`) are not enough; a retry for a short paragraph would cost a call.
- **[P3] The claim lines sit 16 px left of the column above them** (`web/src/components/cover/SpaceshipWriter.tsx:266`).
- **[P3] The status readouts are hard to read** at `--hud-size: 10px`, with 9 px numerals (`web/src/index.css:835`).
- **[P3] A fresh draft looks blank.** The letter is shown only up to the knob, which starts at 0, so after "Checked" the page has just the header and "press below the knob and hold, or drag it, to read" (`1512-14-cover-draft.png`). Starting a new draft with the knob at the end would read better.
- **[P3] Runna search: "11 filtered" but no way to see them.** The empty message names "Which postings → Everything" but offers no button (`web/src/components/jobs/SearchView.tsx:292`).

## Design health (Nielsen, 0 to 4)

| # | Heuristic | Score | Key issue |
|---|---|---|---|
| 1 | Visibility of system status | 3 | Search states its time ("0.6 s"), Cover states lengths per paragraph. The Cover status strip is too small to read |
| 2 | Match with the real world | 3 | The letter frame and the "Company facts" with publisher names read like a real letter and its research |
| 3 | User control and freedom | 3 | Esc leaves focus; Steer, Tailor and Cover all undo. A Steer drag saves at once, with no "reset to before" |
| 4 | Consistency and standards | 3 | Same button and chip language across the views |
| 5 | Error prevention | 2 | A saved Cover took down the whole page (fixed) |
| 6 | Recognition rather than recall | 3 | Aim proposals show the choices (Primary, Open to, Maybe) instead of asking for them |
| 7 | Flexibility and efficiency | 3 | Keyboard on the knob, End/Home, V for the scrubber (not yet live) |
| 8 | Aesthetic and minimalist design | 3 | The focus mode is calm when it fits; dense rails at 1280 |
| 9 | Error recovery | 2 | "Something on this page failed to draw" leaves only Reload |
| 10 | Help and documentation | 3 | `?` tips everywhere |
| **Total** | | **28/40** | Up from 26 in final-live; the crash and the missing deploy hold it back |
