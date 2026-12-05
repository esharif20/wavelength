# Owner report, 03:50Z, live (cb8c685 / 754d899)
1. **Hold does nothing.** The owner held the knob: the hold animation played, then nothing. No fan, no text change.
   - The knob sat mid-sentence at the letter's end. The letter had stopped mid-sentence: "…which automated staining ⊙", with the "Write on" and "Endings" chips under it.
   - Fix: a hold ALWAYS opens the fan.
     - If spokes aren't cached yet, show the spokes with a filling ring and fill them as they arrive.
     - If the knob isn't at a sentence boundary, snap it to the last one and show that.
     - If the call refused or failed, show one plain line in the fan ("Nothing new to bring in here: add a gap answer"), never silence.
   - The first-open ghost demo must not be the only thing that happens.
2. **Hover lag on the knob.** Hovering the knob, "Write on" and "Endings" lags.
   - Profile the hover on a prod build at 6x CPU.
   - Likely causes: a model call, a re-render of the whole letter, or a layout read on hover. Hover must do no model call and no full re-render; p95 ≤16.7 ms.
3. **UK English.** The letter used American spelling ("specialized"). All Cover and Tailor generation must use British English (the owner said "English UK, Oxford grammar"):
   - -ise/-yse, -our, -re, "programme" (not computer program), "licence"/"license" correctly;
   - single quotation marks are fine; keep the Oxford comma.
   - Add it to the system prompts (Gemini and Cerebras), plus a local post-pass that maps common US spellings to UK, with a word list and no model. Test with fixtures.
4. Also visible: a large empty gap between paragraph 1 and paragraph 2 (~3 blank lines) and a long vertical rule at the right with a dot at the bottom. Remove the gap and check that the rule is intended.

Gate: on the live e2e account, holding the knob at the letter's end, mid-sentence, opens the fan with text within 4 s. Measure hover p95 and record a video.
