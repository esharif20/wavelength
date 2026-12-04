# Jobs page redesign (owner, 2026-12-04)
The owner said: "Why it fits looks a bit ugly… the right panel is hard to read, weirdly formatted, loads of big space underneath." They pointed at protocol-explorer-alpha.vercel.app: "properly spaced out, easy to read… easy to navigate… really cool animations. Copy it and make it better."

Read first:
- .tsf/research/protocol-explorer.md and its shots;
- .tsf/research/jobs-design.md and its shots (sound audit, critique, React Bits ports);
- .tsf/research/spaceship-gap.md (one dial surface per tab).

Copy patterns only. Its code, artwork and fonts have no licence.

## Build on the scaffold (web/src/index.css, end of file)
Use `.ov`, `.ov-eyebrow`, `.ov-title`, `.pill`, `.kv`, `.steps`/`.step`, `.expand`, `--ease-out` and `--d-*`. Extend the scaffold rather than writing one-off styles. Cover and Tailor reuse the same classes.

## Layout
- **Right panel: a Job overview.**
  - The overview recipe: company eyebrow, big title, verdict pill (Good / Stretch / Not a fit), one short line of why.
  - Then `.kv` rows: Level, Place, Work mode, Pay (PayLabel), Posted, Match.
  - Then Keep / Skip.
  - Folded sections use `.expand`. The panel's height fits its content, with no empty void.
  - Remove the duplicate verdict and the second dial radar while Steer is open.
- **Why it fits (stage):** numbered requirement rows (`.step`), each with title, its CV evidence and a status pill.
  - The "not covered" list must never tag a row "Partial". Show met, partial and missing as three distinct, labelled states.
  - Body text is 13 px or more with line-height ≥1.5. No link-blue body text.
- **Steer:** put the deltas and rank moves next to the chart (FLIP row moves with a +2/−1 chip for 1 s), and fill the 2560 px stage.
- **Cover entry:** follow jobs-design.md's proposal: a clear "Write note" primary action with a first-visit shimmer, and a typed live preview that opens the writer.
- **Motion:** ports in web/src/components/fx/ (CountUp, ShinyText, TextType, AnimatedList, FadeContent), MIT-attributed in web/NOTICE, with no new dependency. Reduced-motion turns them all off.
- **Keyboard:** J/K moves through jobs, 1/2/3 switches stage tabs, `?` shows a shortcut sheet.

## Sounds
Fill the gaps in jobs-design.md's audit through one `useSteerSound` hook on the existing `cue()` engine: spoke drag tick, release, add/remove dial, tab switch, Keep/Skip, open Cover/Tailor, and keyboard Dial steps. All of it stays gated by the header toggle.

## Verify
- `make test-web`.
- Playwright shots in sample mode at 1512 px and 2560 px, light and dark, under .tsf/review/jobs-redesign/.
- A 6x-CPU trace while dragging a spoke (60 FPS).
- Contrast: text ≥4.5:1.
- Commit on lane/search and report a ready line.
