# Cover v5: the owner's three yeses (2026-12-04, about 22:30Z: "yes to all")
The owner approved:
1. Cerebras for first drafts when the Gemini letters run out;
2. Cerebras for tailoring;
3. gap questions that remember their answers.

Privacy rules stand:
- CV text goes only to Vertex Gemini EU or Cerebras, with redaction (name, email, phone, links, address) as on cover rewrites.
- Never AI Studio or OpenAI.
- Email bodies and CV text are never logged, and there's no owner data in fixtures.

Build in this order, one commit each with tests. Send a ready line after each so I can land and deploy them in stages.

## 1. Tailor on Cerebras (smallest; most of it exists)
- Set TAILOR_FAST=1 in deploy/services.sh for tailor.
- Wire the api route and web for POST /tailor/steer, built off-by-default in tailor-v2.
- Per-bullet live steering and shortening go through fast.Gate inside the Cerebras money share. Claim checks stay on Gemini, and Accept is blocked until a row's check clears.
- Never counts as a letter.
- Gemini stays the ladder fallback when the fast share is spent; the UI says so plainly.
- Sounds on its interactions.

## 2. First drafts on Cerebras when letters run out
- When COVER_DAILY_LETTERS is spent, the limit card's primary action becomes "Write a fast draft" (Cerebras, redacted, same outline/plan path, stop-slop post-check).
- Its claims are checked on Gemini within COVER_DAILY_CHECKS. If checks are spent, sentences show "not checked yet" with Check now, which runs after the 00:00 reset.
- A fast draft is marked "Fast draft" in the status row and the saved letter.
- Bound it by the Cerebras user-day share. When that is spent too, the card says "Back at 00:00" with own-model / write-it-myself.
- Measure the micro-USD per fast draft and add it to cover-spend.md.

## 3. Gap questions that remember (new user data; the owner approved storing it)
- On a requirement card in the gap state, offer one question: "Have you done <requirement, ≤6 words>? Where?" with a short text answer (≤280 chars) and an optional "which role/project" picked from the CV's sections.
- Store answers in a NEW doc, profile_evidence/{uid} (a map of id → {text, requirement, section, created_at}). NOT a field on the profile doc, because the api's full profile Set would wipe it.
  - Add the api routes GET/PUT/DELETE /profile/evidence with auth and an owner-only rule (firestore.rules plus rules tests).
  - The user can view and delete answers in Profile.
- Answers become evidence for this and later letters (the outline and aim pick from them like CV bullets), marked "from your answer".
- The claim checker treats an answer as backed for the claims it states.
- Never sent anywhere except the same redacted model calls as CV bullets. Never logged.
- Sounds on its interactions.

## Constraints and verify
- Files:
  - services/tailor/**;
  - the api's cover, tailor and profile-evidence routes and core;
  - web cover/**, TailorEditor.tsx, lib/tailorv2.ts, lib/cover*.ts, the Profile evidence section;
  - firestore.rules and rules tests;
  - deploy/services.sh (TAILOR_FAST only).
- Verify:
  - `make test-go test-py test-web test-rules`;
  - fps.js on a prod build (.tsf/review/fps.js), p95 ≤ 17.5 ms;
  - a live e2e on the e2e account after each deploy (password only from Secret Manager wl-e2e-password, never printed; no owner data in shots).
- Commit on lane/cover and end each with `lane cover ready <sha>: ready.sh PASS`.
