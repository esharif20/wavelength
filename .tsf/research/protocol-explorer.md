# Protocol Explorer design study (2026-12-04)
Source: https://protocol-explorer-alpha.vercel.app/ (author "DilumSanjaya", only link is x.com/DilumSanjaya; no GitHub link on the page, no licence found). Treat as unlicensed: copy the system and ideas, never code or SVG art. Shots in `protocol-explorer/` (home-{1512,2560}-{light,dark}, sequence-1512-{light,dark}, dns-1512-light, play-frame0-3, play-dark-0-2, toggle-*, diagram-only-dark, shortcuts, cmdk). Note: 2560 shots only show the same layout scaled with more stage; the page is fixed-chrome, stage flexes.

## 1. Why the owner likes it (measured)
- One viewport, `body{overflow:hidden}`, 4 panels on a CSS grid with 11 px gutters: list 352 | stage 1fr | details 304, bottom flow 228 high, 16 px row gap. No page scroll, every panel scrolls inside itself.
- One type family (Noto Sans Mono) in a tight scale, all headings uppercase + positive tracking. Body copy is small (12 px) but line-height 1.5+ and short measure (~40 ch in the 304 px column), so it reads as spaced out.
- Right panel never leaves empty space: it is a fixed recipe (title, pill, subtitle, paragraph, 5 to 6 key/value rows) and swaps content on selection. Short protocols have 3 rows ("Step details": URL, METHOD, NEXT HOP) and the panel is allowed to end early, but the header is always the same height so it looks designed.
- Everything is one hue (blue ink on near-white / navy), meaning carried only by 4 accents (green/amber/blue/violet) and one selection red.

## 2. Design tokens (exact)
Fonts: `"Noto Sans Mono", ui-monospace, monospace`, `-webkit-font-smoothing:antialiased`, `font-synthesis:none`.
| Role | size / weight / tracking / line-height |
|---|---|
| Brand title | 27 / 800 / 2.3 px (0.085em) / 30, italic on 2nd word |
| Panel title (INTERNET PROTOCOLS) | 20 / 800 / 1.4 px (0.07em) / 26 |
| Selected item big title (HTTP) | 18-24 / 800 / 0.9 px / 21 |
| Stat number (0%) | 19 / 800 / 0.76 px / 20 |
| List row title | 14 / 800 / 0.7 px (0.05em) / 17 |
| List row subtitle | 12.6 / 500 / 0.126 px / 15.5, colour ink-muted |
| Step title (uppercase) | 12 / 800 / 0.72 px |
| Step subtitle | 12 / 500 / 0.12 px / 15 |
| Overview paragraph | 12 / 400 / ~0.1 px / 17.6 (1.47) |
| Eyebrow ("STEP 1 OF 5", labels) | 12-13 / 600-800 / 0.6-1.04 px uppercase |
| Key/value key / value | 12 / 800 uppercase / 12 / 400 |
| Chips, counts | 10-11.5 / 700-800 |
Scale: 10, 11.5, 12, 13, 14, 18, 20, 27. Weights used: 400, 500, 700, 800 only. Tracking rule: 0.05em on titles, 0.01em on prose, 0.07em on panel titles.
Colour (light / dark), CSS vars on `:root` / `:root[data-theme=dark]`:
`--ink #0032a0 / #afc4f2`; `--ink-strong #00238a / #b7c6f3`; `--ink-soft #5a73a8 / #acb8d3`; `--ink-muted #7d96c6 / #859cc9`; `--line #6f94c9 / #3c649f` (panel border); `--line-soft #e3e9f3 / #1a283e` (kv dividers); `--line-mid #c8d6ec`; `--bg #fdfdfe / #0b1020`; `--panel #fefeff / #0f1628`; `--active #1f5fe0` (both); `--green #00a86b / #00ef98`; `--amber #f8b900`; `--blue #0a78f5`; `--grey #8495b2`; violet `#7656e0`. Selected row: bg `#fdf0f0`, border `#e04b55` (dark: dark red tint), the only warm colour.
Pill ("ACTIVE"): green text `#0f9a62` on ~12% green tint, 10-11 px 800, 0.06em, leading 6 px dot, radius 2.
Shape: radius 2 px everywhere (square, technical). Border 1.1 px solid `--line` on panels, no shadows at all (`box-shadow:none`). Hairline kv rows 1.1 px `--line-soft`. Panel padding 10 12 0 13; row gaps 4 to 12; spacing scale seen: 2,3,4,5,6,7,8,9,10,11,12,14,16,20,22,24,26,36 (effectively a 4/8 base with 11 px gutter).
Stage: faint isometric diamond hatch over `--panel`, stroke one tone off the bg; illustrations are thin 1.5 px blue outline, flat light-blue facets (`#c9d8f6`-ish fills), cast shadow as a soft grey parallelogram, dashed 4-4 connector lines with arrowheads, labels in the same mono (bold name, regular IP below).

