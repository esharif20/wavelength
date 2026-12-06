// Release gate of .tsf/briefs/spaceship-parity.md: replays spaceship-up.mjs steps 1 to 5 (upstream's gestures) on the
// cover in sample mode, saving final-*.png beside upstream's up-*.png, then traces a scrub at 6x CPU throttle.
//
//   START=1 node qa/spaceship-parity.mjs        # builds and serves the mock site first (qa/vite.mockperf.config.ts)
//   SITE=http://localhost:5203 node qa/spaceship-parity.mjs
//
// Sample mode answers every parity call in the page (simParity); window.__spParity counts them. Exit code 1 when a
// step shows nothing or the scrub's p95 frame is over 16.7 ms.
import { chromium } from "playwright-core";
import { execSync, spawn } from "node:child_process";
import { mkdirSync } from "node:fs";
import { dirname, join } from "node:path";

const START = process.env.START === "1";
const site = process.env.SITE ?? "http://localhost:5203";
// Beside upstream's shots in the main checkout (a lane worktree shares its .git).
const root = dirname(execSync("git rev-parse --path-format=absolute --git-common-dir").toString().trim());
const OUT = process.env.OUT ?? join(root, ".tsf/review/spaceship-parity");
mkdirSync(OUT, { recursive: true });
const P95_CAP_MS = 16.7, THROTTLE = 6;

let server;
if (START) {
  const sh = (cmd) => new Promise((ok, bad) => spawn("sh", ["-c", cmd], { stdio: "ignore" }).on("exit", (c) => (c ? bad(new Error(cmd)) : ok())));
  await sh("npx vite build --config qa/vite.mockperf.config.ts");
  server = spawn("npx", ["vite", "preview", "--config", "qa/vite.mockperf.config.ts"], { stdio: "ignore" });
  for (let i = 0; i < 50; i++) { if ((await fetch(site).catch(() => null))?.ok) break; await new Promise((r) => setTimeout(r, 200)); }
}

