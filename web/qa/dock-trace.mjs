// 6x-throttled frame trace of the Live dock on the mock build (fictional sample data plus 200 simulated arrivals).
// Phases: radar sweep idle, hover across the radar, pipeline replay, an arrival glow. Prints rAF frame gaps and
// long animation frames per phase. Usage: vite preview of qa/vite.mockperf.config.ts on :5203, then
// node qa/dock-trace.mjs
import { chromium } from "playwright-core";
const b = await chromium.launch({ channel: "chrome" });
const page = await (await b.newContext({ viewport: { width: 1512, height: 982 } })).newPage();
await page.addInitScript(() => {
  localStorage.setItem("wl.jobs.tour", "done"); localStorage.setItem("wl-sound-hint", "1");
  const w = window; w.__lag = { frames: [], loaf: [] };
  const tick = (t) => { w.__lag.frames.push(t); requestAnimationFrame(tick); }; requestAnimationFrame(tick);
  new PerformanceObserver((l) => { for (const e of l.getEntries()) w.__lag.loaf.push({ start: e.startTime, dur: e.duration, scripts: (e.scripts ?? []).map((s) => `${s.invoker} ${Math.round(s.duration)}ms`) }); }).observe({ type: "long-animation-frame", buffered: true });
});
await page.goto("http://localhost:5203/mock.html?theme=light&devtools&jobs=sample#/jobs");
const dock = page.getByRole("region", { name: "Live" });
await dock.waitFor();
if (await dock.getByRole("button", { name: "Show" }).count()) await dock.getByRole("button", { name: "Show" }).click();
// Heavy data: 200 arrivals, unthrottled and unmeasured.
await page.evaluate(async () => { const btn = [...document.querySelectorAll("button")].find((x) => x.textContent === "Simulate arrival"); for (let i = 0; i < 200; i++) { btn.click(); await new Promise((r) => setTimeout(r, 4)); } });
await page.waitForTimeout(3500);
if (process.env.SHOT) await dock.screenshot({ path: process.env.SHOT });
const cdp = await page.context().newCDPSession(page);
await cdp.send("Emulation.setCPUThrottlingRate", { rate: 6 });
const box = await dock.locator("canvas").boundingBox();
const mark = () => page.evaluate(() => performance.now());
const phase = async (name, fn) => {
  await page.evaluate(() => { window.__lag.frames.length = 0; window.__lag.loaf.length = 0; });
  const t0 = await mark(); await fn(); const t1 = await mark();
  const lag = await page.evaluate(() => ({ frames: window.__lag.frames.slice(), loaf: window.__lag.loaf.slice() }));
  const f = lag.frames.filter((t) => t >= t0 && t <= t1), d = f.slice(1).map((t, i) => t - f[i]).sort((a, b) => a - b);
  const q = (p) => +(d[Math.min(d.length - 1, Math.floor(p * d.length))] ?? 0).toFixed(1);
  const gaps = f.slice(1).map((t, i) => [f[i], t - f[i]]).filter(([, g]) => g > 25).map(([t, g]) => `${Math.round(t - t0)}+${Math.round(g)}`);
  return { name, gaps, frames: d.length, p50: q(0.5), p95: q(0.95), max: +(d.at(-1) ?? 0).toFixed(1), over: d.filter((x) => x > 25).length, loaf: lag.loaf.filter((e) => e.start >= t0).map((e) => `${Math.round(e.dur)}ms ${e.scripts.join(", ")}`) };
};
const out = [];
out.push(await phase("radar idle", () => page.waitForTimeout(4000)));
out.push(await phase("radar hover", async () => { for (let i = 0; i < 80; i++) await page.mouse.move(box.x + box.width * (0.3 + 0.4 * (i / 80)), box.y + box.height * (0.2 + 0.6 * Math.abs(Math.sin(i / 7)))); }));
await page.mouse.move(0, 0);
out.push(await phase("radar arrival", async () => { await dock.getByRole("button", { name: "Simulate arrival" }).click(); await page.waitForTimeout(2500); }));
if (process.env.TRACE) await b.startTracing(page, { path: process.env.TRACE, categories: ["devtools.timeline", "disabled-by-default-devtools.timeline", "v8.gc", "blink.user_timing"] });
out.push(await phase("pipeline replay", async () => { await page.evaluate(() => performance.mark("pipe-click")); await dock.getByRole("radio", { name: "Pipeline" }).click(); await page.waitForTimeout(4000); }));
if (process.env.TRACE) await b.stopTracing();
out.push(await phase("toggle x6", async () => { for (let i = 0; i < 3; i++) { await dock.getByRole("radio", { name: "Radar" }).click(); await page.waitForTimeout(600); await dock.getByRole("radio", { name: "Pipeline" }).click(); await page.waitForTimeout(600); } }));
console.log(JSON.stringify({ blips: await dock.locator("canvas").getAttribute("aria-label"), phases: out }, null, 1));
await b.close();