## 3. Layout recipe
1. Header (64 px): corner-bracket logo + brand, OSI layer chips (1..7, shows which layer is selected), centre search with `⌘ K` chip, 4 square 34 px icon buttons (list, bottom panel, fullscreen, shortcuts), author, language, sun/moon segmented toggle.
2. Left list: panel title, filter tabs with counts (ALL 39 / CORE 11 / APPLICATION 19 / SECURITY 9; active gets underline + filled count), rows = radio dot + title + subtitle + chevron. Selected row expands in place (grid-template-rows 0fr to 1fr, .44 s) into numbered steps: a 20 px circle with number, uppercase title, one-line subtitle, 1 px vertical connector between circles. Active step circle fills blue and spins (`step-spin`) while it plays; done steps keep a filled number.
3. Centre stage: pill tab pair top-left (NETWORK / SEQUENCE, sliding underlay `left/width .42 s ease-out`), whole stage fills the panel, content centred.
4. Right "Protocol overview": panel title bar 44 px, then big title (24 px 800) + subtitle (13) + green pill on the same row, paragraph, then kv table. Selecting a step swaps it to "Step details" with a back chip "< OVERVIEW", eyebrow "STEP 1 OF 5", big uppercase title, subtitle, paragraph, kv rows. Same skeleton, different data.
5. Bottom "Packet flow": title, colour legend, speed select, prev, PLAY (filled blue), STEP, RESET; table NO. (coloured numbered circle) / TIME / SOURCE / DEST / PROTOCOL / INFO / SIZE. Rows append as the animation reaches them; empty state "No packets on the wire yet."
6. Playing focuses the stage on the current step's device (zooms to the laptop, big label), list marks the step, right panel shows that step.

## 4. Motion (from stylesheet)
Easing tokens `--ease-out: cubic-bezier(.16,1,.3,1)`, `--ease-in: cubic-bezier(.5,0,.75,0)`, relayout `.46 s cubic-bezier(.4,0,.2,1)`.
| What | Duration / curve |
|---|---|
| Hover/selection colour (rows, buttons) | .2 to .3 s linear/ease |
| Row border+bg when selected | .25 s |
| Tab underlay slide | .42 to .55 s ease-out |
| Progress bar width | .6 s ease-out; `seg-fill` .7 s ease-out |
| `step-in` (step list reveal) | .38 s ease-out backwards, staggered |
| `step-pop` (number circle) | .42 s ease-out, `--delay` per index |
| `dot-pop` | .5 s ease-out |
| `menu-in` / `dialog-in` | .2 / .22 s ease-out (scale+fade, backdrop blur) |
| `controls-in` | .3 s, delayed by .55 x relayout |
| Layout toggles (list, bottom, fullscreen) | grid-template columns/rows .46 s; content fades after |
| `lane-flow` (packets on lane) | .55 s linear infinite; `pending-sheen` 1.6 s; caret .9 s steps(1) |
`prefers-reduced-motion` sets `animation:none!important`.

## 5. Interaction model
Shortcuts (`?` opens a 3-column sheet): Space play/pause, Right/Left step, S one packet at a time, 1-9 jump to step, `[` `]` speed, Esc back to overview; V network/sequence, D diagram-only, L list, F fullscreen, T theme; `⌘K` or `/` search, N/P next/prev protocol; packet inspector Left/Right, Esc. Search (⌘K) is a centred dialog, 600 px, results are protocols AND their steps ("QUIC STEP 3 Server Hello - Then the certificate, encrypted"), arrows + Enter, footer hint chips, backdrop blur. Layout toggles collapse list (L), bottom panel, diagram-only (D); state is animated, not snapped. Language switch (24 locales incl. RTL) and light/dark are first-class.

