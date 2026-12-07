// Cover feel gate (.tsf/briefs/cover-feel-1206.md, cover-feel-3.md: vectors open on a double press, then hold): in sample mode on the mock site, shots under .tsf/review/cover-feel/
// with checks: A the centred stage (1512 px; the 390 px phone view, where the writer is not offered), B a stored letter
// written on from the knob (three frames), C a hold opening the vector fan.
//
//   SITE=http://localhost:5173 node qa/cover-feel.mjs     # a running dev or preview server of web/ (mock.html)
//   REFUSE=1 SITE=... node qa/cover-feel.mjs               # cover feel 3: the owner's live conditions, every
//                                                          # /cover/lookahead refused with 429 fast_unavailable
//
// Exit code 1 when a check fails.
import { chromium } from "playwright-core";
import { execSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { dirname, join } from "node:path";

const site = process.env.SITE ?? "http://localhost:5173";
const root = dirname(execSync("git rev-parse --path-format=absolute --git-common-dir").toString().trim());
const REFUSE = process.env.REFUSE === "1";
const OUT = process.env.OUT ?? join(root, ".tsf/review/cover-feel-3", REFUSE ? "refused" : "normal");
mkdirSync(OUT, { recursive: true });
const fails = [];
const check = (ok, what) => { if (!ok) fails.push(what); console.log(ok ? "ok  " : "FAIL", what); };

const b = await chromium.launch({ channel: "chrome" });
const seeded = () => { for (const [k, v] of [["wl.cover.demo", "seen"], ["wl.cover.nudged", "1"], ["wl.sp.nudged", "1"], ["wl.cover.tour", "done"]]) localStorage.setItem(k, v); };

async function openPage(width, height) {
  const pg = await b.newPage({ viewport: { width, height: height ?? (width < 700 ? 844 : 982) } });
  pg.on("pageerror", (e) => fails.push(`page error: ${e.message.slice(0, 80)}`));
  await pg.addInitScript(seeded);
  // Refused: the live parity path (not sample mode, which simulates it) over the mock api, the look-ahead refused.
  await pg.goto(`${site}/mock.html?${REFUSE ? "lookahead=refused" : "jobs=sample"}&full=1&theme=light#/jobs`);
  await pg.waitForTimeout(2500);
  return pg;
}
const box = (pg, s) => pg.evaluate((s) => { const e = document.querySelector(s); if (!e) return null; const r = e.getBoundingClientRect(); return { l: r.left, r: r.right, t: r.top, b: r.bottom }; }, s);
const shownWords = (pg) => pg.evaluate(() => (document.querySelector(".sp-text")?.textContent ?? "").split(/\s+/).filter(Boolean).length);

/**
 * Waits for the first letter to be on the page and shows all of it: a stored letter waits at its start for the owner
 * (cover feel 2 C), so the knob is taken to its end (End) when nothing is shown past the header.
 */
async function wholeLetter(pg) {
  const knob = pg.locator(".sp-main").first();
  for (let last = -1, i = 0; i < 60; i++) {
    const n = await shownWords(pg);
    const busy = await knob.evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
    if (!busy && i > 0 && (n === 0 || n === last)) { if (n > 0) return; await knob.focus(); await pg.keyboard.press("End"); }
    last = n; await pg.waitForTimeout(n ? 1000 : 400);
  }
}

// Cover feel 3 G (premium polish): box lines in ink-2, the rail flashing the segments a pass changes, the rail's box
// ledger (bracket, rank and relevance) for the automatic boxes, the pins' 600 ms glide, and one accent.
async function polishCheck() {
  const pg = await openPage(1512);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  const knob = pg.locator(".sp-main").first();
  await knob.waitFor({ timeout: 15000 });
  await pg.evaluate(() => {
    window.__flash = 0;
    new MutationObserver((ms) => { for (const m of ms) if (m.target.hasAttribute(m.attributeName)) window.__flash++; })
      .observe(document.body, { subtree: true, attributes: true, attributeFilter: ["data-gained", "data-lost"] });
  });
  await wholeLetter(pg);
  await knob.focus();
  await pg.keyboard.press("End");
  const total = await shownWords(pg);
  for (let i = 0; i < Math.floor(total * 0.6); i++) await pg.keyboard.press("ArrowLeft");
  await knob.evaluate((k) => k.scrollIntoView({ block: "center" }));
  let g = {};
  for (let i = 0; i < 20; i++) {
    await pg.waitForTimeout(500);
    g = await pg.evaluate(() => {
      const probe = (v) => { const p = document.createElement("i"); p.style.color = v; document.querySelector(".sp").append(p); const c = getComputedStyle(p).color; p.remove(); return c; };
      const rail = document.querySelector(".sp-rail");
      const auto = document.querySelector(".sp-attention-auto-links");
      return {
        flash: window.__flash,
        brackets: rail?.querySelectorAll(".bracket").length ?? 0,
        ledger: [...(rail?.querySelectorAll(".kw") ?? [])].map((e) => e.textContent.trim()).filter(Boolean),
        lineInk: !!auto?.getAttribute("d") && getComputedStyle(auto).stroke === probe("var(--ink-2)"),
        hotFlash: (() => { const c = rail?.querySelector(".meter i"); if (!c) return false; c.setAttribute("data-gained", ""); const bg = getComputedStyle(c).backgroundColor; c.removeAttribute("data-gained"); return bg === probe("var(--hot)"); })(),
      };
    });
    if (g.brackets && g.lineInk && g.ledger.some((t) => /^\d\s*\.\d\d$/.test(t))) break;
  }
  const glide = await pg.evaluate(() => {
    const k = document.createElement("button"); k.className = "knob future"; k.setAttribute("data-parked", "");
    document.querySelector(".sp-layer").append(k);
    const t = getComputedStyle(k); const out = `${t.transitionProperty}|${t.transitionDuration}`; k.remove(); return out;
  });
  const sel = await pg.evaluate(() => { const r = document.createRange(); r.selectNodeContents(document.querySelector(".sp-text")); getSelection().addRange(r); return getComputedStyle(document.querySelector(".sp-text"), "::selection").backgroundColor; });
  await pg.evaluate(() => getSelection().removeAllRanges());
  await pg.screenshot({ path: join(OUT, "g-polish.png") });
  console.log(`     G flashes ${g.flash}, brackets ${g.brackets}, ledger ${g.ledger.join(" ")}, glide ${glide}, selection ${sel}`);
  check(g.lineInk, "G1 every box's keyword links to the knob in ink-2");
  check(g.flash > 0 && g.hotFlash, "G2 the rail flashes the segments a pass gains or loses, in the accent");
  check(g.brackets > 0 && g.ledger.some((t) => /^\d\s*(\.\d\d|··|\.\.)$/.test(t)), "G3 the rail shows each box's bracket, rank and relevance");
  check(/translate/.test(glide) && /0\.6s/.test(glide), "G4 a parked label glides to its line over 600 ms");
  check(!/59, 130, 246|0, 120, 215|181, 195, 222/.test(sel), "G5 no native selection blue on the letter");
  // The controls are Spaceship's (owner override; Lead: the Cover-only ones move to the toolbar): a right-click or a
  // hover on the letter opens nothing, and the toolbar's Lock locks the sentence at the knob.
  const word = await pg.evaluate(() => { const n = document.querySelector(".sp-text").firstChild; const r = document.createRange(); r.setStart(n, 20); r.setEnd(n, 24); const b = r.getClientRects()[0]; return { x: b.left + 2, y: b.top + b.height / 2 }; });
  await pg.mouse.move(word.x, word.y); await pg.waitForTimeout(500);
  const hoverTools = await pg.locator(".sp-tools").count();
  await pg.mouse.click(word.x, word.y, { button: "right" }); await pg.waitForTimeout(300);
  const menu = await pg.locator('[role="menu"]').count();
  const bar = pg.getByRole("toolbar", { name: "Sentence tools" });
  await knob.focus(); await pg.keyboard.press("End"); await pg.keyboard.press("ArrowLeft"); await pg.waitForTimeout(200);
  await bar.getByRole("button", { name: "Lock" }).click(); await pg.waitForTimeout(200);
  const locked = await bar.getByRole("button", { name: "Unlock" }).count();
  await pg.screenshot({ path: join(OUT, "g-toolbar-lock.png") });
  if (locked) await bar.getByRole("button", { name: "Unlock" }).click();
  check(!hoverTools && !menu, `controls: nothing opens on the letter by hover or right-click (tools ${hoverTools}, menu ${menu})`);
  check(locked === 1, "controls: the toolbar's Lock locks the sentence at the knob");
  await pg.close();
}

// ONLY=3d, 3e, 3g or bar: just the cover feel 3 layout (D), trace (E), polish (G) or toolbar checks, for a quick loop.
if (["3d", "3e", "3g", "bar"].includes(process.env.ONLY)) {
  if (process.env.ONLY === "bar") { for (const width of [1280, 1440, 1512]) await toolbarCheck(width); }
  else if (process.env.ONLY === "3d") { await layoutCheck(1280, 720); await layoutCheck(1512, 900); }
  else if (process.env.ONLY === "3g") await polishCheck();
  else await traceCheck();
  await b.close();
  console.log(fails.length ? `\n${fails.length} failed` : "\nall passed");
  process.exit(fails.length ? 1 : 0);
}

// A: the centred stage, on the first letter once written.
const pg = await openPage(1512);
await pg.getByRole("button", { name: "Write note" }).first().click();
await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
await wholeLetter(pg);
const sp = await box(pg, ".sp"), text = await box(pg, ".sp-text"), head = await box(pg, ".sp-head"), rail = await box(pg, ".sp-rail"), aside = await box(pg, ".sp-aside");
const mid = (x) => (x.l + x.r) / 2;
check(Math.abs(mid(text) - mid(sp)) <= 2, `A text column centred in the panel (text ${Math.round(mid(text))}, panel ${Math.round(mid(sp))})`);
check(Math.abs(head.l - text.l) <= 2 && Math.abs(head.r - text.r) <= 2, "A the head row takes the text's column");
check(Math.abs((text.l - sp.l) - (sp.r - text.r)) <= 2, `A gutters equal (${Math.round(text.l - sp.l)} and ${Math.round(sp.r - text.r)} px)`);
check(rail.r <= text.l && aside.l >= text.r, "A rail left of the text, map right of it");
await pg.screenshot({ path: join(OUT, "a-stage-1512.png") });

// C (cover feel 2): close and open again with the seen flag and the hint cleared. The stored letter waits: the header
// shows, the knob sits at the body's start with nothing past it, and the knob pulses with "Drag ⊙ to write · double-press and hold for a vector".
// ▶ Write plays it on at stream pace (three frames); pressing again pauses; the hint is gone after the first play.
await pg.getByRole("button", { name: "Close and show the list" }).click();
await pg.waitForTimeout(800);
await pg.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith("wl.cover.seen.") || k === "wl.cover.writehint") localStorage.removeItem(k); });
await pg.getByRole("button", { name: "Write note" }).first().click();
await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
await pg.waitForTimeout(1500);
const waiting = await shownWords(pg);
const hint = await pg.evaluate(() => ({ text: document.querySelector(".sp-writehint")?.textContent ?? "", pulse: !!document.querySelector(".sp-main[data-writehint]"), chip: document.querySelector('[data-chip="write"]')?.hidden === false, autoplay: !!document.querySelector(".sp-main[data-autoplay]") }));
const header = await pg.locator('[data-testid="cover-header"]').textContent();
await pg.screenshot({ path: join(OUT, "c-first-open-hint.png") });
check(/Dear/.test(header ?? ""), "C the header and greeting show at once");
check(waiting === 0 && !hint.autoplay, `C nothing writes by itself (${waiting} words after 1.5 s)`);
check(hint.text === "Drag ⊙ to write · double-press and hold for a vector" && hint.pulse, "C the knob pulses with the first-time hint");
check(hint.chip, "C a ▶ Write chip is offered");
// Lead review: on the empty body the map's "Why here" pin and its rows do not overlap, nor do the rows each other.
const mapOverlap = await pg.evaluate(() => {
  const rs = [...document.querySelectorAll(".sp-reqmap > .rm-pin, .sp-reqmap > .rm-row")].map((e) => e.getBoundingClientRect()).filter((r) => r.height);
  return rs.some((a, i) => rs.some((b, j) => i < j && a.left < b.right && b.left < a.right && a.top < b.bottom - 1 && b.top < a.bottom - 1));
});
check(!mapOverlap, "C the requirement map's pin and rows do not overlap on an empty body");
await pg.locator('[data-chip="write"]').click();
const frames = [];
for (const [k, at] of [[1, 150], [2, 500], [3, 1100]]) {
  await pg.waitForTimeout(at - (frames.at(-1)?.at ?? 0));
  frames.push({ at, words: await shownWords(pg) });
  await pg.screenshot({ path: join(OUT, `c-writing-${k}.png`) });
}
console.log("     ▶ Write: words shown at", frames.map((f) => `${f.at} ms: ${f.words}`).join(", "));
check(frames[0].words < frames[1].words && frames[1].words < frames[2].words, "C ▶ Write writes the body on (words grow frame by frame)");
check(!(await pg.locator(".sp-writehint").count()), "C the hint is gone after the first play");
await pg.locator('[data-chip="write"]').click();
const pausedAt = await shownWords(pg);
await pg.waitForTimeout(600);
const stillAt = await shownWords(pg);
check(stillAt - pausedAt <= 1, `C pressing again pauses (${pausedAt} → ${stillAt})`);
// Dragging forward writes on from the cache; dragging back rewinds.
const kb0 = await pg.locator(".sp-main").first().boundingBox();
const tb = await box(pg, ".sp-text");
await pg.mouse.move(kb0.x + kb0.width / 2, kb0.y + kb0.height / 2);
await pg.mouse.down();
await pg.mouse.move(tb.r - 4, kb0.y + kb0.height / 2 + 60, { steps: 8 });
const dragged = await shownWords(pg);
await pg.mouse.move(tb.l + 40, kb0.y + kb0.height / 2 - 30, { steps: 8 });
const rewound = await shownWords(pg);
await pg.mouse.up();
console.log(`     drag: ${stillAt} → ${dragged} forward → ${rewound} back`);
check(dragged > stillAt && rewound < dragged, "C dragging forward writes on, dragging back rewinds");
await pg.locator(".sp-main").first().focus();
await pg.keyboard.press(" ");
let settled = await shownWords(pg);
for (let i = 0; i < 20; i++) { await pg.waitForTimeout(500); const n = await shownWords(pg); if (n === settled) break; settled = n; }
check(settled > frames[2].words, `C Space plays it on to the end (${settled} words)`);
// Opened again the same day: shown whole at once.
await pg.getByRole("button", { name: "Close and show the list" }).click();
await pg.waitForTimeout(600);
await pg.getByRole("button", { name: "Write note" }).first().click();
await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
await pg.waitForTimeout(150);
const again = await shownWords(pg);
console.log("     reopened:", again, "of", settled, await pg.evaluate(() => Object.entries(localStorage).filter(([k]) => k.startsWith("wl.cover.seen.")).map((e) => e.join("=")).join(" ")));
check(again === settled, "C seen today: shown whole at once, the knob at the end");

