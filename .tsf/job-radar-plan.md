# Job Radar: one-page plan (draft for approval)

Wavelength becomes a personal job radar for tech roles (software, AI/ML, data, platform, security, startups).
Research Radar stays as the second Radar. A **Radar** is a pack in the repo (`radars/{id}.json`: sources,
Concept dials, hard-rule fields, writer settings), so law or finance later is a new pack, not new code.

## Flow
1. **Profile:** upload CV (`.tex` or PDF) → parsed into bullets, skills, seniority, locations, visa need.
2. **Sources** (terms pending where marked): company job-board feeds (Greenhouse, Lever, Ashby) for a
   watchlist; Adzuna/Reed (pending terms); HN "Who is hiring"; job-alert emails (LinkedIn, Bright Network…)
   via a Gmail script that posts labelled alerts; "paste a job" box. No LinkedIn scraping.
3. **Pipeline:** ingest → clean (title, responsibilities, requirements; boilerplate dropped) → dedupe on a
   canonical key with lifecycle events (opened, edited, closing soon, closed) → embed → route on hard-rule
   shards → match the profile and each CV bullet (requirement ↔ bullet fit) → deliver with the exact why.
4. **Inbox:** hard rules, then the top N per day (default 8) by steered score; the rest folded below the line;
   duplicates merged. Keep / skip with one-tap reasons.
5. **Apply queue:** New → Shortlist → Tailoring → Ready → Applied → Interview (or Skipped).
6. **Tailoring (only after Shortlist):** edits the owner's own `.tex`, bullet text only; Gemini Flash on Vertex
   (default) or Claude Haiku; dials as instructions plus accepted past edits; truth guard (numbers, tools, names
   must exist in the source bullet, else keep the original); per-bullet length budget from the compiled layout
   (same line count, no dangling words, one full page); in-browser LaTeX compile and preview; accept/reject.
7. **Signals:** funding, HN/Product Hunt launch, GitHub activity spike, first engineering post → a windowed
   join per company emits "likely hiring soon".
8. **Feedback loop:** keep/skip events → proposed dial or threshold change with an add/drop preview →
   accepted change becomes a new index version.

## Distributed parts, each with a job a single script would do badly
Many-consumer fan-out per job (match, lifecycle, skills gap, tailoring queue); dedupe and lifecycle across
sources with idempotent writes; hard-rule sharding that lets the router skip shards (skip rate to be measured);
windowed stream join for signals; timers for deadlines and nudges (Cloud Tasks); feedback events producing
new index versions; the Lab runs the cluster with synthetic seekers, labelled as a scale demo.

## Data changes (needs your approval)
| Collection / object | Key | Fields |
|---|---|---|
| `profiles` | uid | radar_id, skills[], seniority, locations[], visa_needed, remote_ok, daily_cap, threshold, last_active_at |
| `subscriptions` (changed) | sub_id | + `kind` (profile, bullet, company, research), + `rules` {country, seniority_max, visa_needed, remote_ok} |
| `companies` | company_id | name, domain, ats {type, board_token}, stage, tags[], watched_by[] |
| `events` (changed) | event_id | + `kind` (job, signal, research), + company_id, location, remote, seniority, salary, posted_at, closes_at, canonical_key, lifecycle, requirements[] |
| `deliveries` (changed) | `{sub}__{event}` | + requirement_fit [{requirement, bullet_id, score}] |
| `applications` | `{uid}__{job_id}` | state, skip_reason, shortlisted_at, applied_at, closes_at |
| `tailorings` | id | uid, job_id, model, dials, suggestions [{bullet_id, original, proposed, guard_ok, accepted}] |
| GCS private `private/{uid}/` | | cv.tex, cv.pdf (never public) |

**CV rule:** only you (and the server) can read your CV and anything derived from it. Delete any time;
deleting removes the CV, bullets, profile, tailorings and applications. Auto-deleted 90 days after your
last activity. CV text goes only to Vertex Gemini or the Claude API (neither trains on it), never to the
Gemini free tier, logs or the repo. Public sandbox uses 3 made-up sample CVs.

## Cost (per month, estimate)
Idle about £1 (image storage). Gemini Flash on Vertex: tailoring about 0.2p each; requirement extraction runs
only on the top jobs, about £1. GPU only for the Briefing showcase, capped by the existing guard. Target ≤ £5.

## Build (3 builders max, one heavy local job at a time)
- **Lane jobs (Go):** ingest pollers, paste and email endpoints, cleaning, dedupe/lifecycle, hard-rule routing, signals join.
- **Lane profile (Go + Python):** api (profiles, applications, feedback, inbox ranking), CV parser, tailor service, truth guard.
- **Lane web:** redesign from the UI study, inbox, apply queue, CV editor with in-browser compile.
Order: thin slice first (CV → profile → company feeds → match → why → tailored bullets → PDF), then widen.
