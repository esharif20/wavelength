# Cover v4 live e2e (2026-12-04, 20:45 UTC, deployed e13873d)

Account: the fictional `wl-e2e@example.com` (CV "Alex Example"). Job: Machine Learning Graduate - FutureVoices,
Speechmatics (a public ad). One letter. Harness: `live/live.js` (auth seeded into Firebase's IndexedDB; the password is
read from Secret Manager in the process and never printed or written). Shots in `live/`, steps in `live/steps.json`.

| Step | Result |
|---|---|
| Open, outline | First open: the stage was blank for over 30 s while the job's axes were built on a cold embedder (no outline in 30 s). Second open: outline, 2 paragraphs, in 0.3 s. Fixed: "Reading this job's requirements…" and the writer opens without the outline after 6 s. |
| Write | Checks said done 4.9 s after "Write this letter". The shot 4 s later shows "1 claim to check" and "24 sentences not checked yet"; /cover/check answered 200 at 20:45:37 and 20:45:43, after the shot. A direct check then flagged "ten years of Rust" and "experience at Google" correctly. Whether the 24 cleared on screen: not measured. |
| Lock | Locked "I built a Go service that reconciled 2,000 card payments per second…". It was still there and still marked after a version, two steers and the reopen (`10-reopened.png`). |
| Aim | Not exercised: the harness clicked stale coordinates after the page scrolled and reselected the locked sentence (no options are offered on a locked sentence). Harness fault, not measured live. |
| Version flip | "Version 1 of 1", flipped to Original and back, Use. **P0**: the version was the prompt's JSON tail (`", "after": "\n\n\n\nSpeechmatics offers…`), and using it put the next paragraph into this one (`10-reopened.png`). Fixed both sides: the prompt is plain labelled text, and the tailor and the web drop text with JSON keys, escapes or the start of the following text (tests for both). |
| Steer x2 | Both leans on "Confident in Python" were applied; the first changed the letter, the second gave the same text. |
| Reopen | The saved letter was served with no stream call; the lock was kept. |
| Layout | **P1**: after the version went in, "Write on" and "Endings" sat over the requirement cards (`08-version-flipped.png`). Reproduced in sample mode: chip 1287 px from the knob. Cause: `replaceParagraph` re-placed the knob only when it was at the letter's end. Fixed; `shots.js` now checks the chip gap after a version (6 px). |

## Calls (client side, this run)

| Route and mode | Calls |
|---|---|
| /cover/stream note (the letter) | 1 |
| /cover/stream alts | 1 |
| /cover/stream lean | 2 |
| /cover/stream restore (keep) | 2 × 200, 1 × 400 |
| /cover/check | 2 |
| /cover/axes outline | 1 |
| /cover/axes measure | 2 × 200, 3 unanswered at close |
| /cover/research | 2 (tailor: "daily cover call budget spent" for this account) |
| /cover/warm | 2 |

The restore 400 is not explained yet (restore needs non-empty text).

## Fast-call split from the tailor logs