// Cover feel 3 A: a single press and a pause, then a drag, scrubs the letter: no fan, no page text selected. A double
// press, the second held, opens the vector fan (upstream's gesture).
await pg.locator(".sp-main").first().evaluate((k) => k.scrollIntoView({ block: "center" }));
await pg.waitForTimeout(300);
{
  const k0 = await pg.locator(".sp-main").first().boundingBox();
  const cx = k0.x + k0.width / 2, cy = k0.y + k0.height / 2;
  const before = await shownWords(pg);
  await pg.mouse.move(cx, cy);
  await pg.mouse.down();
  await pg.waitForTimeout(600);
  // A choosing knob (no data-tuned) is an open fan; knobs already tuned on this letter are not.
  const choosing = () => pg.locator(".sp-layer > .knob.future:not([data-tuned])").count();
  const fanAfterPause = await choosing();
  await pg.mouse.move(cx - 200, cy - 60, { steps: 10 });
  const scrubbed = await shownWords(pg);
  const selected = await pg.evaluate(() => getSelection()?.toString() ?? "");
  await pg.screenshot({ path: join(OUT, "a-press-pause-drag.png") });
  await pg.mouse.up();
  check(!fanAfterPause && !(await choosing()), "A press, pause 600 ms, drag: the fan stays closed");
  check(scrubbed < before, `A the drag scrubs the letter (${before} → ${scrubbed} words)`);
  check(!selected, `A no page text is selected by the knob drag${selected ? `: "${selected.slice(0, 40)}"` : ""}`);
  // Back to the end for the fan checks.
  await pg.locator(".sp-main").first().focus();
  await pg.keyboard.press("End");
  await pg.waitForTimeout(400);
}
const kb = await pg.locator(".sp-main").first().boundingBox();
await pg.mouse.move(kb.x + kb.width / 2, kb.y + kb.height / 2);
await pg.mouse.down();
await pg.mouse.up();
await pg.waitForTimeout(80);
await pg.mouse.down();
await pg.waitForTimeout(900);
await pg.mouse.move(kb.x + kb.width / 2 + 30, kb.y + kb.height / 2 + 40, { steps: 6 });
await pg.waitForTimeout(1200);
const fan = await pg.evaluate(() => ({ knob: !!document.querySelector(".knob.future"), hud: document.querySelector(".sp-hud")?.textContent ?? "", page: document.body.textContent ?? "" }));
await pg.screenshot({ path: join(OUT, "c-hold-vector-fan.png") });
// Lead review of the fan: nothing of it off the panel, no requirement pin or map row beside its labels, and the rows
// under the letter on top of its backdrop.
const overlap = await pg.evaluate(() => {
  const box = (e) => e.getBoundingClientRect();
  const hit = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
  const sp = box(document.querySelector(".sp"));
  const texts = [...document.querySelectorAll(".sp-hud text")].map((t) => ({ t: t.textContent, b: box(t) }));
  const off = texts.filter(({ b }) => b.width && (b.left < sp.left - 1 || b.right > sp.right + 1)).map(({ t }) => t);
  const visible = (e) => getComputedStyle(e).visibility !== "hidden" && box(e).width > 0;
  const pins = [...document.querySelectorAll(".req-pin")].filter(visible);
  const pinsUnder = pins.filter((p) => texts.some(({ b }) => hit(box(p), b)) || [...p.querySelectorAll("span")].some((l) => texts.some(({ b }) => hit(box(l), b)))).map((p) => p.textContent);
  const aside = document.querySelector(".sp-aside");
  const asideShown = !!aside && visible(aside);
  // The backdrop takes no pointer: let it, then ask what is on top of each row's words.
  const hud = [...document.querySelectorAll(".sp-hud, .sp-hud *")];
  hud.forEach((e) => (e.style.pointerEvents = "auto"));
  const covered = [];
  for (const row of document.querySelectorAll(".sp-flagline, .sp-versions, .sp-trimmed, .sp-signoff")) {
    const range = document.createRange();
    range.selectNodeContents(row);
    for (const r of range.getClientRects()) for (let x = r.left + 2; x < r.right; x += 6) {
      const top = document.elementFromPoint(x, r.top + r.height / 2);
      if (top && !row.contains(top) && top.closest(".sp-hud")) { covered.push(row.className.split(" ")[0]); break; }
    }
  }
  hud.forEach((e) => (e.style.pointerEvents = ""));
  return { off, pinsUnder, pinsShown: pins.length, asideShown, covered: [...new Set(covered)] };
});
check(!overlap.off.length, `C fan labels and readout inside the panel${overlap.off.length ? `: ${overlap.off.join(" | ")}` : ""}`);
check(!overlap.pinsShown && !overlap.pinsUnder.length && !overlap.asideShown, `C no requirement pin or map row while the fan chooses (${overlap.pinsShown} pins, map ${overlap.asideShown ? "shown" : "hidden"})`);
check(!overlap.covered.length, `C rows under the letter not covered by the fan${overlap.covered.length ? `: ${overlap.covered.join(", ")}` : ""}`);
await pg.mouse.up();
check(fan.knob, "A a double press, then hold, opens a vector knob");
check(!/Finding spokes/.test(fan.page), "C no \"Finding spokes…\"");
console.log("     fan hud:", fan.hud.slice(0, 160));
await pg.close();