## 6. Where our Jobs page differs (jobs-design/why-1512.png)
1. Type: we mix a proportional sans (body) with mono labels at ~11 px, 4+ sizes with no scale; they use one family, one 8-step scale. Our Why panel has headings at 12 px uppercase, body 14 px, verdict "Strong" at ~16, tiny chips; no clear hierarchy.
2. Right panel: ours is a stack of unrelated blocks (verdict word, 2 chips, 3 folds, cover preview, buttons, dial radar clipped at the bottom, void between). Theirs is title + pill + paragraph + kv rows, fixed recipe. Our "loads of space" comes from folds that render a header with empty height and a radar that is cut off.
3. Empty stage: our Why centre uses ~60% of height; 2 wires then dead hatch below. Theirs fills the stage with a single focal illustration that zooms.
4. Left list: ours is card rows with 4 varying chip sets (STRONG, HAVE A CHANCE, KEPT, JUNIOR) at different heights; no step numbers, no subtitle line, selected card has a soft blue fill. Theirs: rigid 37 px rows, title/subtitle, chevron, red outline selection, inline expansion.
5. Panel chrome: ours has soft cards inside cards (bordered boxes in the stage, bordered cover box in the panel). Theirs: one 1.1 px border per panel, kv rows separated by hairlines, no nested boxes, no shadow.
6. Header/context: they show state (OSI layer chips, progress, play state). Ours has no persistent "where am I in the pipeline" except the LIVE dock.
7. Motion/keys: they have shortcuts, ⌘K, layout toggles; ours has none of these on Jobs.

## 7. Adopt for Wavelength
Tokens: put the table in section 2 into `web/src/styles` as `--ink/--ink-soft/--ink-muted/--line/--line-soft/--panel/--bg`, but keep our brand blue; adopt radius 2, 1.1 px borders, zero shadows, 11 px gutters, 12 / 14 / 18 / 24 type scale, tracking 0.05em on caps, weights 400/500/700/800. Use our existing mono for labels and keep ONE body face (do not mix three).
Layout mapping:
- Left, "JOBS" list: 56 px structured rows: score ring or `0.83` in a 20 px circle (their step number), COMPANY uppercase 14/800 title, role as 12.6 subtitle, chevron. One status chip max (STRONG). Selected row expands in place to the job's 4 stages (ingest, embed, route, match) like their numbered steps, each with the real ms ("Embedder - 61 ms").
- Centre stage: tab pill Steer / Why / Pipeline with sliding underlay (.42 s). Pipeline = isometric/diagram: ingest -> embedder -> router -> matcher -> you as 5 outlined nodes joined by dashed arrows, the job as a packet travelling them (lane-flow style) at real timing scaled x20; the active node enlarges with a label (their zoom-on-step). Why = same stage but the requirements-to-CV wires centred and vertically distributed, never top-heavy; scale to fill height.
- Right "JOB OVERVIEW": 44 px title bar; 24/800 job title + subtitle (company) + pill (STRONG / READY); one 12 px paragraph (the fit sentence, 3 lines max); kv rows with hairlines: COMPANY, LEVEL, PLACE, PAY, POSTED, MATCH (0.83 vs bar 0.69), CV FIT, AIM. Actions Keep / Skip / Apply as a bottom-anchored row, not mid-panel. Folds, dial radar and cover preview move out (cover becomes a button, radar lives in Steer). Selecting a requirement on Why swaps to "REQUIREMENT 2 OF 5" with back chip, same skeleton.
- Bottom: LIVE flow as their packet table: rows NO. / TIME / SOURCE / STAGE / INFO / MS, appended as events happen; PLAY/STEP/RESET + speed.
Toggles: L list, D stage only, B bottom, F fullscreen, `?` sheet, `⌘K` search over jobs AND their stages/requirements ("ML Platform Engineer - requirement 3, Kubernetes - not met"), J/K next/prev job (their N/P), 1-9 jump stage, Space play.
Animations to copy: row expand (grid 0fr to 1fr .44 s), step-pop stagger (.42 s, 40 ms), tab underlay (.42 s ease-out), progress/score bar (.6 s ease-out), relayout (.46 s cubic-bezier(.4,0,.2,1)) with content fade-in after .55x, dialog (.22 s), caret/sheen only for pending. Reduced motion: kill all.

## 8. How to exceed it
- Live data: the packet is a real job event over SSE; timings are the actual ingest/embed/route/match ms (we already have them), not a scripted demo; unmet requirements pulse amber on the diagram.
- Sound: stage arrival ticks (`step`, pitch rising along the pipe), `jobArrived` at "you", `rejected` on a miss; all gated by `cue()`.
- Accessibility beyond theirs: real ARIA roles for tablist/listbox/dialog, focus ring 2 px `--active`, 4.5:1 contrast check on ink-muted (their #7d96c6 on #fefeff is ~3:1, fails), aria-live for the focused stage, 12 px floor is too small for our owner: use 13 px body.
- Scores as numbers: count-up on match, met/unmet segments, rank delta when Steer changes.
- Shared-element morph from list row to overview title on selection; FLIP on re-rank.
