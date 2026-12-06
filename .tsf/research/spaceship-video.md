# Spaceship demo video: what it shows (youtu.be/3WmNLWUmcnY, 90 s, watched frame by frame 2026-12-06)

The video and key frames are local only and must not be committed (third-party footage). They live in the session scratchpad: `/private/tmp/claude-501/-Users-eshansharif-dev-projects-proximity-sensor/01d1f548-abd3-45b1-879b-530d023a4fde/scratchpad/video/`:
- `v.webm`, 360×640;
- `v.en.srt`;
- `sheet1-3.png`, one frame every 3 s;
- `f45.png` (the vector fan) and `f87.png` (realisation pins).

To get any other moment: `ffmpeg -ss <t> -i v.webm -frames:v 1 -vf "crop=360:330:0:0,scale=1080:-1" out.png`.

## Look
- **Page.** Black page. White monospace text in one column of about 60 characters. Line numbers every 5 lines in dim grey, at the far left.
- **Left rail.** Each text line has a meter: 10 small grey segments, then a short dash. The meters light up line by line; brighter and longer means more connected to what comes next. Older lines fade to dim. Beside the line numbers, small bracket glyphs with values (`1 .36`, `3 .22`, `2 .32`) mark the attention boxes and their relevance scores.
- **Attention boxes.** These are highlighted phrases in the text: a light grey fill box, for example "to listen.", "The villagers spoke of a hidden", "As she pushed", "hush. Shadows stretched". The key word inside each box is underlined. Thin straight lines run from each box to the knob.
- **Knob (playhead).** A small ⊙ circle sits at the end of the text, at the caret. Dragging it forward and back writes or rewinds the text, with fresh content from the LLM each time.

## Future vector steering (seconds 30–70)
- **Opening the menu.** Holding near the knob opens a small fan of dimension names around it (seen: tension, pace, tone, resolution, focus). These are live-generated for the story, not a fixed list.
- **The vector fan.** Choosing one opens a large semicircular arc below the text, centred under the knob, with the poles spaced along the arc. For tone the poles are airy, tender, somber and wondrous; for focus they are Elara and narrator; for tension, relaxed and strained.
  - A straight line runs from the knob to a red dot on the arc.
  - Dragging along the arc sets the direction. The pole being pointed at gets an orange filled label chip, and an orange arc segment shows the reach.
  - Distance sets the strength, shown by the rings marked 25, 50 and 75.
  - Readout under the arc: `tone: airy 75%`, `focus: narrator 75%`, `tension: very strained 60%`.
- **Parked vectors.** After release, the vector parks as a small labelled node ("tone: tender", "focus: narrator", "tension: very strained") hanging under the knob on thin lines. Up to three stay parked at once.

## Realisation (seconds 75–90)
- With three vectors parked, moving the knob writes text that is steered by all three.
- A scan runs. **Pins appear in the right margin**, each level with the sentence that realises a vector: an orange dot, a label and a confidence, for example `tone: tender 88%`, `tension: very strained 94%`, `focus: narrator 92%`.
- Thin lines connect each pin back to the knob and its vector.
- The narrator says, "we detected three sentences, each realising one vector."

## What it means for Cover
Parity means the Cover writer shows this same page on the letter. The pieces:
- the rail meters;
- boxes with underlined keywords and lines to the knob;
- the ⊙ playhead at the caret;
- a hold-to-open dimension fan whose dimensions are generated per job and letter;
- the semicircular pole arc with a strength readout;
- parked vector nodes;
- right-margin realisation pins with percentages.

The letter's dark/light theme follows the app. The layout and the motion follow this.
