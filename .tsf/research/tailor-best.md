# Tailor: best-in-class patterns vs v3 (2026-12-05)
Read-only. Evidence grades: [F] fetched this session, [K] recalled from product/paper knowledge, NOT re-verified (web fetch was blocked or JS-only for Jobscan, Teal, Ladders, Google). Treat [K] as leads, not citations.

## What the web check actually yielded
- [F] ABScribe (arXiv 2310.00117): variations stored in place on the text field, compared by hover; 12 writers, workload d=1.20, perception d=2.41 vs a paste-into-doc baseline. Lesson: compare in place, never in a far panel.
- [F] "From Use to Oversight" (arXiv 2604.05166, N=48, cover-letter task, assistant seeded with bad suggestions): how users are told the system works changes whether they catch bad suggestions; a structural explanation backfired (summary cut off; read the paper before quoting more). Lesson: explaining "how it works" does not buy oversight; showing the evidence per change does.
- [F] Rezi's page offers Keyword Scanner and Bullet Point Writer as separate tools, with keyword highlight animation (.rbu-hl) from keyword to new bullet. Pattern: keyword is highlighted inside the new bullet.
- [F] MindCopilot (title only, arXiv 2026): granular co-writing is now a formal eval target.
- [K] Ladders 2018 eye-tracking: recruiters spend ~7.4 s on a first pass (up from ~6 s in 2012); eyes go to name, current and previous title/company, dates, education; a clean layout got a fixation advantage. Skim is title-first, not bullet-first.
- [K] Jobscan: "match rate" % with hard skills / soft skills / searchability lists, each skill shown found vs missing with counts; its own advice is to aim ~75%+ and not to stuff. Teal: "Match score" with keywords from the JD, click a keyword to add it, a tailored resume per job. Kickresume/Enhancv/Huntr: AI "rewrite this bullet" buttons plus a score. LinkedIn: "how you match" chips on a posting, with an AI draft step. Common shape: score + found/missing keyword list; the weakness is that most of them let you add a keyword with no proof behind it.
- [K] GitHub / Google Docs suggestion mode: word-level strike + insert, one card per change, accept/reject on the card, "accept all". Grammarly: one card per suggestion with a one-line reason ("Clarity", "Engagement") and the replaced text underlined in place.
- [K] CHI/UIST co-writing work (e.g. Lee et al. CoAuthor 2022; Buschek 2021 on suggestion UI; Reza et al. ABScribe 2024): inline ghost text is accepted fast but anchors the writer; panel suggestions are considered more but lower-uptake. Granularity: sentence-level suggestions beat whole-document rewrites for retained agency. Unverified specifics.

## A. Diagnosis of the current Tailor screen (dark1512-2)
1. **Numbers without a unit.** "+43", "+9", "no change" per row; header "match 50 -> 54" vs sidebar "0.83 bar 0.69". Jobscan/Teal use one percent scale and name what it counts (skills found). Fix: one fitScore; per-row says the requirement gained, not a delta.
2. **Controls on rows that change nothing.** "no change" still has Accept/Reject. Grammarly/GDocs show a card only where there is an edit. Fix: no edit, no control.
3. **Diff marks filler words.** "Wrote", "a", "for" highlighted. Suggestion mode strikes only removed words and underlines only inserted words, and unchanged text is plain. Fix: word diff, no mark on unchanged tokens; collapse a swap of adjacent words into one replace.
4. **Controls detached from the bullet.** A far-right column with 100+ px gaps; bullets 3-7 have no row at all. ABScribe and every suggestion UI keep the action on the changed span. Fix: action at row end, same baseline.
5. **No why.** Jobscan's strength is "this is the skill missing". A change here never names its requirement. Fix: one tag under the diff, "-> Kubernetes in production", showing the CV evidence it draws on.
6. **Impact is a grey 4-point bump.** Competitors lead with a match score and a found/missing list; none show what a recruiter sees. Fix: coverage count + chips in header, optional skim view.
7. **Refusal is red and clipped.** Reads as an error; the guard is actually the product's trust feature. Fix: calm grey line with reason, full text.
8. **Unexplained global slider and 4 competing verbs** (Accept all shown, Reset, How it works, What the job asks). Fix: one primary action, steering moved onto the bullet.

