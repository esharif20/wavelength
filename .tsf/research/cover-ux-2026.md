# Cover-letter steering UX: research, Dec 2026

Method: web fetches by curl, with no search engine. Status key:
- V = I read the page or abstract this session.
- K = from my background knowledge; the page was blocked or gone, so treat as unverified.
Teal (Cloudflare block), Jobscan (JS wall), Careerflow, LinkedIn help, Kickresume, the OpenAI help page and Cursor docs all failed to load.
The Cursor docs URL returned a page branded "SpaceXSI Docs", so I did not trust it.
I could not confirm the current feature sets of Teal, Kickresume, Rezi, Jobscan, LinkedIn or Careerflow.

## 1. References

| # | Reference | Control | Contextual? | Shows change | Claim verification | Status | URL |
|---|---|---|---|---|---|---|---|
| 1 | OpenAI Canvas | Highlight a span, then ask. A shortcut menu has length, reading level, polish. | Mixed. Selection is contextual; the menu is fixed. | Inline suggestions, version back-button | None | V (Oct 2024 launch post) | https://openai.com/index/introducing-canvas/ |
| 2 | Google Docs, Gemini | Select text, then Rephrase / Shorten / Elaborate / More formal / More casual. Can draft from Drive files "to add data, evidence and citations". | Fixed verbs. Source-file grounding is contextual. | Replace, with an undo-style preview | Citations to the user's files | V | https://support.google.com/docs/answer/13447609 |
| 3 | Notion AI / Agent | Prompt plus context from the page and workspace | Contextual via retrieval; the controls are prompts | Inline replace | Weak | V (partial) | https://www.notion.com/help/guides/notion-ai-for-docs |
| 4 | Grammarly | Tone detector, brand tones, per-tool generators (formal letter, paragraph rewriter) | Tone is detected from the text; the generators are fixed tools | Inline underlines and suggestion cards | None for facts | V (tool list only) | https://www.grammarly.com/ai/ai-writing-tools |
| 5 | Lex | AI feedback on a draft, re-write, Versions, comments | Feedback is derived from the draft | Versions | None | V. Lex closed to new customers. | https://lex.page |
| 6 | Cursor / Copilot inline diff | Per-hunk accept/reject, plus a prompt | Fully contextual: the diff is the control | Red/green diff, hunk by hunk | Run the tests | K, docs unverifiable | https://docs.cursor.com |
| 7 | Spaceship IDE (Chuanqi Sun, 2026) | Realtime "future vector steering". The task is decomposed into dimensions, each independently tuned and recombined. Also a focus monitor and attention lock. Runs on Cerebras and Gemini. | Intended to be derived per task | Live text re-streams at 60 FPS | None. A steering demo, not grounded. | V (README) | https://github.com/chuanqisun/spaceship |
| 8 | ABScribe (CHI 2024) | Each prompt becomes a reusable button. Variations are stored inside the text field and compared on hover. | Buttons come from the user's own prompts | In-place variation toggle | None | V (abstract: n=12, workload d=1.20) | https://arxiv.org/abs/2310.00117 |
| 9 | Luminate (CHI 2024) | The LLM generates the design-space dimensions and values for a prompt. Users pick values and get a matrix of responses. | Yes, dimensions are LLM-derived per prompt | Grid of outputs by dimension | None | V (abstract: 14 writers) | https://arxiv.org/abs/2310.12953 |
| 10 | Narrix (2026) | Drag strategies onto multi-dimensional tracks on a story arc. Block-scoped controlled generation. | Strategies are extracted from example texts | Colour-coded cues, arc view | None | V (abstract, n=12) | https://arxiv.org/abs/2604.07643 |
| 11 | SteerWrite (2026) | Training-free token-level steering for personalised co-writing. It claims less human editing effort. | n/a, it is a method | n/a | n/a | V (abstract only; no UI) | https://arxiv.org/abs/2608.06069 |
| 12 | Simplify Copilot | One-click answers "tailored" to the job description. Resume score against the JD. | JD-derived | Score, no sentence-level diff | Not shown | V (marketing page) | https://simplify.jobs/copilot |
| 13 | AI evaluators favour AI-written applications (2026) | Not a tool. A study on screening. | n/a | n/a | n/a | V (title only) | https://arxiv.org/abs/2610.41866 |

