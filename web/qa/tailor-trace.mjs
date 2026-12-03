// Tailor lag trace: drags the Me <-> Job ladder dial and the requirement spider on Tailor
// on the mock build with the dense fictional profile, as a real user with a
// Chrome performance trace. Same probes and per-drag numbers as lag-trace.mjs.
//
//   npx vite build --config qa/vite.mockperf.config.ts && npx vite preview --config qa/vite.mockperf.config.ts &
//   CPU_THROTTLE=6 node qa/tailor-trace.mjs http://localhost:5203 qa/out/tailor
//
// Mock data only (fictional); traces go to outdir, which should not be committed.
import { chromium } from "playwright-core";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";

const site = process.argv[2] ?? "http://localhost:5203";
const out = process.argv[3] ?? "qa/out/tailor";
const throttle = Number(process.env.CPU_THROTTLE ?? 6);
// The sample job with the longest ladder list (18 bullets) and requirements for the spider.
const job = process.env.JOB ?? "daa66d13ee9bf456";
mkdirSync(out, { recursive: true });

const browser = await chromium.launch({ channel: "chrome" });
const ctx = await browser.newContext({ viewport: { width: 1512, height: 982 } });
const page = await ctx.newPage();
await page.addInitScript((off) => { try { localStorage.setItem("wl.jobs.tour", "done"); if (off) localStorage.setItem("wl-sound", "off"); } catch { /* private mode */ } }, process.env.SOUND_OFF === "1");
await page.goto(`${site}/mock.html?as=owner&theme=light&heavy=1&pdf=1#/tailor/${job}`);
await page.getByRole("slider", { name: "Me ↔ Job" }).waitFor({ timeout: 60000 });
await page.waitForTimeout(2500);
for (let i = 0; i < 3 && await page.locator(".tour-root").count(); i++) {
  await page.locator(".tour-root").getByRole("button", { name: "Skip" }).click().catch(() => page.keyboard.press("Escape"));
  await page.waitForTimeout(400);
}
// EXPERIMENT_CSS: extra CSS injected before tracing, to test a hypothesis without a rebuild.
if (process.env.EXPERIMENT_CSS) await page.addStyleTag({ content: process.env.EXPERIMENT_CSS });
const cdp = await ctx.newCDPSession(page);
if (throttle > 1) await cdp.send("Emulation.setCPUThrottlingRate", { rate: throttle });
await page.evaluate(() => {
  const w = window;
  w.__lag = { frames: [], loaf: [] };
  const tick = (t) => { w.__lag.frames.push(t); requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
  try {
    new PerformanceObserver((l) => { for (const e of l.getEntries()) w.__lag.loaf.push({ start: e.startTime, dur: e.duration, block: e.blockingDuration, scripts: (e.scripts ?? []).map((s) => ({ inv: s.invoker, dur: s.duration, forced: s.forcedStyleAndLayoutDuration })) }); })
      .observe({ type: "long-animation-frame", buffered: false });
  } catch { /* older Chrome */ }
});
const requests = [];
page.on("request", (q) => { if (!/\.(js|css|woff2?|png|svg|tsx?|mjs)(\?|$)/.test(q.url())) requests.push({ q, t: Date.now(), method: q.method(), path: new URL(q.url()).pathname }); });
const order = async () => [];
const same = () => 0;

async function box(sel, nth = 0) {
  const l = page.locator(sel).nth(nth);
  await l.scrollIntoViewIfNeeded();
  const b = await l.boundingBox();
  if (!b) throw new Error(`no box for ${sel}`);
  return b;
}

// One drag: press, 60 moves one frame apart, release, then 3 s to settle.
// path(f) is the pointer offset at fraction f; "inward" runs 70% of the way
// to the radar's centre and back out to 40%, so the weight surely changes.
async function drag(name, sel, path, valueSel = sel) {
  const b = await box(sel);
  const x0 = b.x + b.width / 2, y0 = b.y + b.height / 2;
  if (path === "inward") {
    const r = await page.locator(sel).first().locator("xpath=ancestor::*[@aria-label='Concept weights'][1]").boundingBox();
    const cx = r.x + r.width / 2 - x0, cy = r.y + r.height / 2 - y0;
    path = (f) => { const k = f < 0.7 ? f : 0.7 - (f - 0.7); return [cx * k, cy * k]; };
  }
  const v0 = await page.locator(valueSel).first().getAttribute("aria-valuenow");
  const o0 = await order();
  await page.waitForTimeout(500);
  const t0 = await page.evaluate(() => performance.now());
  const w0 = Date.now();
  await browser.startTracing(page, { path: `${out}/${name}.json`, categories: ["devtools.timeline", "disabled-by-default-devtools.timeline", "blink.user_timing", "v8.execute", ...(process.env.INVAL ? ["disabled-by-default-devtools.timeline.invalidationTracking"] : []), ...(process.env.EXTRA_CATS ? process.env.EXTRA_CATS.split(",") : [])] });
  await page.mouse.move(x0, y0);
  // A person rests on the thumb before pressing; without the dwell the hover events land in the press frame.
  await page.waitForTimeout(150);
  await page.mouse.down();
  for (let i = 1; i <= 60; i++) {
    const [dx, dy] = path(i / 60);
    await page.mouse.move(x0 + dx, y0 + dy);
    await page.waitForTimeout(16);
  }
  const tUp = await page.evaluate(() => performance.now());
  const wUp = Date.now();
  const vUp = await page.locator(valueSel).first().getAttribute("aria-valuenow");
  const oUp = await order();
  await page.mouse.up();
  // When the server's list lands: poll the order until it changes or 4 s pass.
  let oSrv = oUp, landed = null;
  for (let i = 0; i < 80; i++) { await page.waitForTimeout(50); const o = await order(); if (o.join() !== oUp.join()) { oSrv = o; landed = Date.now() - wUp; break; } }
  await page.waitForTimeout(1500);
  await browser.stopTracing();
  const t1 = await page.evaluate(() => performance.now());
  const lag = await page.evaluate(() => { const l = window.__lag; const o = { frames: l.frames.slice(), loaf: l.loaf.slice() }; l.frames.length = 0; l.loaf.length = 0; return o; });
  const deltas = (a, b) => { const f = lag.frames.filter((t) => t >= a && t <= b); return f.slice(1).map((t, i) => t - f[i]); };
  const stats = (d) => { const s = [...d].sort((a, b) => a - b); const q = (p) => s[Math.min(s.length - 1, Math.floor(p * s.length))] ?? 0; return { frames: d.length, p50: +q(0.5).toFixed(1), p95: +q(0.95).toFixed(1), max: +(s.at(-1) ?? 0).toFixed(1), over16: d.filter((x) => x > 16.7 * 1.5).length }; };
  return {
    name, moved: `${v0} -> ${vUp}`,
    reorder: { duringDrag: o0.join() !== oUp.join(), keptAtRelease: `${same(o0, oUp)}/${o0.length} rows in place`, serverChangedIt: landed !== null, serverLandedMs: landed, serverVsClient: `${same(oUp, oSrv)}/${oUp.length} rows where the drag left them`, scoresChanged: o0.map((x) => x.split("|")[1]).join() !== oUp.map((x) => x.split("|")[1]).join() },
    during: stats(deltas(t0, tUp)),
    after: stats(deltas(tUp, t1)),
    loafDuring: lag.loaf.filter((e) => e.start >= t0 && e.start < tUp).map(trim),
    loafAfter: lag.loaf.filter((e) => e.start >= tUp && e.start < t1).map(trim),
    apiDuring: requests.filter((q) => q.t >= w0 && q.t < wUp).map((q) => `${q.method} ${q.path}`),
    apiAfter: requests.filter((q) => q.t >= wUp).map((q) => `${q.method} ${q.path} +${q.t - wUp}ms took ${q.ms ?? "?"}ms`),
    trace: analyse(`${out}/${name}.json`),
  };
}
const trim = (e) => ({ dur: Math.round(e.dur), block: Math.round(e.block), scripts: e.scripts.filter((s) => s.dur > 2).map((s) => `${s.inv} ${Math.round(s.dur)}ms forced ${Math.round(s.forced ?? 0)}ms`).slice(0, 4) });

// From the trace: time per pointermove dispatch, and Layout / style work
// inside script (forced) versus in the frame's own rendering step.
function analyse(file) {
  const ev = JSON.parse(readFileSync(file, "utf8")).traceEvents ?? [];
  const main = (() => { const c = {}; for (const e of ev) if (e.name === "EventDispatch") c[`${e.pid}:${e.tid}`] = (c[`${e.pid}:${e.tid}`] ?? 0) + 1; return Object.entries(c).sort((a, b) => b[1] - a[1])[0]?.[0]; })();
  const on = ev.filter((e) => `${e.pid}:${e.tid}` === main && e.ph === "X");
  const moves = on.filter((e) => e.name === "EventDispatch" && e.args?.data?.type === "pointermove");
  const ups = on.filter((e) => e.name === "EventDispatch" && e.args?.data?.type === "pointerup");
  const scripts = on.filter((e) => ["FunctionCall", "EventDispatch", "TimerFire", "FireAnimationFrame", "RunMicrotasks"].includes(e.name));
  const inside = (e) => scripts.some((s) => s !== e && s.ts <= e.ts && e.ts + (e.dur ?? 0) <= s.ts + s.dur);
  const layouts = on.filter((e) => e.name === "Layout");
  const styles = on.filter((e) => e.name === "UpdateLayoutTree" || e.name === "RecalculateStyles");
  const ms = (a) => +(a.reduce((s, e) => s + (e.dur ?? 0), 0) / 1000).toFixed(1);
  const up = ups[0]?.ts ?? Infinity;
  const pre = (a) => a.filter((e) => e.ts < up), post = (a) => a.filter((e) => e.ts >= up);
  const forced = layouts.filter(inside);
  const sum = (a) => +(a.reduce((s, e) => s + (e.dur ?? 0), 0) / 1000).toFixed(1);
  return {
    pointermoves: moves.length,
    moveMs: { mean: moves.length ? +(sum(moves) / moves.length).toFixed(1) : 0, max: +((Math.max(0, ...moves.map((e) => e.dur ?? 0))) / 1000).toFixed(1) },
    layoutDuring: { count: pre(layouts).length, ms: ms(pre(layouts)), forced: pre(forced).length, forcedMs: ms(pre(forced)) },
    styleDuringMs: ms(pre(styles)),
    paintDuringMs: ms(pre(on.filter((e) => e.name === "Paint"))),
    layoutAfter: { count: post(layouts).length, ms: ms(post(layouts)), forced: post(forced).length },
    scriptAfterMs: ms(post(scripts.filter((e) => !inside(e)))),
    pointerupMs: ups[0] ? +((ups[0].dur ?? 0) / 1000).toFixed(1) : null,
  };
}

const res = { site, throttle, job };
const only = process.env.ONLY ?? "ladder,spider";
// WARMUP=1: one untraced ladder drag first, to tell a first-interaction cost from a per-drag one.
if (process.env.WARMUP === "click") { await page.mouse.click(700, 960); await page.waitForTimeout(2500); }
if (process.env.WARMUP === "key") { await page.getByRole("slider", { name: "Me ↔ Job" }).focus(); await page.keyboard.press("ArrowRight"); await page.keyboard.press("Home"); await page.waitForTimeout(2500); }
if (process.env.WARMUP === "1") {
  const b = await box('.dial-track:has([aria-labelledby="ladder-label"])');
  await page.mouse.move(b.x + 5, b.y + b.height / 2); await page.mouse.down();
  await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2, { steps: 5 }); await page.mouse.up();
  await page.getByRole("slider", { name: "Me ↔ Job" }).focus(); await page.keyboard.press("Home");
  await page.waitForTimeout(2500);
}
if (only.includes("ladder")) res.ladder = await drag("ladder", '.dial-track:has([aria-labelledby="ladder-label"])', (f) => [-120 + f * 240, 0], '[role="slider"][aria-labelledby="ladder-label"]');
if (only.includes("spider")) {
await page.getByRole("button", { name: "Lean all bullets" }).click();
await page.waitForTimeout(1500);
res.spider = await drag("spider", '.pane-spider [aria-label="Concept weights"] [role="slider"]', "inward");
}
writeFileSync(`${out}/summary.json`, JSON.stringify(res, null, 2));
console.log(JSON.stringify(res, null, 2));
await browser.close();