// Cover feel 2 A: a hold opens the fan below the knob's line. With the knob mid-letter and at the end, at 1512 and
// 1280 px: no fan element over a letter line above the knob or the header, the sign-off moved down to make room
// while it is open and back on close, and the readout never says a percentage beside "neutral".
async function fanBelow(pg, where, width) {
  const knob = pg.locator(".sp-main").first();
  // A steer from the run before may still be writing: the knob would move under the held pointer.
  for (let i = 0; i < 30 && (await knob.evaluate((k) => k.hasAttribute("data-generating"))); i++) await pg.waitForTimeout(500);
  await knob.focus();
  await pg.keyboard.press("End");
  if (where === "mid") { const n = await shownWords(pg); for (let i = 0; i < Math.floor(n / 2); i++) await pg.keyboard.press("ArrowLeft"); }
  await knob.evaluate((k) => k.scrollIntoView({ block: "center" }));
  await pg.waitForTimeout(700);
  const signBefore = await box(pg, ".sp-signoff");
  const kb = await knob.boundingBox();
  const cx = kb.x + kb.width / 2, cy = kb.y + kb.height / 2;
  await pg.mouse.move(cx, cy);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(80); await pg.mouse.down();
  await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 20, cy + 45, { steps: 6 });
  await pg.waitForTimeout(1200);
  const measure = () => pg.evaluate((cy) => {
    const text = document.querySelector(".sp-text");
    const lh = parseFloat(getComputedStyle(text).lineHeight) || 24;
    const lineTop = cy - lh / 2;
    const range = document.createRange();
    range.selectNodeContents(text);
    const lines = [...range.getClientRects()].filter((r) => r.width && r.bottom <= lineTop + 1);
    const head = document.querySelector('[data-testid="cover-header"]');
    if (head) lines.push(head.getBoundingClientRect());
    const hit = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
    const fan = [...document.querySelectorAll(".sp-hud > *")].map((e) => ({ e, r: e.getBoundingClientRect() })).filter(({ r }) => r.width || r.height);
    const over = fan.filter(({ r }) => lines.some((l) => hit(r, l))).map(({ e }) => e.dataset.role ?? e.tagName + ":" + (e.textContent ?? "").slice(0, 24));
    return { over, parts: fan.length, backdrop: !!document.querySelector('.sp-hud [data-role="backdrop"]'), readout: document.querySelector(".sp-hud [data-readout]")?.textContent ?? "", lines: lines.length };
  }, cy);
  const choosing = await measure();
  const signOpen = await box(pg, ".sp-signoff");
  // Let go back on the knob: nothing chosen, the fan closes and the page returns (a steer would rewrite the letter).
  await pg.mouse.move(cx, cy, { steps: 4 });
  await pg.mouse.up();
  await pg.waitForTimeout(600);
  const signAfter = await box(pg, ".sp-signoff");
  const left = await pg.evaluate(() => [...document.querySelectorAll(".sp-layer > .knob.future")].filter((k) => !k.hasAttribute("data-tuned")).length);
  check(!left, `${where} ${width}: a hold let go on the knob leaves no choosing knob behind (${left})`);
  if (process.env.DEBUG) console.log("     after close:", await pg.evaluate(() => ({ fan: document.querySelector(".sp-page")?.hasAttribute("data-fan"), knobs: [...document.querySelectorAll(".sp-layer > .knob.future")].map((k) => [k.textContent, k.hasAttribute("data-tuned"), k.hasAttribute("data-dragging"), k.style.translate, k.matches(":hover")]), hud: document.querySelectorAll(".sp-hud > *").length, h: document.querySelector(".sp-page")?.style.height })));
  // Held again and carried through the gate: a dimension is chosen and tuned straight down (its middle reads neutral).
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(80); await pg.mouse.down();
  await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 20, cy + 45, { steps: 6 });
  await pg.waitForTimeout(900);
  await pg.mouse.move(cx, cy + 170, { steps: 8 });
  await pg.waitForTimeout(400);
  const tuning = await measure();
  await pg.screenshot({ path: join(OUT, `a-fan-${where}-${width}.png`) });
  await pg.mouse.up();
  await pg.waitForTimeout(600);
  await pg.mouse.move(5, 5);
  const got = { ...tuning, over: [...choosing.over, ...tuning.over], parts: Math.min(choosing.parts, tuning.parts), backdrop: choosing.backdrop || tuning.backdrop };
  const tag = `A ${where} ${width}`;
  console.log(`     ${tag}: ${got.parts} fan parts, ${got.lines} lines above, readout "${got.readout}", sign-off ${signBefore?.t | 0} → ${signOpen?.t | 0} → ${signAfter?.t | 0}`);
  check(got.parts > 0, `${tag}: the hold opened a fan`);
  check(!got.over.length, `${tag}: no fan element over a line above the knob${got.over.length ? `: ${got.over.join(", ")}` : ""}`);
  check(!got.backdrop, `${tag}: no backdrop blocks`);
  check(!/neutral\s*\d/.test(got.readout) && !/midway/.test(got.readout), `${tag}: no percentage beside neutral`);
  if (signBefore && signOpen && signAfter) {
    check(signOpen.t >= signBefore.t, `${tag}: the sign-off makes room (not pulled up)`);
    check(Math.abs(signAfter.t - signBefore.t) <= 2, `${tag}: the sign-off returns on close`);
  }
}
for (const width of [1512, 1280]) {
  const p2 = await openPage(width);
  await p2.getByRole("button", { name: "Write note" }).first().click();
  await p2.locator(".sp-main").first().waitFor({ timeout: 15000 });
  await wholeLetter(p2);
  for (const where of ["mid", "end"]) await fanBelow(p2, where, width);
  await p2.close();
}

