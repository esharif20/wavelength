# Cover release 2: steering grounded in the job and the CV (Lead, 2026-12-06)

Release 1 is the Spaceship match (.tsf/briefs/spaceship-parity.md). This release makes it better than Spaceship for one specific task: writing a cover letter for a particular job, backed by your CV. The bar is control that pasting the letter, ad and CV into Claude can't give (memory: cover baseline).

**Shipping.** None of this lands on main until release 1 is pushed. Build it on your lane branch.

## Server (lane psrv)

**I1. Job-grounded dimensions.**
- `/cover/lookahead` `dims` gains up to 2 axes from the job, ahead of the catalogue picks.
- Reuse `axes_mod.cached(note)`: the job's themes, already gated on evidence.
- Each job axis looks like `{name: "emphasis", options: [<theme A>, <theme B>, ...], source: "job"}`. Its options are only themes that a CV bullet supports; gap themes never appear as options.
- Catalogue axes get `source: "catalogue"`.
- No extra model call.
- *Accept:* two sample jobs give different job axes, and no option is a gap theme.
- *Verify:* pytest.

**I2. Requirement pins.**
- `/cover/realize` accepts `reqs: true`.
- It answers, for the job's top requirements (at most 6) × the new sentences, in the same batched Decisions call: `noul` "Does sentence [i] show the candidate meets: <req>?".
- It returns `req_hits: [{req: int, i: int, p: float}]` plus `reqs: [str]` (labels of 3 words or fewer, from axes or reqs).
- *Accept:* one call per pass end, and it stays inside the existing meter.
- *Verify:* pytest with a fake Decisions client.

**I3. No invented facts in steered text.**
- After a steered `note` continuation, run a mechanical check. Any number, percentage, year, money amount or capitalised organisation name in the new text must also appear in the CV, the ad or the letter so far.
- If one doesn't, trim the continuation back to before that sentence. Emit an SSE `trimmed` event with the reason.
- *Accept:* a fake LLM that invents "40%" gets trimmed, and a CV number passes.
- *Verify:* pytest.

**I4. Evidence on pins.**
- Each `hits` and `req_hits` entry carries `evidence: {bullet_id, text ≤160}`. This is the bge top-1 CV bullet for that sentence (reuse `draws_on`), with no model call.
- *Verify:* pytest.

## Web (lane pweb, after release 1)
- **W1. Requirement pins.** Show them in the right margin under the vector pins, plus a "covers 4 of 6" count above the letter.
- **W2. Evidence on pins.** Hovering or focusing a pin shows its CV bullet. Clicking it adds that bullet as an attention box.
- **W3. Versions.** Keep the last 5 passes locally, each with its controls and leads. Show a small strip under the letter; clicking an entry restores that pass.
- **W4. Job axes first in the fan,** marked with a small "from the ad" tag.
- **W5. Trimmed notice.** A `trimmed` event shows one quiet line: "Stopped before an unsupported claim".

## The gate
- `make test-py test-web`.
- Shots in sample mode under .tsf/review/cover-improve/.
- One live e2e session with a fictional CV: requirement pins appear, and no invented number survives.
