# Job Radar: plan (draft for approval, 2026-12-02)

Personal tech-job radar (software, AI/ML, data, platform, security, startups) for the owner and a few people.
Research Radar stays as the second Radar on the same engine. A Radar is a pack in the repo (`radars/{id}.json`).

## Principles
- Cloud models (Gemini on Vertex by default; Claude if an API key is added) do all language: CV parsing, job-ad
  cleaning for top jobs, tailored bullets, cover notes. They never run on a drag: background consumers prepare
  results before the owner opens a job.
- Vectors do control and measurement: steered matching, Stretch, What-if, Taste Mirror, fit per requirement.
  Drags re-rank in the browser instantly; the cluster re-matches authoritatively within about a second.
- Local activation steering is out of Job Radar: the spike (.tsf/research/steering-spike.md) found the job lens
  and tone dials useless at 1.5B (the quantified dial invents numbers). It stays in the Briefing / Lab showcase.
- Truth guard = mechanical check (new numbers, names, tools) + a claim check of each rewrite against its source
  bullet + a visible diff of anything added; the mechanical check alone missed 16 of 41 fabrications.

## Frozen slice (target: Sunday 2026-12-06)
1. CV `.tex` upload → parsed (pylatexenc/TexSoup, never executed) into bullets, skills, seniority, locations, visa need.
2. Sources: Greenhouse, Lever, Ashby feeds for a watchlist; Workable UK XML feed (≈7.9k UK jobs, ≈970 companies);
   HN "Who is hiring"; a "paste a job" box. Visa rule from the Home Office sponsor register (OGL CSV).
3. Pipeline: clean → canonical key dedupe + lifecycle → embed → route (existing hash shards, replicated) → match with
   hard rules as a filter inside the matcher → deliveries with the exact why and requirement ↔ bullet fit.
4. Inbox: top N per day (default 8), rest folded; keep/skip with one-tap reasons → feedback events.
5. Apply queue: New → Shortlist → Tailoring → Ready → Applied → Interview / Skipped.
6. Tailoring on Shortlist: Gemini writes a 5-step Job ↔ Me ladder per bullet in the background; truth guard; length
   budget from the compiled layout; the owner's `.tex` with only bullet text replaced; PDF compiled by an isolated
   `latex` service (pdfLaTeX, no shell escape, paranoid file access, no network or credentials, 10 s timeout, owner only).
7. Stretch dial (CV → target role) and the Job ↔ Me dial.
8. UI: the "Blueprint workbench" redesign (lane ui, started) carried to the inbox, queue and editor.

## Parking lot (after Sunday, in order)
What-if skills; Taste Mirror proposals with add/drop preview; company signals and "likely hiring soon" join
(Companies House, YC, Sifted/UKTN RSS); deadline timers; job-alert emails via the owner's n8n or a Gmail script;
cover notes and interview prep; recruiter 6-second view; Notion sync of the apply queue (one-way sink);
Workday sitemaps; other fields (law, finance) as new Radar packs; Experiment Lab with synthetic seekers.

## Not used, with reasons (.tsf/research/job-sources.md)
LinkedIn/JobSpy scraping (User Agreement); Reed (no commercial copying); Adzuna (snippets, attribution, trial);
SmartRecruiters/Teamtailor (robots); Gemini Search grounding to build the watchlist (terms forbid indexing);
in-browser LaTeX (SwiftLaTeX dead, BusyTeX ≈130 MB, Overleaf/SwiftLaTeX/TeXlyre AGPL).

## Data changes (needs approval)
| Collection / object | Key | Fields |
|---|---|---|
| `profiles` | uid | radar_id, skills[], seniority, locations[], visa_needed, remote_ok, target_role, stretch, daily_cap, threshold, last_active_at |
| `subscriptions` (changed) | sub_id | + `kind` (profile, bullet, research), + `rules` {country, seniority_max, visa_needed, remote_ok} |
| `companies` | company_id | name, domain, ats {type, slug}, stage, sponsor (bool), tags[], watched_by[] |
| `events` (changed) | event_id | + `kind` (job, research), company_id, location, remote, seniority, salary, posted_at, closes_at, canonical_key, lifecycle, requirements[] |
| `deliveries` (changed) | `{sub}__{event}` | + requirement_fit [{requirement, bullet_id, score}] (computed in the matcher, one write per delivery) |
| `applications` | `{uid}__{job_id}` | state, skip_reason, shortlisted_at, applied_at, closes_at |
| `tailorings` | id | uid, job_id, model, ladder per bullet, guard results, accepted choices |
| GCS private `private/{uid}/` | | cv.tex, cv.pdf, tailored PDFs (never public) |

CV rule: only the owner and the server read it; delete any time (cascades to profile, bullets, tailorings,
applications, PDFs); auto-deleted 90 days after last activity; sent only to Vertex Gemini or the Claude API;
never in logs or the repo; the public sandbox uses 3 made-up CVs.

## Lanes (≤3 builders)
ui (started): design system + Research Radar views. jobs (Go): sources, cleaning, dedupe/lifecycle, matcher
hard-rule filter and requirement fit. profile (Go + Python): api endpoints, CV parser, tailor consumer, latex service.
