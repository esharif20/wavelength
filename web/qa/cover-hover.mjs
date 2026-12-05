// Owner 10:40 hover lag on the cover knob and its chips, reproduced on a letter like theirs: the heavy sample's long
// letter (about 450 words), three emphasis boxes (one across a line wrap, one begun mid-word), the Requirement map
// shown, 1512 px, a production build of the mock site. Measures a 5 s hover sweep over the knob, each chip and the
// boxed words at 1x and 4x CPU: rAF frame times, long tasks, long animation frames with script attribution, the
// CPU profile's top self time, and style/layout counts from the Performance domain.
//   SITE=http://localhost:5263 OUT=../.tsf/review/cover-lag/before node qa/cover-hover.mjs
import { chromium } from "playwright-core";
import { mkdirSync, writeFileSync } from "node:fs";

const site = process.env.SITE ?? "http://localhost:5263";
const out = process.env.OUT ?? "qa/out/cover-hover";
mkdirSync(out, { recursive: true });
const b = await chromium.launch({ channel: "chrome" });
const pg = await b.newPage({ viewport: { width: 1512, height: 982 } });
const c = await pg.context().newCDPSession(pg);
await pg.addInitScript(() => { localStorage.setItem("wl.cover.demo", "seen"); localStorage.setItem("wl.cover.nudged", "1"); });
await pg.goto(`${site}/mock.html?as=owner&theme=light&heavy=1#/jobs`);
await pg.waitForTimeout(2500);
await pg.getByRole("button", { name: "Write note" }).first().click();
const knob = pg.locator(".sp-main").first();
await knob.waitFor();
// The fan's "Finding spokes…" shows while the letter is written: a shot of it for visual bug 1.
await pg.waitForTimeout(4000);
await pg.screenshot({ path: `${out}/writing.png` });
// Wait for the letter to finish and the knob to stop moving.
let last = -1;
for (let i = 0; i < 90; i++) {
  const n = await pg.evaluate(() => document.querySelector(".sp-text")?.textContent?.length ?? 0);
  const gen = await knob.evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
  if (n === last && !gen && n > 0) break;
  last = n;
  await pg.waitForTimeout(1000);
}
const words = await pg.evaluate(() => (document.querySelector(".sp-text")?.textContent ?? "").split(/\s+/).filter(Boolean).length);
console.log("letter words", words);

// Three boxes, made the owner's way (a selection over a few words, then mouseup on the text).
async function box(pick) {
  const s = await pg.evaluate((pick) => {
    const el = document.querySelector(".sp-text");
    const t = el.firstChild; const text = t.textContent;
    let a, z;
    if (pick === "wrap") { const nl = text.indexOf("\n", 400); a = text.lastIndexOf(" ", nl - 2) ; a = text.lastIndexOf(" ", a - 1) + 1; z = text.indexOf(" ", nl + 2); z = text.indexOf(" ", z + 1); }
    else if (pick === "mid") { const m = /\b[a-z]{9,}\b/g; m.lastIndex = 200; const w = m.exec(text); a = w.index + 3; z = text.indexOf(" ", text.indexOf(" ", w.index + w[0].length + 1) + 1); }
    else { const m = /\b[a-z]{6,}\b/g; m.lastIndex = pick === "one2" ? 1600 : pick === "one3" ? 2000 : 1200; const w = m.exec(text); a = w.index; z = w.index + w[0].length; }
    const r = document.createRange(); r.setStart(t, a); r.setEnd(t, z);
    getSelection().removeAllRanges(); getSelection().addRange(r);
    el.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    return text.slice(a, z);
  }, pick);
  await pg.waitForTimeout(process.env.DURING && pick.startsWith("one") && pick !== "one" ? 300 : 1500);
  await pg.evaluate(() => getSelection().removeAllRanges());
  return s;
}
console.log("boxes", JSON.stringify([await box("wrap"), await box("mid"), await box("one")]));
// A selection also steers (a rewrite around it): wait until those have finished streaming.
await pg.waitForFunction(() => !document.querySelector('.sp-sel[data-state="streaming"]'), null, { timeout: 60000 }).catch(() => console.log("steer still streaming"));
await pg.waitForTimeout(3000);
// Chips: move the knob back a few words so Write on shows beside Endings.
await knob.focus();
for (let i = 0; i < 8; i++) await pg.keyboard.press("ArrowLeft");
await pg.waitForTimeout(2000);
await knob.scrollIntoViewIfNeeded();
await pg.mouse.move(5, 5);
await pg.waitForTimeout(800);
const shot = async (name) => pg.screenshot({ path: `${out}/${name}.png` });
await shot("rest");
const boxes = await pg.locator(".sp-boxes > i:not([hidden])").count();
const mapShown = await pg.locator(".sp-aside svg, .sp-aside [class*=reqmap], .sp-aside section").count();
console.log("box rects", boxes, "map nodes", mapShown);

