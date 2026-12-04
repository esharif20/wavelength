# Live final e2e (2026-12-04, https://wavelength-es01.web.app at e277269)

The deploy of e277269 completed (gh run: success). All of this ran as wl-e2e with its fictional CV (Alex Example), at 1512x982,
in Chrome. No letter text is recorded here. Job: Validus Risk Management, Full Stack Software Engineer (Python),
already in state ready, so opening Cover changed no application state.

## Measured

| Step | Result |
|---|---|
| Cover opens, autoplay starts | Yes. The frame (date, company, subject, greeting) shows at once, then words play from the knob (shot `live-final/baseline-1-autoplay.png`). |
| Draft, research cold (cache entry for the company cleared first) | Request 270 ms after the click. First word painted 3,240 ms after the click. Server hops: setup 113, research 2,208, first token 2,570, first word out 2,653, done 7,014 ms. Provider gemini (the draft is Gemini by design; Cerebras serves rewrites). |
| Same, an earlier run (cold instance) | First word painted 11,084 ms after the click; server first word out 3,533 ms (research 3,061), done 33,584 ms. |
| `/cover/warm` | Sent 64 ms after the click. |
| Console errors during the Cover walk | None. |
| Profile > Connections | "Google accounts · none yet · Connect" (button labelled "Connect a Google account"), enabled 837 ms after load. `GET /google/connections` 200 in 88 ms. Not pressed: no Google consent. Shot `live-final/profile-connections.png`. |
| Console errors on Profile | One: `POST /wake` 429 (the wake rate limit, after many sign-ins in a short time). |

## Pending the 00:00Z reset

wl-e2e spent its own cover cap (`COVER_DAILY_CALLS=40` a user a day). Each draft uses about 8 Gemini calls (research,
draft, claim checks), and the day's earlier live checks used the rest. From 03:47Z every cover stream returned
429 `budget_exhausted` ("the daily model budget is spent"). The Lead's decision: no cap change and no counter deletion.
These steps are pending until 00:00Z:

- A knob-release rewrite with provider=cerebras: first word ms and done ms.
- V variants.
- Focus on a written letter. The Focus button itself showed and works in the mock.
- Research prefetch versus the cold baseline: dwell 6 s on the job, then Cover. The prefetch call itself fired live
  (`POST /cover/{id}/research`, 200; in the cold baseline it went 1.2 s after the job opened), but the search behind it
  hit the same cap.

## Found and fixed (lane mail)

On the 429, the writer showed the empty frame and the api's sentence in a small line flush left under the tray. It
also asked again 8 times on its 1-to-16 s backoff, though a day cap holds until midnight (`live-final/cap-429-before.png`).
Each ask was refused before any model call, so no money was spent.

Fix:
- A 429 budget error is final. The writer stops its retry clock, and only a new ask (a release, a steer) writes again.
- The alert reads "Daily limit reached" (or "Monthly limit reached") with a "?" saying when it resets and that Own model
  still works.
- The alert is inset like the rest of the page.

Test: `jobs.test.tsx` "live-final: a spent day cap...". It fails without the writer change, because the stream is asked
again.

## For t1fq

The Why panel's two fit chips overlap at 1512 ("YOUR CV FITS THE REQUIREMENTS STRONGLY" wraps into "MATCHES YOUR INTEREST:
ROBOTICS SOFTWARE"); see either Cover shot.

## Clean-up

- wl-e2e's `tailorings/{uid}__14a4c7d22b143e88` has no `cover` or `cover_checks` (PATCH with updateMask, checked after).
- The company research cache entry for Validus was cleared for the cold runs. The cold baseline re-made it (7-day cache),
  as before the walk.
- The usage counter is untouched.