Not verified: Teal, Kickresume, Rezi, Jobscan, LinkedIn AI writer and Careerflow.
My recollection (K) is that they are mostly one-shot generators with a tone dropdown and a keyword or ATS score.
Verify before citing any of them.

Also not verified: Claude artifacts' select-and-ask behaviour, and the Activation steering UI literature. The only steering item I could check was Spaceship.

## 2. Five patterns that fit

1. Content-derived dimensions instead of fixed sliders (Luminate, Spaceship decomposition).
   - Adapt: derive the knobs per paragraph from the data. A paragraph tied to requirement "stakeholder comms" gets axes such as "which project", "how quantified", "how much company fact".
   - Each axis value is a real choice from our data: CV bullet A or B, fact 1 or 2. Not an adjective.
   - Changes the plan: replaces the tone, detail and length sliders. Tone and length become one quiet global setting.
2. Selection-scoped, in-place alternatives (Canvas highlight, ABScribe).
   - Adapt: the Cerebras rewrite (~0.3 s) produces 2-3 variants of one paragraph, held in place and flipped on hover. The slower claim checker runs after.
   - Prompts the owner types repeatedly become saved chips, as in ABScribe. Reusable and personal, so the labels are not fixed.
   - Confirms: paragraph-level rewrite. Adds: variants stay in place, so nothing is overwritten.
3. Diff-style accept/reject with a visible reason (Cursor and Copilot hunks, Canvas versions).
   - Adapt: on any change, show the swapped evidence ("bullet 3 → bullet 5") instead of only word-level red and green, plus an undo.
   - Changes the plan: "what changed" is expressed as evidence and fact swaps. Plain text diff is secondary.
4. Grounding visible at the sentence level (Docs "use your own file as a source", our hover plan).
   - Adapt: hover shows requirement, CV bullet and fact URL for each sentence. A sentence with no support gets a faint underline. The checker sets it asynchronously.
   - Confirms: source on hover. Changes: make it the default, not an opt-in, and mark ungrounded sentences without a click.
5. Structure-first control: outline and requirement cards (Narrix arc, Luminate matrix).
   - Adapt: the cards are the control surface. Adding, swapping or removing a card re-writes only its paragraph. Drag to reorder.
   - Gap cards ask one short question each. The answer is stored and becomes new evidence.
   - Confirms: the outline, the cards and gap memory. Strongest overall fit, since no commercial tool I could check does this.

## 3. Avoid

1. Fixed adjective sliders and dropdowns. Docs offers only a fixed verb list ("More formal / More casual"), Canvas a fixed menu, and Grammarly a fixed tone set.
   - Luminate's argument is that fixed, generic controls push users to converge on few ideas.
   - Our owner already calls them confusing.
2. Generation without support. Simplify and the generators I recall give one-click "tailored" text.
   - The AI-evaluator study (title only, K for contents) suggests that AI-polished applications are rewarded by AI screeners irrespective of candidate quality. That is no reason to polish further.
   - Anything the writer claims should trace to a CV bullet or a fact. Flag it or drop it.
3. A steering demo as a product. Spaceship is a conjecture demo for a future where models run at 60 FPS. It has no grounding and no verification.
   - Take the live feel and the decomposition. Do not take free-floating vector knobs, which cannot say why a sentence changed.
   - Also avoid showing many outputs at once. Luminate's grid is for ideation. A letter needs one draft with local alternatives (ABScribe's n=12 evidence is for in-place variants).

## 4. Recommended control model

1. Outline first: each paragraph is requirement → CV bullet → one fact. Edit the outline, not the prose.
2. Requirement cards (in letter / evidence unused / gap) are the main control. Add, swap, remove and reorder, with per-paragraph regeneration.
3. Each paragraph shows 2-3 axes derived from our data (which bullet, which fact, how quantified). Selecting one changes the evidence. Cerebras re-renders in ~0.3 s.
4. Variants sit in place and flip on hover. Accept or revert per paragraph.
5. Every change is described as an evidence swap ("bullet 3 → bullet 5, fact 2 added"), with a text diff on demand.
6. Every sentence hovers to its requirement, bullet and source URL. Ungrounded sentences are marked, and the slow checker upgrades the marks.
7. Gap questions are asked once and the answers saved as new evidence.
8. The owner's free-text edits become saved chips, so that labels are personal and not fixed.
9. Tone and length stay as a single small global setting, off the main surface.
10. Chat remains as an escape hatch, scoped to the selected paragraph.