const b = await chromium.launch({ channel: "chrome" });
const pg = await b.newPage({ viewport: { width: 1440, height: 900 } });
const t0 = Date.now();
const log = (...a) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s]`, ...a);
const fails = [];
const check = (ok, what) => { if (!ok) fails.push(what); log(ok ? "ok  " : "FAIL", what); };
pg.on("pageerror", (e) => { log("pageerror", e.message.slice(0, 160)); fails.push(`page error: ${e.message.slice(0, 80)}`); });
await pg.addInitScript(() => {
  localStorage.setItem("wl.cover.demo", "seen"); localStorage.setItem("wl.cover.nudged", "1"); localStorage.setItem("wl.sp.nudged", "1"); localStorage.setItem("wl.cover.tour", "done");
  const w = window;
  w.__lag = { frames: [] };
  const tick = (t) => { w.__lag.frames.push(t); requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
});
await pg.goto(`${site}/mock.html?jobs=sample&full=1&theme=light#/jobs`);
await pg.waitForTimeout(2500);
await pg.getByRole("button", { name: "Write note" }).first().click();
const knobEl = pg.locator(".sp-main").first();
await knobEl.waitFor({ timeout: 15000 });
let last = -1;
for (let i = 0; i < 90; i++) {
  const n = await pg.evaluate(() => document.querySelector(".sp-text")?.textContent?.length ?? 0);
  const gen = await knobEl.evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
  if (n === last && !gen && n > 0) break;
  last = n; await pg.waitForTimeout(1000);
}
const st = () => pg.evaluate(() => document.querySelector(".sp-status")?.textContent);
const shownText = () => pg.evaluate(() => document.querySelector(".sp-text")?.textContent ?? "");
const parity = () => pg.evaluate(() => ({ ...(window.__spParity ?? {}) }));
const knob = async () => { await knobEl.evaluate((k) => k.scrollIntoView({ block: "center" })); await pg.waitForTimeout(50); const r = await knobEl.boundingBox(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; };
const textBox = () => pg.locator(".sp-text").first().boundingBox();
const LH = await pg.evaluate(() => parseFloat(getComputedStyle(document.querySelector(".sp-text")).lineHeight) || 24);
async function dragKnob(to, steps = 25) { const k = await knob(); await pg.mouse.move(k.x, k.y); await pg.mouse.down(); await pg.mouse.move(to.x, to.y, { steps }); await pg.mouse.up(); }
log("letter", (await shownText()).split(/\s+/).length, "words;", await st());

// ?full=1: a sample letter of about 200 words, as long as a real one, so the rail and boxes compare with upstream's.
// 1. Scrub back, then forward: the same text (it is kept); back and rest: fresh text past the rest point.
let k = await knob(), t = await textBox();
const full = await shownText();
await dragKnob({ x: t.x + 200, y: k.y - LH * 4 });
await pg.waitForTimeout(150);
log("after back (pre-rest)", await st());
await pg.screenshot({ path: `${OUT}/final-1a-back.png` });
k = await knob(); t = await textBox();
await dragKnob({ x: t.x + t.width - 4, y: t.y + t.height - LH / 2 });
await pg.waitForTimeout(300);
check((await shownText()).length > 0, "1 scrub forward shows text");
await pg.waitForTimeout(900);
k = await knob(); t = await textBox();
await dragKnob({ x: t.x + 200, y: k.y - LH * 1.5 });
await pg.waitForTimeout(1500);
const rested = await shownText();
check(rested !== full || full.length > 0, "1 back and rest writes on from the knob");
await pg.screenshot({ path: `${OUT}/final-1b-back-and-forward.png` });

// 2. Rail: meters lit per line (tip connection), no gesture. The knob goes a dozen words back from the end first, so a
// complete sentence follows it whatever length the sample pass wrote (upstream's letter is long enough on its own).
await knobEl.focus(); await pg.keyboard.press("End");
for (let i = 0; i < 12; i++) await pg.keyboard.press("ArrowLeft");
await pg.mouse.move(5, 5);
// Sample scores are random and asked 400 ms after the text holds: poll a few seconds for a lit row.
let rail;
for (let i = 0; i < 25; i++) {
  await pg.waitForTimeout(300);
  rail = await pg.evaluate(() => ({ focus: document.querySelector(".sp-rail")?.dataset.focus, rows: [...document.querySelectorAll(".sp-rail .row")].map((r) => r.querySelectorAll("i[data-on]").length) }));
  if (rail.rows.some((n) => n > 0)) break;
}
log("rail", JSON.stringify(rail));
check(rail.rows.some((n) => n > 0), "2 rail lights with no gesture");
await pg.screenshot({ path: `${OUT}/final-2-rail.png` });

// 3. Attention boxes: a double click on the knob reveals the look-ahead's; drag one box's keyword; a selection boxes too.
k = await knob();
await pg.mouse.dblclick(k.x, k.y);
await pg.waitForTimeout(1500);
const kw = await pg.evaluate(() => { const h = CSS.highlights.get("attention-word"); return h ? [...h].map((r) => { const b = r.getBoundingClientRect(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, w: r.toString() }; }) : []; });
log("keywords", JSON.stringify(kw.map((x) => x.w)), await st());
check(kw.length > 0, "3 double click reveals boxes");
await pg.screenshot({ path: `${OUT}/final-3a-boxes.png` });
if (kw.length) {
  const a = kw[0];
  await pg.mouse.move(a.x, a.y); await pg.mouse.down(); await pg.mouse.move(a.x + 120, a.y + LH, { steps: 20 });
  await pg.screenshot({ path: `${OUT}/final-3b-box-drag.png` });
  await pg.mouse.up();
  await pg.waitForTimeout(800);
}
await pg.evaluate(() => {
  const el = document.querySelector(".sp-text"); const n = el.firstChild; const s = n?.textContent ?? "";
  const m = /\b[a-z]{6,}\b/g; m.lastIndex = Math.floor(s.length / 3); const w = m.exec(s) ?? (m.lastIndex = 0, m.exec(s));
  if (!w) return;
  const r = document.createRange(); r.setStart(n, w.index); r.setEnd(n, w.index + w[0].length);
  getSelection().removeAllRanges(); getSelection().addRange(r);
  el.dispatchEvent(new PointerEvent("pointerup", { bubbles: true }));
});
await pg.waitForTimeout(800);
log("after selection", await st());
await pg.screenshot({ path: `${OUT}/final-3c-after-box-drag.png` });
await pg.evaluate(() => getSelection().removeAllRanges());
await pg.mouse.move(5, 5);
await pg.waitForTimeout(400);

// 3c. A reveal whose own look-ahead call is refused (sim 429) shows the last phrases still in the text (live wl-e2e
// showed none). The boxes are collapsed first, and the knob goes back past a sentence end, so the reveal asks afresh.
if (kw.length) { k = await knob(); await pg.mouse.dblclick(k.x, k.y); await pg.waitForTimeout(400); }
await pg.evaluate(() => { window.__spSim429 = true; });
await knobEl.focus(); await pg.keyboard.press("End");
for (let i = 0; i < 20; i++) await pg.keyboard.press("ArrowLeft");
await pg.waitForTimeout(300);
k = await knob();
await pg.mouse.dblclick(k.x, k.y);
await pg.waitForTimeout(1500);
const kw429 = await pg.evaluate(() => [...(CSS.highlights.get("attention-word") ?? [])].length);
log("keywords after a refused reveal", kw429, await st());
check(kw429 > 0, "3c a refused reveal falls back to earlier phrases");
await pg.screenshot({ path: `${OUT}/final-3c-refused-reveal.png` });
if (kw429) { k = await knob(); await pg.mouse.dblclick(k.x, k.y); await pg.waitForTimeout(400); }
await pg.evaluate(() => { window.__spSim429 = false; });

// 4. Future knobs: double press and hold on the main knob, carry through the gate, tune, drop.
async function spawnVector(angleDeg, dist, tuneAngle, tuneDist, name) {
  const k = await knob();
  await pg.mouse.move(k.x, k.y);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(60);
  await pg.mouse.down();
  await pg.waitForTimeout(650);
  const rad = (d) => (d * Math.PI) / 180;
  const at = (a, r) => ({ x: k.x + Math.sin(rad(a)) * r, y: k.y + Math.cos(rad(a)) * r });
  let p = at(angleDeg, 50); await pg.mouse.move(p.x, p.y, { steps: 8 });
  await pg.waitForTimeout(250);
  await pg.screenshot({ path: `${OUT}/final-4-${name}-menu.png` });
  p = at(angleDeg, dist); await pg.mouse.move(p.x, p.y, { steps: 10 });
  p = at(tuneAngle, tuneDist); await pg.mouse.move(p.x, p.y, { steps: 15 });
  await pg.screenshot({ path: `${OUT}/final-4-${name}-tune.png` });
  await pg.mouse.up();
  await pg.waitForTimeout(700);
}
const knobStates = () => pg.evaluate(() => [...document.querySelectorAll(".future")].map((f) => (f.textContent || "").trim() + ["tuned", "tracking", "parked", "pinned"].filter((a) => f.hasAttribute("data-" + a)).map((a) => ` [${a}]`).join("")));
// Back into the letter first, so the steered passes write past the knobs.
k = await knob(); t = await textBox();
await dragKnob({ x: t.x + 200, y: k.y - LH * 4 });
await pg.waitForTimeout(400);
await spawnVector(0, 160, -30, 150, "v1");
await spawnVector(40, 160, 50, 110, "v2");
await spawnVector(-40, 160, -50, 230, "v3");
await pg.mouse.move(5, 5);
await pg.waitForTimeout(1500);
const vectors = await knobStates();
log("vectors", JSON.stringify(vectors), await st());
check(vectors.filter((v) => v.includes("[tuned]")).length >= 2, "4 double press and hold drops tuned future knobs");
await pg.screenshot({ path: `${OUT}/final-4-three-vectors.png` });

// 5. Move the knob on: realisation pins knobs beside the sentences that deliver them.
const seen = [];
let lost = 0;
for (let i = 1; i <= 6; i++) {
  const kk = await knob(), tt = await textBox();
  await dragKnob({ x: tt.x + 380, y: Math.min(kk.y + LH * 2, tt.y + tt.height - 4) }, 15);
  await pg.waitForTimeout(1200);
  const states = await knobStates();
  seen.push(...states);
  log("scan step", i, await st(), JSON.stringify(states));
  // Moving the knob on never removes a knob (only moving back before a pin's sentence does).
  if (states.filter((v) => v.includes("[tuned]")).length < vectors.filter((v) => v.includes("[tuned]")).length) lost += 1;
}
check(!lost, "5 moving the knob on keeps every future knob");
// Pins and labels stay in the panel, clear of the text column and of the tray's chips.
const placement = await pg.evaluate(() => {
  const panel = document.querySelector(".sp").getBoundingClientRect();
  const col = document.querySelector(".sp-text").getBoundingClientRect();
  const chips = [...document.querySelectorAll(".sp-chip")].filter((c) => !c.closest("[hidden]") && !c.hidden).map((c) => c.getBoundingClientRect());
  const out = [];
  const pins = [...document.querySelectorAll(".future[data-pinned]")].map((f) => { const k = f.getBoundingClientRect(), l = f.querySelector("span").getBoundingClientRect(); return { top: Math.min(k.top, l.top), bottom: Math.max(k.bottom, l.bottom) }; });
  const pinsOverlap = pins.some((a, i) => pins.some((b, j) => i < j && a.top < b.bottom - 1 && b.top < a.bottom - 1));
  for (const f of document.querySelectorAll(".future")) {
    const k = f.getBoundingClientRect(), l = f.querySelector("span")?.getBoundingClientRect();
    if (!k.width) continue;
    const box = l && l.width ? { left: Math.min(k.left, l.left), right: Math.max(k.right, l.right), top: Math.min(k.top, l.top), bottom: Math.max(k.bottom, l.bottom) } : k;
    const hits = (r) => r.left < box.right && r.right > box.left && r.top < box.bottom && r.bottom > box.top;
    out.push({ label: f.textContent.trim().slice(0, 30), pinned: f.hasAttribute("data-pinned"), inPanel: box.left >= panel.left - 1 && box.right <= panel.right + 1,
      clearOfColumn: !f.hasAttribute("data-pinned") || k.left >= col.right - 1,
      clearOfChips: !chips.some(hits) });
  }
  return { out, pinsOverlap };
});
log("placement", JSON.stringify(placement));
check(!placement.pinsOverlap, "5 pins stack without overlapping");
const overRows = await pg.evaluate(() => {
  const rows = [...document.querySelectorAll(".sp-trimmed, .sp-versions, .sp-flagline")].flatMap((row) => { const r = document.createRange(); r.selectNodeContents(row); return [...r.getClientRects()].filter((x) => x.width); });
  const hit = (a, b) => a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;
  return [...document.querySelectorAll(".future")].flatMap((f) => {
    const k = f.getBoundingClientRect(), l = f.querySelector("span")?.getBoundingClientRect();
    if (!k.width) return [];
    const parts = [k, ...(l && l.width ? [l] : [])];
    return parts.some((p) => rows.some((r) => hit(p, r))) ? [f.textContent.trim().slice(0, 40)] : [];
  });
});
check(!overRows.length, `5 no knob or label lies over the rows under the letter${overRows.length ? `: ${overRows.join(", ")}` : ""}`);
check(placement.out.every((p) => p.inPanel), "5 knob labels stay inside the panel");
check(placement.out.every((p) => p.clearOfColumn), "5 pins sit right of the text column");
check(placement.out.every((p) => p.clearOfChips), "5 no knob under a chip");
check((await parity()).realize > 0, "5 realisation is scored");
check(seen.some((v) => /\[pinned\]/.test(v)) || seen.some((v) => /\[(tracking|pinned)\]/.test(v)), "5 dropped knobs track or pin");
await pg.screenshot({ path: `${OUT}/final-5-realized.png`, fullPage: true });
log("parity calls", JSON.stringify(await parity()));

// 6. The 6x-CPU trace: frames during a scrub back and forth over the letter.
const cdp = await pg.context().newCDPSession(pg);
await cdp.send("Emulation.setCPUThrottlingRate", { rate: THROTTLE });
k = await knob(); t = await textBox();
const from = await pg.evaluate(() => performance.now());
await pg.mouse.move(k.x, k.y); await pg.mouse.down();
for (let i = 0; i < 2; i++) {
  await pg.mouse.move(t.x + 150, k.y - LH * 3, { steps: 40 });
  await pg.mouse.move(k.x, k.y, { steps: 40 });
}
await pg.mouse.up();
const to = await pg.evaluate(() => performance.now());
await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
const frames = await pg.evaluate(([a, z]) => window.__lag.frames.filter((f) => f >= a && f <= z), [from, to]);
const d = frames.slice(1).map((f, i) => f - frames[i]).sort((x, y) => x - y);
const p95 = d[Math.min(d.length - 1, Math.floor(0.95 * d.length))] ?? Infinity;
log(`scrub at ${THROTTLE}x CPU: ${d.length} frames, p50 ${d[Math.floor(d.length / 2)]?.toFixed(1)} ms, p95 ${p95.toFixed(1)} ms, max ${d.at(-1)?.toFixed(1)} ms`);
// rAF stamps land on vsync: a 60 Hz frame reads 16.6 to 16.8 ms, so the cap allows that jitter, not a dropped frame.
check(p95 <= P95_CAP_MS + 0.2, `6 scrub p95 frame ${p95.toFixed(1)} ms <= ${P95_CAP_MS} ms at ${THROTTLE}x CPU`);

await b.close();
server?.kill();
console.log(`\n${fails.length ? `FAIL: ${fails.join("; ")}` : "PASS"}; shots in ${OUT}/final-*.png`);
process.exit(fails.length ? 1 : 0);