async function sweep(rate) {
  // DURING=1: the owner's case right after a box: the selection's steer is still streaming while they hover.
  if (process.env.DURING) { await box(rate === 1 ? "one2" : "one3"); }
  await c.send("Emulation.setCPUThrottlingRate", { rate });
  const kb = await knob.boundingBox();
  const pts = [{ x: kb.x + kb.width / 2, y: kb.y + kb.height / 2, t: "knob" },
    ...await pg.locator(".sp-chips button:visible").evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2, t: e.textContent }; })),
    ...await pg.locator(".sp-boxes > i:not([hidden])").evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { x: r.x + Math.min(20, r.width / 2), y: r.y + r.height / 2, t: "box" }; }))];
  await c.send("Performance.enable");
  const m0 = Object.fromEntries((await c.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
  await c.send("Profiler.enable"); await c.send("Profiler.setSamplingInterval", { interval: 200 }); await c.send("Profiler.start");
  await pg.evaluate(() => {
    window.__f = []; window.__lt = []; window.__loaf = []; let l = performance.now(); window.__run = true;
    const t = (n) => { window.__f.push(n - l); l = n; if (window.__run) requestAnimationFrame(t); }; requestAnimationFrame(t);
    window.__o1 = new PerformanceObserver((l) => l.getEntries().forEach((e) => window.__lt.push(Math.round(e.duration))));
    window.__o1.observe({ type: "longtask" });
    try { window.__o2 = new PerformanceObserver((l) => l.getEntries().forEach((e) => window.__loaf.push({ d: Math.round(e.duration), style: Math.round(e.styleAndLayoutStart ? e.startTime + e.duration - e.styleAndLayoutStart : 0), scripts: e.scripts.map((s) => `${s.invoker} ${s.sourceFunctionName} ${Math.round(s.duration)}ms fsl${Math.round(s.forcedStyleAndLayoutDuration)}`) })));
      window.__o2.observe({ type: "long-animation-frame" }); } catch { /* older Chrome */ }
  });
  const t0 = Date.now();
  while (Date.now() - t0 < 5000) for (const p of pts) {
    for (let k = 0; k < 6; k++) { await pg.mouse.move(p.x + (k % 4) * 3 - 4, p.y + (k % 3) * 2 - 2); await pg.waitForTimeout(16); }
    await pg.mouse.move(p.x + 60, p.y + 40, { steps: 3 });
    if (Date.now() - t0 >= 5000) break;
  }
  const f = await pg.evaluate(() => { window.__run = false; return window.__f.slice(1); });
  const lt = await pg.evaluate(() => window.__lt);
  const loaf = await pg.evaluate(() => window.__loaf);
  const m1 = Object.fromEntries((await c.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
  const { profile } = await c.send("Profiler.stop");
  await c.send("Emulation.setCPUThrottlingRate", { rate: 1 });
  f.sort((x, y) => x - y);
  const q = (p) => +f[Math.min(f.length - 1, Math.floor(p * f.length))].toFixed(1);
  const self = new Map(); const byId = new Map(profile.nodes.map((n) => [n.id, n]));
  profile.samples.forEach((id, i) => { const n = byId.get(id); const k = `${n.callFrame.functionName || "(anon)"} ${n.callFrame.url.split("/").pop()}:${n.callFrame.lineNumber}`; self.set(k, (self.get(k) || 0) + (profile.timeDeltas[i] || 0)); });
  // Who calls the hot functions: the six frames above each, by self time.
  const parent = new Map(); for (const n of profile.nodes) for (const ch of n.children ?? []) parent.set(ch, n.id);
  const hot = new Set(["render", "offsetMap", "layoutNextLine", "getBoundingClientRect", "replaceChildren", "widthOf", "drawBoxes", "elementFromPoint"]);
  const chains = new Map();
  profile.samples.forEach((id, i) => { let n = byId.get(id); if (!hot.has(n.callFrame.functionName)) return; const path = []; for (let k = 0, x = n; x && k < 7; k++, x = byId.get(parent.get(x.id))) path.push(x.callFrame.functionName || "(anon)"); const key = path.join(" < "); chains.set(key, (chains.get(key) || 0) + (profile.timeDeltas[i] || 0)); });
  const callers = [...chains.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10).map(([k, v]) => `${(v / 1000).toFixed(0)}ms ${k}`);
  const d = (k) => +(m1[k] - m0[k]).toFixed(k.endsWith("Duration") ? 3 : 0);
  return { cpu: `${rate}x`, targets: pts.map((p) => p.t), frames: f.length, p50: q(0.5), p95: q(0.95), max: +f.at(-1).toFixed(1), over25: f.filter((v) => v > 25).length,
    longtasks: lt.length, longest: Math.max(0, ...lt), loaf: loaf.slice(0, 6),
    recalcs: d("RecalcStyleCount"), recalcMs: Math.round(d("RecalcStyleDuration") * 1000), layouts: d("LayoutCount"), layoutMs: Math.round(d("LayoutDuration") * 1000), scriptMs: Math.round(d("ScriptDuration") * 1000),
    callers, top: [...self.entries()].sort((a, b) => b[1] - a[1]).slice(0, 12).map(([k, v]) => `${(v / 1000).toFixed(0)}ms ${k}`) };
}
const res = [await sweep(1), await sweep(4)];
console.log(JSON.stringify(res, null, 1));
writeFileSync(`${out}/trace.json`, JSON.stringify(res, null, 1));
// Shots for the visuals: hovering the knob (crosshair?), the boxes up close, the Endings popup.
const kb = await knob.boundingBox();
await pg.mouse.move(kb.x + kb.width / 2, kb.y + kb.height / 2); await pg.waitForTimeout(400); await shot("hover-knob");
const bx = await pg.locator(".sp-boxes > i:not([hidden])").first().boundingBox();
if (bx) { await pg.mouse.move(bx.x + 10, bx.y + 5); await pg.waitForTimeout(400); await shot("hover-box"); }
const end = pg.locator(".sp-chips [data-chip=endings]:visible");
if (await end.count()) { await end.click(); await pg.waitForTimeout(2500); await shot("endings"); await pg.keyboard.press("Escape"); }
await b.close();