Not available: the tailor's "cover fast call mode=… kind=…" lines are INFO, and Cloud Logging received only
warnings (the root logger had no handler, so Python's last resort, at WARNING, printed them). Fixed in `app.py`;
the split can be read after the next tailor deploy. The client-side split above is what this run measured.

## Rerun on 307e4c3 (21:24 to 21:27 UTC, same account and job, no new letter: the saved one was served)

| Step | Result |
|---|---|
| Aim | 3 evidence options offered for the picked sentence ("Thank you for your time…"). The aim call answered 200, and the web refused it: "the rewrite repeated the prompt" (`06-aimed.png`). |
| Version flip | "Version 1 of 3", flipped to "Version 2 of 3", Use. No JSON in the letter this time. |
| Steer x2 | Both refused by the same guard (the panel's reason was out of view; the raw replies below show why). |
| Reopen | The saved letter was served with no stream call; the lock was kept. |
| Research | No "daily cover call budget spent" in the tailor log for this run. |

Cause, from the raw replies (`/cover/{id}/stream` called directly, same letter): the fast model answered aim with
`{"before": "…", "span": "I want to connect with the team…` and lean with `{"paragraph": "Speechmatics offers…`,
mirroring the JSON the prompt gave it, sometimes cut off mid-object. Before the guard from e6cc334 this JSON would
have gone into the letter; with it, every such reply is refused. Fix (this commit): aim, lean, one-sentence and
endings prompts give the note as labelled plain text (BEFORE, SPAN or PARAGRAPH, AFTER), as versions already do, and
the tailor keeps only the asked field from a JSON-shaped reply (`cover.unwrap`, tested on a whole and a cut-off
reply). Aim live after this deploy: not measured yet.

## Fast-call split from the tailor logs (21:00 to 21:27 UTC, all users; INFO now reaches Cloud Logging)

| Mode | Kind | Calls | Mean in bytes | Mean out bytes |
|---|---|---|---|---|
| lean | lean | 3 | 6,936 | 617 |
| aim | steer | 2 | 4,472 | 512 |
| alts | steer | 2 | 2,936 | 573 |

All 7 are from this rerun and the two direct calls above; no first draft ran on the fast model in the window. A
lean prompt (6.9 KB) is the largest: it carries the whole letter before and after the paragraph.

## Final check on 83a405a (21:43 to 21:47 UTC, same account and job, no new letter)

| Step | Result |
|---|---|
| Aim | Applied. "I thank you for considering my background." became "I would bring the experience of building a Go service that reconciled 2k card payments per second with exactly-once writes.", plain prose from the chosen CV line, with Undo (`06-aimed.png`). |
| Steer | One lean on "Projects you have": applied ("Put in. Esc undoes."), kept with restore 200 (`09-steer-1.png`). |
| Saved letter | Read back from the api after both: 5 paragraphs, no JSON keys, braces or escaped newlines. |

Not part of this check: the full harness stopped at its versions step (a 30 s wait on the version label); versions
were not rerun on 83a405a.

## Loose ends (21:50 to 21:59 UTC)

**Versions on 83a405a**: "Version 1 of 3", flipped to "Version 2 of 3", Use; kept with restore 200; no "Not saved"
alert (`12-versions-1.png`, `13-versions-flipped.png`). The saved letter read back from the api: 5 paragraphs, 3,156
bytes, no JSON keys, braces or escaped newlines.

**The restore 400 (first run, 20:45:38)**: real. The api log shows a 400 on `/cover/{id}/stream` in 22 ms, so it was
refused by the api's validation before the tailor. Restore checked the whole letter against the 4,000-byte cap meant
for a rewrite prefix. That letter had grown with the duplicated paragraph from the echoed version, and a direct
restore of a 4,235-byte letter reproduced it: `400 {"code":"invalid","message":"prefix is longer than 4000 bytes"}`.
The web dropped the error (`keep(...).catch(() => {})`), so the change was lost on reopen with no word. A normal letter
here is about 3.2 to 3.3 KB, so a long-dial letter can hit it too. Fixed: restore and meter take a letter's size (8,000
bytes, the cap a pasted letter has) in the api and the tailor; rewrite prefixes keep 4,000. A refused save now shows
"Not saved: <reason>" and leaves the letter on screen. Tests: api (4.2 KB restore kept, 4.2 KB rewrite prefix and
8 KB+ letter refused), tailor (a 5 KB letter kept whole), web (the alert on a refused keep). Live after deploy: not
measured.

## Re-test after 1c0e87e (Lead)

Same e2e account and letter (job 48926d883cea1db4), api-00108 and tailor-00044 live. No new letter. The stored letter
was 3,156 B, so it was lengthened with fictional text through one direct restore call (200) to 4,074 B (over the old
4,000 B cap). Then, in the browser: reopened (served with no stream call), a requirement card's "Add" (a paragraph lean),
let it save, reload, reopen.

| Fact | Result |
|---|---|
| Letter size | 4,074 B before the edit, 4,167 B after (both over 4,000 B) |
| Restore status | 200 (lean 200, restore 200, check 200; no 400) |
| "Not saved:" alert | None (0 alerts) |
| Edit survived reopen | Yes: the api's stored text matched the screen after the edit, and the reloaded and reopened letter matched it, with no model call on reopen |

Result: PASS. Note: the writer has no free-text typing, so the letter was lengthened by a direct restore call, not in
the editor. Harness copy: scratchpad `retest.js` (not in the repo).

## Cover v5 live (2026-12-04 23:44 to 2026-12-05 00:06, builder lane cover)

Fictional e2e account (wl-e2e), Chrome via Playwright at 1512 px, signed in by the seeded Firebase Auth record (password
read from Secret Manager in-process, never printed). Live: 72aae27, then api-00112 (evidence fix) and tailor-00048
(axes fix). Harness and shots: `.tsf/review/cover-v4/live/v5.js` and `live/v5/*.png` in the main checkout (not in the
repo). Only paths, statuses, modes and check results were logged, never CV or letter text.

| Check | Result |
|---|---|
| Tailor live row (job 48926d883cea1db4) | "Aim at" took 5.4 s and came back refused by the Gemini claim check (ok false, reason claim_check), Accept disabled. "Shorter" took 1.8 s on Cerebras, guard and claim check both passed, Accept enabled. Accepted: "Accepted (fast draft)". Export PDF: POST /render 200 with choice -1, "1 page, fits". PASS |
| Fast draft, api | POST /cover/{id}/stream with fast and fresh: 200, source cerebras, done fast_draft true, saved letter fast_draft true, model qwen-3.8-27b. Letters left 14 of 15 before and after both drafts (no letter taken). First token 389 and 488 ms, whole stream 6.1 and 6.3 s. 26 of 32 and 34 of 39 sentences backed on Gemini, 0 not checked. PASS |
| Fast draft, UI | The letters 429 is answered in the browser only for a non-fast first draft (no real letter spent); the card's first action is "Write a fast draft"; pressed, the live stream ran (200, fast) and the header shows "Fast draft". Shots f1, f2. PASS |
| Fast draft cost (micro-USD, from done.fast_micro_usd and the tailor log) | 3,286, 2,983 and 2,254 on three drafts: mean 2,841 (USD 0.0028). The user's day share (345,000) holds about 120 at that mean |
| Gap answer | First run on 72aae27: GET /profile/evidence 503 (bug 1). After api-00112: question shown on a gap card, answer saved (PUT 200; stored with its requirement and a CV section). PASS |
| Used as evidence | First run: axes rebuilt after the answer and failed 503 (bug 2). After tailor-00048: the outline and the axes both cite answer:<id>, and the "Projects you have" card reads "from your answer: …" (shot g3). PASS |
| Deleted in Profile | "Your answers" lists it; "Delete all answers": DELETE 204, GET shows 0. PASS |
| fps.js, prod build (vite build + preview, CPU 6x) | Steer spoke p95 16.8 ms (max 83.4, 11 frames over 33 ms of 313); Tailor Me-Job p95 16.8 ms (max 33.3, 1 over of 246); Cover PullBar: no enabled bar to drag (requirement-card bars are read-only since cover v4). Both under 17.5 ms. PASS (`fps-v5.txt`) |

Bugs found and fixed on lane cover:
1. The api's gap answers were unreachable in prod: main.go wraps Store in notify.Store, so core's store.EvidenceStore
   assertion failed (503), and the profile cascade would have skipped the answers. Fixed with an explicit
   Service.Evidence; the cascade now fails rather than skip them.
2. /cover/axes answered 503 on every job with long requirements, also before this lane (18:29): one embedder request
   with every label window, over its 256-text limit. Batched by 256. On the owner's account this means the requirement
   cards (and so the gap questions) were never shown.
3. A live draft refused by the claim check said "did not pass the local check"; it now names the claim check.

Open: the gap question reads the axis's short label, so a clipped label makes an odd question ("Have you done oak a
medical-specific? Where?"). The gaps carry only the label today; the full requirement text would read better.

Final: cover v5 PASS live on the e2e account (tailor live row, fast draft by api and by the card, gap answer saved,
used and deleted), fps p95 16.8 ms, after three fixes now deployed.
