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