// Cover feel 2 B: at rest the look-ahead's phrases are boxed on their own (light shade, keyword underlined, links to
// the knob); a steered pass underlines the words it changed (fading), and a realised vector tints its sentence.
{
  const pg = await openPage(1512);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  const knob = pg.locator(".sp-main").first();
  await knob.waitFor({ timeout: 15000 });
  await wholeLetter(pg);
  await knob.focus();
  await pg.keyboard.press("End");
  const total = await shownWords(pg);
  for (let i = 0; i < Math.floor(total * 0.7); i++) await pg.keyboard.press("ArrowLeft");
  await knob.evaluate((k) => k.scrollIntoView({ block: "center" }));
  const hl = (name) => pg.evaluate((n) => CSS.highlights.get(n)?.size ?? 0, name);
  let auto = 0;
  for (let i = 0; i < 20 && !auto; i++) { await pg.waitForTimeout(500); auto = await hl("attention-auto"); }
  const autoWords = await hl("attention-word-auto");
  const autoLinks = await pg.evaluate(() => document.querySelector(".sp-attention-auto-links")?.getAttribute("d") ?? "");
  const own = await hl("attention-shade-1");
  console.log(`     B auto boxes: ${auto} shaded, ${autoWords} keywords, own boxes ${own}`);
  await pg.screenshot({ path: join(OUT, "b-auto-boxes.png") });
  check(auto > 0 && autoWords > 0, "B the knob at rest boxes the look-ahead's phrases on its own");
  check(autoLinks.length > 0, "B lines run from the automatic boxes to the knob");
  check(own === 0, "B automatic boxes are not the owner's (they do not steer)");

  await pg.close();
}

