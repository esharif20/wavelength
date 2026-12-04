# Wavelength visual QA, sample mode (jobs, Cover note, Tailor CV)
Shots: .tsf/review/qa-final/ (jobs-, cover-open-, cover-writing/written-, cover-selected-, cover-locked-, cover-aim-, tailor-open/steered/accepted-, each at 1512/2560 x dark/light).
Not captured: versions flip (only offered on the 1512 layout after selecting a paragraph; the Next version button never appeared), a visible locked state (L key did not show a lock), aim picker (no "aim" control found; Style tab only), flagged-claim hover (shot taken, claim shows as a link), and "paused" (needs the daily limit; not reachable in sample).

## P0 (blocks understanding)
1. Cover outline (OutlinePanel.tsx) opens as a raw form: "Paragraph 2 answers / CV line / Company fact / None / Up Down Remove" with no sentence saying what it is for. "Company fact: None" reads as an error. Fix: one line of intro ("Pick what each paragraph says, then write"), say "No company fact" as a muted option.
2. Tailor CV (TailorEditor.tsx) top line "Leaning 0 bullets toward this job · 0 accepted · match 50" plus a "Me <-> Job" bar: "match 50" is not on the 0.83 scale in the Job overview panel, and "Leaning" is jargon. Fix: "Your CV vs this job: 50 of 100 now" and use one number scale everywhere.
3. Tailor rows say "no change" next to a dimmed Accept and a bright Reject: on an unchanged bullet Reject is the loudest control and means nothing. Fix: hide Accept/Reject until a bullet differs; label the slider "Rewrite strength".
4. Two competing primaries: top bar Write note (filled blue) vs Tailor CV, then "Accept all shown" filled blue inside Tailor, while the right panel also has Mark applied. Fix: one filled button per state.

## P1
5. Cover note page below the letter is a long scroll: requirements cards, Checks, Facts used all sit under the letter at 1512 (cover-written-1512-dark). The letter itself shows only ~20% of the height of the frame. Fix: put requirements in a side column at 1512 as already done at 2560.
6. "Use instead" list at 2560 (cover-locked-2560-*) is a wall of underlined mono links, 8 items at 28px line height, CV/Fact pills crammed inline. Fix: make each an option row with a radio-like marker, not underlined text.
7. Red/amber meaning: "Evidence unused" (amber pill) and "gap" (red pill) on requirement cards, plus a red dashed underline on "I have run kubernetes in production for years" with no explanation visible. The reader cannot tell it is a flagged claim. Fix: show a one-line note under the letter ("1 claim not backed by your CV: tap to see") and use neutral wording for "gap" ("Not in your CV").
8. Letter content itself: "I have run kubernetes in production for years" and "which is close to what the ad asks for in feature stores or data pipelines" are generic filler (sample copy, but it sets the tone); "Sample note, no model" amber banner sits flush against the panel edge at 1512 with ~12px above it.
9. Footer meta "79 words | 14 of 15 left today | ? | ♪ on" is ~10-11px mono, dim, with "?" and "♪ on" unlabelled. Fix: 13px, "14 of 15 rewrites left today", drop the sound toggle here.
10. Tailor layout: left bullets panel (about 630px) and an empty middle band: slider rows float on the right with 100+ px of blank rows between Experience and Projects at 1512 (tailor-open-1512-dark); at 2560 the void is larger. Roughly 40% of the working area is empty. Fix: put slider and Accept inline under each bullet, or give the right column a header.
11. Tailor top bar links "How it works" and "What the job asks for (5)" are underlined link-blue on a dark panel: a third style of control. Fix: use the same ghost button style.
12. Light theme: "Reject" and "Undo" are low-contrast bold but "no change" and "Accepted" mono text are ~12px grey-green (tailor-accepted-1512-light).

## P2
13. Section labels "EXPERIENCE", "PROJECTS", "DIALS", "THIS JOB'S REQUIREMENTS", "CHECKS", "FACTS USED · 2" are 11-12px tracked caps; below the 13px floor in the reference.
14. Match line in Job overview "0.83 bar 0.69" is unexplained; the "The maths" row says "0.83 against a bar of 0.69" but "bar" is jargon. Fix: "Your score 0.83, needed 0.69".
15. Job overview right panel at 1512 cuts the Dials radar at the bottom (Frontend/Infra labels clipped by the panel edge). Panel does not scroll visibly.
16. Title row: tiny "?" circle next to the job title and in the letter footer are two different help affordances with no label.
17. Slider rows repeat the requirement name ("Kubernetes in production" twice per card: title and slider label); drop the second.
18. 2560: Cover frame is ~1560px wide with 270px blank gutters either side and the letter is 700px wide, centred in a 1100px column.
