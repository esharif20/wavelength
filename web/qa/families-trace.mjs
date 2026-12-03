// 6x-throttled frame trace of Market > Families on the mock build with ?heavy=1 (ten fictional families of 14
// skills). Phases: scroll the grid, hover across chips, switch Skills -> Families. Prints rAF frame gaps and long
// animation frames per phase. SHOTS=<dir> also saves 1512 shots of the sample (not heavy) families and the CV ask.
// Usage: vite preview of qa/vite.mockperf.config.ts on :5203, then node qa/families-trace.mjs
import { chromium } from "playwright-core";
const b = await chromium.launch({ channel: "chrome" });
const ctx = await b.newContext({ viewport: { width: 1512, height: 982 } });
const page = await ctx.newPage();
await page.addInitScript(() => {
  localStorage.setItem("wl.jobs.tour", "done"); localStorage.setItem("wl-sound-hint", "1");
  const w = window; w.__lag = { frames: [], loaf: [] };
  const tick = (t) => { w.__lag.frames.push(t); requestAnimationFrame(tick); }; requestAnimationFrame(tick);
  new PerformanceObserver((l) => { for (const e of l.getEntries()) w.__lag.loaf.push({ start: e.startTime, dur: e.duration, scripts: (e.scripts ?? []).map((s) => `${s.invoker} ${Math.round(s.duration)}ms`) }); }).observe({ type: "long-animation-frame", buffered: true });
});
if (process.env.SHOTS) {
  const shot = await ctx.newPage();
  await shot.addInitScript(() => { localStorage.setItem("wl.jobs.tour", "done"); localStorage.setItem("wl-sound-hint", "1"); });
  await shot.goto("http://localhost:5203/mock.html?theme=light#/search");
  const list = shot.getByRole("list", { name: "Role families" });
  await list.waitFor();
  await shot.waitForTimeout(800);
  await shot.screenshot({ path: `${process.env.SHOTS}/1512-search-families.png` });
  await shot.getByRole("region", { name: "Market" }).screenshot({ path: `${process.env.SHOTS}/1512-market-families.png` });
  // The mock site has no latex behind its editor, so the ask is shot on the fictional sample CV ("What we read").
  const href = await list.getByRole("link").filter({ hasText: /\+\d/ }).first().getAttribute("href");
  await shot.goto(`http://localhost:5203/mock.html?theme=light&jobs=sample${href}`);
  await shot.getByText("Name it in a bullet where you used it.").waitFor();
  await shot.waitForTimeout(1200);
  await shot.screenshot({ path: `${process.env.SHOTS}/1512-profile-ask.png` });
  await shot.close();
}
await page.goto("http://localhost:5203/mock.html?theme=light&heavy=1#/search");
const list = page.getByRole("list", { name: "Role families" });
await list.waitFor();
await page.waitForTimeout(1500);
const n = await list.locator("li.fam").count(), chips = await list.locator(".fam-chip").count();
const pre = await page.evaluate(() => ({ panel: !!document.querySelector(".scroll[aria-label=\"Market\"]"), table: [...document.querySelectorAll("caption")].some((c) => c.textContent.includes("Skills by companies")), ric: typeof requestIdleCallback }));
if (process.env.PROBE) console.log(JSON.stringify(pre));
// Tabs are clicked by position with raw input: locator.click() runs Playwright's actionability script (hit tests,
// layout reads) inside the measured frame.
const tabAt = {};
for (const name of ["Skills", "Families"]) { const r = await page.getByRole("tab", { name }).boundingBox(); tabAt[name] = [r.x + r.width / 2, r.y + r.height / 2]; }
const tab = (name) => page.mouse.click(...tabAt[name]);
const cdp = await page.context().newCDPSession(page);
await cdp.send("Emulation.setCPUThrottlingRate", { rate: 6 });
const mark = () => page.evaluate(() => performance.now());
const phase = async (name, fn) => {
  await page.evaluate(() => { window.__lag.frames.length = 0; window.__lag.loaf.length = 0; });
  const t0 = await mark(); await fn(); const t1 = await mark();
  const lag = await page.evaluate(() => ({ frames: window.__lag.frames.slice(), loaf: window.__lag.loaf.slice() }));
  const f = lag.frames.filter((t) => t >= t0 && t <= t1), d = f.slice(1).map((t, i) => t - f[i]).sort((a, b) => a - b);
  const q = (p) => +(d[Math.min(d.length - 1, Math.floor(p * d.length))] ?? 0).toFixed(1);
  return { name, frames: d.length, p50: q(0.5), p95: q(0.95), max: +(d.at(-1) ?? 0).toFixed(1), over: d.filter((x) => x > 17).length, loaf: lag.loaf.filter((e) => e.start >= t0).map((e) => `${Math.round(e.dur)}ms ${e.scripts.join(", ")}`) };
};
const box = await page.getByRole("tabpanel", { name: "Families" }).or(list).first().boundingBox();
const out = [];
const scroll = async () => {
  await page.mouse.move(box.x + box.width / 2, box.y + Math.min(box.height, 300) / 2);
  for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, 60); await page.waitForTimeout(16); }
  for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, -60); await page.waitForTimeout(16); }
};
// The page's first wheel costs one ~75 ms frame wherever it lands (measured on the results table, which this view
// does not own); it is spent here, unmeasured, so the phases show the Families grid's own cost.
{
  const rb = await page.getByRole("table", { name: /Search results/ }).boundingBox();
  await page.mouse.move(rb.x + rb.width / 2, rb.y + 120); for (let i = 0; i < 10; i++) { await page.mouse.wheel(0, 60); await page.waitForTimeout(16); }
  await page.waitForTimeout(500);
  // Likewise the first click: the app focuses <main> on every route, and the first focus out of it restyles about
  // 930 elements (a 45 to 88 ms frame at 6x, on whichever control is clicked first). Spent here on a heading.
  const h = await page.getByRole("heading", { name: "Market" }).boundingBox();
  await page.mouse.click(h.x + 5, h.y + 5); await page.waitForTimeout(800);
}
// Noise floor: nothing moves, so any frame over 17 ms here is the machine, not the page.
out.push(await phase("idle", () => page.waitForTimeout(2000)));
out.push(await phase("scroll", scroll));
out.push(await phase("scroll again", scroll));
out.push(await phase("hover chips", async () => {
  const cs = await list.locator("a.fam-chip").all();
  for (const c of cs.slice(0, 40)) { const r = await c.boundingBox(); if (r) await page.mouse.move(r.x + r.width / 2, r.y + r.height / 2); }
}));
for (let i = 0; i < 2; i++) {
  out.push(await phase(`to skills ${i + 1}`, async () => { await tab("Skills"); await page.waitForTimeout(600); }));
  out.push(await phase(`to families ${i + 1}`, async () => { await tab("Families"); await page.waitForTimeout(600); }));
}
for (const p of out) console.log(JSON.stringify(p));
console.log(JSON.stringify({ families: n, chips }));
await b.close();