/**
 * Cover feel 3 (Lead): the leader segments (to vector labels, the tuned vector, and the trace's labels) that cross a
 * word's box on the page. Each path's coordinates are the SVG's; a word box is a pixel inside its glyphs.
 */
function leadersOverText(pg) {
  return pg.evaluate(() => {
  const svg = document.querySelector(".sp-links"), text = document.querySelector(".sp-text");
  if (!svg || !text?.firstChild) return { segments: 0, over: [] };
  const o = svg.getBoundingClientRect();
  const segs = [...svg.querySelectorAll(".sp-future-links, .sp-tuned-link:not([data-choosing]), .sp-trace-links[data-on]")]
    .flatMap((p) => [...(p.getAttribute("d") ?? "").matchAll(/M([-\d.e]+),([-\d.e]+)L([-\d.e]+),([-\d.e]+)/g)]
      .map((m) => ({ kind: p.getAttribute("class"), a: { x: o.left + +m[1], y: o.top + +m[2] }, b: { x: o.left + +m[3], y: o.top + +m[4] } })));
  const node = text.firstChild, t = node.textContent, words = [];
  for (const m of t.matchAll(/\S+/g)) {
    const r = document.createRange(); r.setStart(node, m.index); r.setEnd(node, m.index + m[0].length);
    for (const b of r.getClientRects()) if (b.width > 2) words.push({ w: m[0], l: b.left + 1, r: b.right - 1, t: b.top + 1, b: b.bottom - 1 });
  }
  const hits = (a, b, k) => {
    let e = 0, x = 1; const dx = b.x - a.x, dy = b.y - a.y;
    for (const [p, q] of [[-dx, a.x - k.l], [dx, k.r - a.x], [-dy, a.y - k.t], [dy, k.b - a.y]]) {
      if (p === 0) { if (q < 0) return false; continue; }
      const u = q / p; if (p < 0) e = Math.max(e, u); else x = Math.min(x, u); if (e > x) return false;
    }
    return x > e;
  };
  const over = segs.flatMap((s) => words.filter((k) => hits(s.a, s.b, k)).map((k) => `${s.kind}: ${k.w}`));
  return { segments: segs.length, over };
  });
}

/** Opens the first letter at 1512, puts the knob `frac` of the way in, and steers: a held vector carried out and let go. */
async function steered(frac) {
  const pg = await openPage(1512);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  const knob = pg.locator(".sp-main").first();
  await knob.waitFor({ timeout: 15000 });
  await wholeLetter(pg);
  await knob.focus();
  await pg.keyboard.press("End");
  const total = await shownWords(pg);
  for (let i = 0; i < Math.floor(total * (1 - frac)); i++) await pg.keyboard.press("ArrowLeft");
  await knob.evaluate((k) => k.scrollIntoView({ block: "center" }));
  await pg.waitForTimeout(700);
  const kb = await knob.boundingBox();
  const cx = kb.x + kb.width / 2, cy = kb.y + kb.height / 2;
  await pg.mouse.move(cx, cy); await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(80); await pg.mouse.down(); await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 20, cy + 45, { steps: 6 }); await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 120, cy + 190, { steps: 8 }); await pg.waitForTimeout(300);
  await pg.mouse.up();
  await pg.mouse.move(5, 5);
  // Settled: not writing for two reads in a row (on the live path a replaced pass and the next leave a gap between them).
  for (let i = 0, idle = 0; i < 60; i++) {
    await pg.waitForTimeout(500);
    idle = (await knob.evaluate((k) => k.hasAttribute("data-generating"))) ? 0 : idle + 1;
    if (i > 3 && idle >= 3) break;
  }
  await knob.focus();
  return pg;
}
const ghostNow = (pg) => pg.evaluate(() => [4, 3, 2, 1].map((l) => CSS.highlights.get(`steer-ghost-${l}`)?.size ?? 0));
{
  // The steered pass shown at once: the words it changed are underlined, then fade (a pin would rewrite the rest
  // unsteered, so the pass is read before any sentence is scored).
  const pg = await steered(0.4);
  // Read at the end of the letter; on the live path the last pass may still be landing, so read for up to 3 s.
  let ghost = [0, 0, 0, 0];
  for (let i = 0; i < 12 && !ghost.some(Boolean); i++) {
    await pg.keyboard.press("End");
    await pg.waitForTimeout(250);
    ghost = await ghostNow(pg);
  }
  await pg.screenshot({ path: join(OUT, "b-post-steer.png") });
  console.log(`     B after the steer: changed runs by fade step ${ghost.join("/")}`);
  check(ghost.reduce((a, b) => a + b, 0) > 0, "B the steered pass's changed words are underlined");
  await pg.waitForTimeout(4600);
  const left = (await ghostNow(pg)).reduce((a, b) => a + b, 0);
  check(left === 0, `B the changed-word underline fades within about 4 s (${left} left)`);
  await pg.close();
}
{
  // Read on a few words at a time: the realisation scores the sentence under the knob and pins a vector beside one,
  // tinting it (the sample's confidences are random).
  const pg = await steered(0.3);
  const tintCount = () => pg.evaluate(() => [0, 1, 2].reduce((n, i) => n + (CSS.highlights.get(`vector-tint-${i}`)?.size ?? 0), 0));
  let tint = 0;
  for (let step = 0; step < 30 && !tint; step++) {
    for (let i = 0; i < 6; i++) await pg.keyboard.press("ArrowRight");
    await pg.waitForTimeout(700);
    tint = await tintCount();
  }
  const pinTint = await pg.evaluate(() => document.querySelector(".future[data-pinned]")?.dataset.tint);
  await pg.screenshot({ path: join(OUT, "b-vector-tint.png") });
  console.log(`     B tinted sentences ${tint}, pin colour slot ${pinTint}`);
  check(tint > 0 && pinTint !== undefined, "B a realised vector tints its sentence, in its pin's colour slot");
  // Lead review: a pin writes nothing again, so the steer's changed words past the knob are still there to see.
  await pg.keyboard.press("End");
  await pg.waitForTimeout(250);
  const kept = (await ghostNow(pg)).reduce((a, b) => a + b, 0);
  check(kept > 0, `B after the pin the steer's changed words are still underlined (${kept})`);
  await pg.close();
}