## B. Ranked improvements
1. **Requirement-coverage header + chips.** See "Covers 3 of 5 -> 5 of 5", chips fill as you keep changes; one fitScore ring. Why: Jobscan/Teal match-rate + found/missing lists are the category's anchor [K]; Rezi highlights the keyword inside the bullet [F]. Risk: score gaming; keep coverage evidence-based (a requirement counts only if a CV fact supports it), and say so in one line.
2. **Only edits get cards; each with a requirement tag and "from your CV" evidence.** User sees a word-diff and "-> Kubernetes in production" plus the original source bullet on hover. Why: honest-evidence framing counters the stuffing that Jobscan/Teal enable; oversight study suggests per-change evidence, not system explanations, drives catching errors [F: 2604.05166]. Risk: sparse screens if few bullets pass the bar; show an honest "nothing more to add" state.
3. **Inline diff with row-end Keep/Undo, J/K/Y/N, plus "Keep all (n)" showing the count and a one-step undo.** Why: GDocs/GitHub suggestion mode is the learned grammar [K]; ABScribe in-place comparison cut workload [F]. Risk: bulk accept defeats review; make Keep-all keep only guard-passed edits and list the count before applying; Undo all.
4. **Truth guard made visible as a trust cue.** Each kept row carries a tick "uses only facts in your CV"; refusals in plain grey with the reason and the original shown. Why: fabrication is the top fear with AI resume tools; ResumeFlow-style pipelines are one-shot and unshown [K]. Risk: guard false positives annoy; allow "keep anyway" only as an explicit edit that the user types, never an AI claim.
5. **Per-bullet steering (hold, fan of requirements) replacing the global slider.** Why: granular, bullet-level control keeps agency (MindCopilot framing [F title]); removes an unexplained control. Risk: discoverability; show the fan hint on the first row and a visible handle, keep a keyboard route (arrow keys cycle requirements).
6. **Recruiter-skim toggle, scoped honestly.** Show the CV top third at skim size, with requirement words highlighted, before vs after. Why: Ladders 2018 says ~7 s and title/company/dates dominate [K, verify]. Risk: the highlighted bullets are NOT where the eye goes first; a toggle that implies bullets win the skim overstates impact. Frame as "what a scanner (ATS or recruiter) can find", and show title/skills/summary lines first.
7. **Order by impact, with a stable order.** Requirement-gaining edits first, then the rest; do not reorder as you keep (rows jumping breaks J/K). Why: Grammarly ranks cards by priority [K]. Risk: top-heavy reading order differs from the CV order; add the CV section label on each card.
8. **Keyword-stuffing governor.** Cap one requirement named at most twice per CV; flag when a requirement appears in 3+ bullets ("already covered here"). Why: Jobscan guidance warns against stuffing [K]; keeps a human read-through natural. Risk: low.

## C. Where tailor-v4.md is contradicted or needs care
- **Item 6 (6-second skim as "the impact moment").** Ladders-style data [K, unfetched] shows the first pass is title/company/dates/education, not bullet keywords. Showing keyword highlights in the top-third bullets could overstate the effect. Reframe or demote below coverage (#1).
- **Item 1 ("5 of 5").** A count that rises to 5/5 invites the stuffing it is meant to avoid. Add "supported by your CV" and let the chip stay hollow when no truthful bullet exists; show honest gaps (Teal/Jobscan show "missing" and let it stay missing).
- **Item 3 (Y keeps, N drops, no bulk).** Fine, but add Keep-all-with-count; with 4-8 edits, one-by-one is slow and users will leave defaults. Safe because guard-passed only.
- **Item 4 (hold a handle, drag to spoke).** Spaceship-consistent but not a pattern in any tool surveyed; no source supports hold-drag for text; ensure a plain click/keyboard fallback and test first-use.
- **"Why" tag only a requirement.** Research (oversight study [F]) suggests adding the source CV bullet, so the user can check the claim; not in the brief.
- Consistent with the research: no-change rows without controls, grey refusals, inline diff, single scale, in-place controls.

## D. Build first
1. **Edits-only inline cards** (#2 + #3): word diff, requirement tag with source bullet, row-end Keep/Undo, J/K/Y/N. Fixes problems 2-5 and 7 at once.
2. **Coverage header + chips on one fitScore** (#1): the impact story and kills the mixed scales.
3. **Trust/refusal line + Keep-all(n) with undo** (#4 + #3 bulk): makes accepting fast without fabrication risk. Then steering, skim, ordering.
