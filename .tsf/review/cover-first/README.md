# Cover first screen (final-3 F1 F5 F6 F7; quick wins 3 4 6 8)

Screenshots come from the sample mock, at 1512x982 and 1280x800:
- `*-1-open-drafting.png`: Cover opens straight into the writer, already drafting. There is no pre-screen, no Write button and no hint sentence.
- `*-2-autoplay.png`: untouched, the knob reads forward at 7 words a second. Any press or key on it stops that.
- `*-3-own-model-menu.png`: the own-model tools sit in one "Own model" menu. They include Copy for Claude/ChatGPT, Set your prompt, Tone spider, the paste box and Check claims. Every label is three words or fewer, and the explanation sits behind "?". Esc closes the menu only.

Other changes:
- **HUD:** the type is 12 px, the tray 11 px in ink-2, and latency shows in `--hot` while streaming.
- **Knob:** the hit area is 28 px, from a child span around the 14 px knob.
- **Page:** centred, with 3 spare lines instead of 8 and a 300 px floor instead of 460.

## 60 FPS (6x CPU, sample mock, three runs; load average 5 to 6)

| Step | Slow frames (over 16.7 ms) | Max |
|---|---|---|
| Open Cover + 3 s of draft and autoplay | 5, 6, 11 (was 14 to 17 before the sound fixes) | 83 to 233 ms (was 250 to 350) |
| Knob drag | 0 to 2 | 33 ms |
| Pull | 0 to 1 | 33 ms |
| Future knob | 3 to 5 (one run had a 717 ms outlier) | 33 ms |

What moved:
1. **Sound graph:** making it (AudioContext plus reverb) took about 290 ms at 6x in the frame that mounted the writer. It is now made in idle time after the page's first gesture, with the reverb's room set in a later idle step.
2. **Hold sweep:** its seven voices are built ahead, in a small idle-refilled spare pool (`lib/sound/engine.ts` prewarm).

Not met:
- **Opening Cover:**
  - one 83 to 233 ms frame, in React's render of the writing layout;
  - the in-page mock server, about 90 ms (MSW, not in production);
  - `useFlip` reading `offsetTop` and computed style, about 40 ms (InboxView, t1fq).
- **The spawn frame at about 650 ms:** one 33 to 50 ms frame, still there with the hold sweep pre-built.