// Cover feel 2 D: a selection in the letter is an emphasis box (shaded, keyword underlined, a line to the knob) with
// Rewrite offered in the toolbar (cover feel 3: not on the letter) and nothing rewritten; a selection in the ad's words is a chip "from the ad" with a line
// to the knob; hovering a dropped vector turns the rail to it.
{
  const pg = await openPage(1512);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
  await wholeLetter(pg);
  const before = await pg.evaluate(() => document.querySelector(".sp-text")?.textContent ?? "");
  const r = await pg.evaluate(() => {
    const n = document.querySelector(".sp-text").firstChild, t = n.textContent, w = t.match(/\b(\w{5,} \w{4,} \w{3,})\b/);
    const range = document.createRange(); range.setStart(n, w.index); range.setEnd(n, w.index + w[0].length);
    const b = range.getClientRects()[0]; return { x1: b.left + 1, x2: b.right - 1, y: b.top + b.height / 2, words: w[0] };
  });
  await pg.mouse.move(r.x1, r.y); await pg.mouse.down(); await pg.mouse.move(r.x2, r.y, { steps: 6 }); await pg.mouse.up();
  await pg.waitForTimeout(800);
  const sel = await pg.evaluate(() => ({ shade: CSS.highlights.get("attention-shade-1")?.size ?? 0, kw: CSS.highlights.get("attention-word")?.size ?? 0,
    link: document.querySelector(".sp-attention-links")?.getAttribute("d") ?? "", rewrite: [...document.querySelectorAll('[role="toolbar"][aria-label="Sentence tools"] button')].some((b) => b.textContent === "Rewrite" && !b.disabled), text: document.querySelector(".sp-text")?.textContent ?? "" }));
  await pg.screenshot({ path: join(OUT, "d-select-letter.png") });
  console.log(`     D letter selection "${r.words}": shade ${sel.shade}, keyword ${sel.kw}, Rewrite ${sel.rewrite}`);
  check(sel.shade > 0 && sel.kw > 0 && sel.link.length > 0, "D a selection in the letter is a box with its keyword underlined and a line to the knob");
  check(sel.rewrite, "D Rewrite is offered in the toolbar for the selection");
  check(sel.text === before, "D the selection rewrites nothing by itself");

  // Each origin outside the letter, tagged by where it came from (Lead review): the requirement map's ad words are
  // "from the ad", a CV evidence line "from your CV", and our own "+ reason" lines are not selectable.
  const dragOver = async (loc, words = 24) => {
    await loc.evaluate((p) => { getSelection().removeAllRanges(); p.scrollIntoView({ block: "center" }); });
    await pg.waitForTimeout(300);
    const at = await loc.evaluate((p, k) => { const n = [...p.childNodes].filter((x) => x.nodeType === 3).at(-1), t = n.textContent, m = Math.min(t.length, k); const range = document.createRange(); range.setStart(n, 0); range.setEnd(n, m); const b = range.getClientRects()[0]; return { x1: b.left + 1, x2: b.right - 1, y: b.top + b.height / 2 }; }, words);
    await pg.mouse.move(at.x1, at.y); await pg.mouse.down(); await pg.mouse.move(at.x2, at.y, { steps: 6 }); await pg.mouse.up();
    const got = await pg.evaluate(() => getSelection().toString());
    await pg.waitForTimeout(800);
    return got;
  };
  const chips = () => pg.evaluate(() => [...document.querySelectorAll(".sp-adlead")].map((c) => [c.dataset.source, c.querySelector("small")?.textContent]));
  // The map shows while nothing holds the gutter: back to the start of the letter (pins step aside) to reach it.
  await pg.locator(".sp-main").first().focus();
  await pg.keyboard.press("Home");
  await pg.waitForTimeout(800);
  const head = pg.locator(".sp-aside .rm-row .rm-head").first();
  if (await head.count() && await head.isVisible()) { await head.click(); await pg.waitForTimeout(300); }
  const mapAd = pg.locator(".sp-aside .rm-row .rm-ad").first();
  const mapShown = await mapAd.count() && await mapAd.isVisible();
  if (mapShown) await dragOver(mapAd);
  // The research hook comes with company research; the mock's live path (REFUSE=1) has none, so it is only checked
  // where it shows.
  const hook = pg.locator(".sp-aside .rm-pin-t").first();
  if (await hook.count()) {
    const hookSel = await dragOver(hook);
    check(!hookSel, `D the research hook is not selectable ("${hookSel}")`);
  } else console.log("     D no research hook on this page: its check skipped");
  const afterAd = await chips();
  console.log(`     D map ad words (${mapShown ? "shown" : "hidden"}): ${JSON.stringify(afterAd)}`);
  check(mapShown && afterAd.length === 1 && afterAd[0][0] === "ad" && afterAd[0][1] === "from the ad", "D ad words in the requirement map are a chip from the ad");
  await pg.screenshot({ path: join(OUT, "d-select-ad.png") });
  await pg.getByRole("button", { name: /Reasons and evidence/ }).click();
  await pg.waitForTimeout(400);
  await dragOver(pg.locator('[data-lead-source="cv"] .step-s').first());
  const afterCv = await chips();
  console.log(`     D CV evidence line: ${JSON.stringify(afterCv)}`);
  check(afterCv.length === 2 && afterCv[1][0] === "cv" && afterCv[1][1] === "from your CV", "D a CV evidence line is a chip from your CV");
  const reasonSel = await dragOver(pg.locator('[aria-label="Why this score"] li').first());
  const afterReason = await chips();
  check(!reasonSel && afterReason.length === 2, `D our own reason lines are not selectable and add nothing ("${reasonSel}")`);
  const d = await pg.evaluate(() => document.querySelector(".sp-adlead-links")?.getAttribute("d") ?? "");
  check(d.length > 0, "D a line runs from each chip to the knob");
  await pg.screenshot({ path: join(OUT, "d-select-cv.png") });
  await pg.close();
}
{
  // Hover the dropped vector (tracking, parked or pinned): the rail turns to it.
  const pg = await steered(0.5);
  // Read on to the end first: the scores are for the sentences written past the knob.
  await pg.keyboard.press("End");
  await pg.waitForTimeout(1500);
  const fk = pg.locator(".sp-layer > .knob.future[data-tuned]").first();
  await fk.scrollIntoViewIfNeeded();
  const railBefore = await pg.evaluate(() => document.querySelector(".sp-rail")?.dataset.focus ?? "");
  await fk.hover();
  await pg.waitForTimeout(400);
  const railOn = await pg.evaluate(() => ({ focus: document.querySelector(".sp-rail")?.dataset.focus ?? "", lit: document.querySelectorAll(".sp-rail .meter i[data-on]").length }));
  await pg.screenshot({ path: join(OUT, "d-rail-vector.png") });
  await pg.mouse.move(5, 5);
  await pg.waitForTimeout(400);
  const railAfter = await pg.evaluate(() => document.querySelector(".sp-rail")?.dataset.focus ?? "");
  console.log(`     D rail focus: ${railBefore || "none"} → ${railOn.focus} (${railOn.lit} lit) → ${railAfter || "none"}`);
  check(railOn.focus === "vector" && railBefore !== "vector" && railAfter !== "vector", "D hovering a vector turns the rail to it, and back");
  check(railOn.lit > 0, "D the rail's meters show the vector's realisation of the lines");
  await pg.close();
}

// Cover feel 3 E: while a steered pass streams, each finished sentence lights what it answers to (a line from the knob
// to its box, chip or vector, the source pulsing, the rail's meter for its line); afterwards, pointing at a sentence
// lights its sources steadily.
async function traceCheck() {
  const pg = await openPage(1512);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  const knob = pg.locator(".sp-main").first();
  await knob.waitFor({ timeout: 15000 });
  await wholeLetter(pg);
  await knob.focus();
  await pg.keyboard.press("End");
  const total = await shownWords(pg);
  for (let i = 0; i < Math.floor(total * 0.6); i++) await pg.keyboard.press("ArrowLeft");
  await knob.evaluate((k) => k.scrollIntoView({ block: "center" }));
  await pg.waitForTimeout(700);
  const kb = await knob.boundingBox();
  const cx = kb.x + kb.width / 2, cy = kb.y + kb.height / 2;
  await pg.mouse.move(cx, cy); await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(80); await pg.mouse.down(); await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 20, cy + 45, { steps: 6 }); await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 120, cy + 190, { steps: 8 }); await pg.waitForTimeout(200);
  await pg.mouse.up();
  await pg.mouse.move(5, 5);
  // Show the pass as it streams (the knob to the end), and watch for the trace.
  await knob.focus();
  const seen = { link: 0, pulse: 0, tick: 0, rail: 0 };
  let shot = false;
  const crossed = new Set();
  let leaderSegs = 0;
  for (let i = 0; i < 60; i++) {
    await pg.keyboard.press("End");
    const now = await pg.evaluate(() => ({
      link: document.querySelector(".sp-trace-links[data-on]:not([data-steady])") ? 1 : 0,
      pulse: document.querySelectorAll("[data-pulse]").length,
      tick: document.querySelectorAll(".knob.future[data-tick]").length,
      rail: document.querySelectorAll(".sp-rail .meter i[data-on]").length,
      generating: document.querySelector(".sp-main")?.hasAttribute("data-generating"),
    }));
    for (const k of ["link", "pulse", "tick", "rail"]) seen[k] = Math.max(seen[k], now[k]);
    if (now.link && !shot) { shot = true; await pg.screenshot({ path: join(OUT, "e-mid-stream-trace.png") }); }
    const lead = await leadersOverText(pg);
    leaderSegs += lead.segments;
    for (const o of lead.over) crossed.add(o);
    if (!now.generating && i > 10) break;
    await pg.waitForTimeout(150);
  }
  console.log(`     E while streaming: line ${seen.link}, pulsing ${seen.pulse}, label ticks ${seen.tick}, rail cells ${seen.rail}`);
  check(seen.link > 0, "E a finished sentence lights a line from the knob to what it answers to, while the pass streams");
  check(seen.rail > 0, "E the rail's meters fill while the pass streams");
  check(leaderSegs > 0 && crossed.size === 0, `E no leader crosses a word while the pass streams (${leaderSegs} segments read${crossed.size ? `; over: ${[...crossed].slice(0, 4).join(" | ")}` : ""})`);
  // After the pass: point at each line until one lights its sources steadily.
  await pg.waitForTimeout(1600);
  const lines = await pg.evaluate(() => { const r = document.createRange(); r.selectNodeContents(document.querySelector(".sp-text")); return [...r.getClientRects()].filter((x) => x.width > 40 && x.top > 0 && x.bottom < innerHeight).map((x) => ({ x: x.left + x.width / 2, y: x.top + x.height / 2 })); });
  let steady = false;
  for (const at of lines) {
    await pg.mouse.move(at.x, at.y, { steps: 2 });
    await pg.waitForTimeout(120);
    if (await pg.evaluate(() => !!document.querySelector(".sp-trace-links[data-on][data-steady]"))) { steady = true; await pg.screenshot({ path: join(OUT, "e-hover-trace.png") }); break; }
  }
  check(steady, "E after the pass, pointing at a sentence lights what it answered to");
  const hoverLead = await leadersOverText(pg);
  check(!hoverLead.over.length, `E no leader crosses a word on the hover trace (${hoverLead.segments} segments${hoverLead.over.length ? `; over: ${hoverLead.over.slice(0, 4).join(" | ")}` : ""})`);
  await pg.close();
}

// Cover feel 3 D: nothing floats or crosses the text. The knob dragged to the last visible line and let go, then a
// vector opened (double press, hold) and dropped: the fan inside the view, no parked label over a text line, and no
// crosshair rule over text while the fan is closed.
async function layoutCheck(width, height) {
  const pg = await openPage(width, height);
  if (process.env.DEBUG) pg.on("console", (m) => { if (/keepInView/.test(m.text())) console.log("     " + m.text()); });
  const tag = `3D ${width}x${height}`;
  await pg.getByRole("button", { name: "Write note" }).first().click();
  const knob = pg.locator(".sp-main").first();
  await knob.waitFor({ timeout: 15000 });
  await wholeLetter(pg);
  await knob.focus();
  await pg.keyboard.press("End");
  await pg.waitForTimeout(300);
  const textLines = () => pg.evaluate(() => {
    const range = document.createRange();
    range.selectNodeContents(document.querySelector(".sp-text"));
    return [...range.getClientRects()].filter((r) => r.width > 2).map((r) => ({ l: r.left, r: r.right, t: r.top, b: r.bottom }));
  });
  // Scroll the knob (at the letter's end) onto the last visible line, then drag it a little along that line.
  await knob.evaluate((k, height) => {
    const r = k.getBoundingClientRect();
    let s = k.parentElement;
    while (s && !(/(auto|scroll)/.test(getComputedStyle(s).overflowY) && s.scrollHeight > s.clientHeight)) s = s.parentElement;
    // The view's bottom is the scroller's (the job panel), not the window's.
    const bottom = Math.min(height, s ? s.getBoundingClientRect().bottom : height);
    const by = r.top + r.height / 2 - (bottom - 24);
    if (s) s.scrollBy(0, by); else window.scrollBy(0, by);
  }, height);
  await pg.waitForTimeout(400);
  const kb = await knob.boundingBox();
  if (process.env.DEBUG) console.log("     on top of the knob:", await pg.evaluate(([x, y]) => { const e = document.elementFromPoint(x, y); return `${e?.tagName}.${e?.className}`; }, [kb.x + kb.width / 2, kb.y + kb.height / 2]));
  await pg.screenshot({ path: join(OUT, `3d-last-line-${width}x${height}.png`) });
  await pg.mouse.move(kb.x + kb.width / 2, kb.y + kb.height / 2);
  await pg.mouse.down();
  await pg.mouse.move(kb.x + kb.width / 2 - 40, kb.y + kb.height / 2, { steps: 8 });
  await pg.waitForTimeout(150);
  const crossing = (ls) => pg.evaluate((ls) => {
    const hit = (a, b) => a.left < b.r && b.l < a.right && a.top < b.b && b.t < a.bottom;
    return [...document.querySelectorAll(".sp-cursor .hairline")].filter((h) => getComputedStyle(h).display !== "none").some((h) => ls.some((l) => hit(h.getBoundingClientRect(), l)));
  }, ls);
  const ruleWhileDragging = await crossing(await textLines());
  await pg.mouse.up();
  await pg.waitForTimeout(1800); // the smooth scroll that keeps the knob in view
  check(!ruleWhileDragging, `${tag}: no crosshair rule over text while the fan is closed`);
  const k2 = await knob.boundingBox();
  if (process.env.DEBUG) console.log("     after:", JSON.stringify(k2), await knob.evaluate((k) => { let s = k.parentElement; while (s && !(/(auto|scroll)/.test(getComputedStyle(s).overflowY) && s.scrollHeight > s.clientHeight)) s = s.parentElement; return [s?.className?.slice(0, 40), s?.scrollTop, s?.scrollHeight]; }));
  const viewBottom = await knob.evaluate((k, height) => {
    let s = k.parentElement;
    while (s && !(/(auto|scroll)/.test(getComputedStyle(s).overflowY) && s.scrollHeight > s.clientHeight)) s = s.parentElement;
    return Math.min(height, s ? s.getBoundingClientRect().bottom : height);
  }, height);
  check(viewBottom - (k2.y + k2.height / 2) >= 270, `${tag}: the knob let go near the bottom is scrolled up into view (centre ${Math.round(viewBottom - k2.y - k2.height / 2)} px from the bottom)`);
  const cx = k2.x + k2.width / 2, cy = k2.y + k2.height / 2;
  await pg.mouse.move(cx, cy);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(80); await pg.mouse.down();
  await pg.waitForTimeout(900);
  await pg.mouse.move(cx + 20, cy + 45, { steps: 6 });
  await pg.waitForTimeout(900);
  const fan = await pg.evaluate(() => {
    const parts = [...document.querySelectorAll(".sp-hud text, .sp-layer > .knob.future")].map((e) => e.getBoundingClientRect()).filter((r) => r.width);
    let s = document.querySelector(".sp-main")?.parentElement ?? null;
    while (s && !(/(auto|scroll)/.test(getComputedStyle(s).overflowY) && s.scrollHeight > s.clientHeight)) s = s.parentElement;
    const v = s ? s.getBoundingClientRect() : { top: 0, bottom: innerHeight, left: 0, right: innerWidth };
    return { n: parts.length, out: parts.filter((r) => r.top < Math.max(0, v.top) || r.bottom > Math.min(innerHeight, v.bottom) || r.left < 0 || r.right > innerWidth).length };
  });
  await pg.screenshot({ path: join(OUT, `3d-fan-${width}x${height}.png`) });
  check(fan.n > 0 && fan.out === 0, `${tag}: the fan is inside the viewport (${fan.out} of ${fan.n} parts outside)`);
  // Through the gate and on for strength, then let go: the vector is dropped and its label parks by the knob.
  await pg.mouse.move(cx + 60, cy + 160, { steps: 8 });
  await pg.waitForTimeout(300);
  await pg.mouse.up();
  await pg.mouse.move(5, 5);
  await pg.waitForTimeout(2500);
  const ls = await textLines();
  const labels = await pg.evaluate((ls) => {
    const hit = (a, b) => a.left < b.r - 1 && b.l + 1 < a.right && a.top < b.b - 1 && b.t + 1 < a.bottom;
    const rects = [...document.querySelectorAll(".sp-layer > .knob.future")].flatMap((k) => [k, ...k.querySelectorAll("span")]).filter((e) => getComputedStyle(e).visibility !== "hidden" && !e.hidden).map((e) => ({ t: e.textContent, r: e.getBoundingClientRect() })).filter(({ r }) => r.width);
    return { n: rects.length, over: rects.filter(({ r }) => ls.some((l) => hit(r, l))).map(({ t }) => t) };
  }, ls);
  const ruleAfter = await crossing(ls);
  await pg.screenshot({ path: join(OUT, `3d-parked-${width}x${height}.png`) });
  check(labels.n > 0 && !labels.over.length, `${tag}: no vector label over a text line (${labels.n} parts${labels.over.length ? `; over: ${labels.over.join(" | ")}` : ""})`);
  check(!ruleAfter, `${tag}: no rule crosses text after the fan closes`);
  const parkedLead = await leadersOverText(pg);
  check(parkedLead.segments > 0 && !parkedLead.over.length, `${tag}: no leader to a parked label crosses a word (${parkedLead.segments} segments${parkedLead.over.length ? `; over: ${parkedLead.over.slice(0, 4).join(" | ")}` : ""})`);
  await pg.close();
}
// Cover live 4 item 1: the sentence toolbar (Rewrite, Lock, Swap evidence, Versions) sat over the requirement map's
// first rows on live at 1440. No toolbar button may intersect the map or any of its rows.
async function toolbarCheck(width) {
  const pg = await openPage(width, 900);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
  await wholeLetter(pg);
  await pg.locator(".sp-reqmap .rm-row").first().waitFor({ timeout: 10000 }).catch(() => {});
  await pg.waitForTimeout(500);
  const hits = await pg.evaluate(() => {
    const rect = (e) => e.getBoundingClientRect();
    const hit = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
    const tools = [...document.querySelectorAll('[role="toolbar"][aria-label="Sentence tools"] button')].filter((e) => rect(e).width);
    const map = [...document.querySelectorAll(".sp-reqmap, .sp-reqmap .rm-row, .sp-reqmap .rm-pin")].filter((e) => rect(e).width && rect(e).height);
    return { tools: tools.length, map: map.length, over: tools.flatMap((t) => map.filter((m) => hit(rect(t), rect(m))).map((m) => `${t.textContent} on ${(m.textContent ?? "").trim().slice(0, 30) || m.className}`)) };
  });
  await pg.screenshot({ path: join(OUT, `toolbar-${width}.png`) });
  check(hits.tools > 0 && hits.map > 0 && !hits.over.length, `toolbar ${width}: no sentence tool over the requirement map (${hits.tools} tools, ${hits.map} map parts${hits.over.length ? `; ${[...new Set(hits.over)].slice(0, 3).join(" | ")}` : ""})`);
  await pg.close();
}
for (const width of [1280, 1440, 1512]) await toolbarCheck(width);
await layoutCheck(1280, 720);
await layoutCheck(1512, 900);
await traceCheck();
await polishCheck();

// 390: the phone view (the writer is not offered on phones: .hide-phone); the shot shows it unchanged.
const ph = await openPage(390);
await ph.screenshot({ path: join(OUT, "a-phone-390.png") });
check(!(await ph.locator(".sp").count()), "390 the phone view opens without the writer, as before");
await ph.close();

await b.close();
console.log(fails.length ? `\n${fails.length} failed` : "\nall passed");
process.exit(fails.length ? 1 : 0);
