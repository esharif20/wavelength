// 6x-throttled frame trace of a live window resize on the mock build (?heavy=1): the width sweeps 1280 -> 1920 -> 1280
// one step a frame (CDP viewport override), on Jobs and on Search. Prints frame gaps and long animation frames.
// BASE=<url of mock.html> (default the :5203 preview).
import { chromium } from "playwright-core";
const base = process.env.BASE ?? "http://localhost:5203/mock.html";
const b = await chromium.launch({ channel: "chrome" });
for (const view of ["jobs", "search"]) {
  const page = await (await b.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
  await page.addInitScript(() => {
    sessionStorage.setItem("wl-seen", "1"); localStorage.setItem("wl.jobs.tour", "done"); localStorage.setItem("wl-sound-hint", "1");
    const w = window; w.__lag = { frames: [], loaf: [], rs: [] }; addEventListener('resize', () => w.__lag.rs.push([innerWidth, performance.now()]));
    const tick = (t) => { w.__lag.frames.push(t); requestAnimationFrame(tick); }; requestAnimationFrame(tick);
    new PerformanceObserver((l) => { for (const e of l.getEntries()) w.__lag.loaf.push({ start: e.startTime, dur: e.duration, work: (e.renderStart || e.startTime + e.duration) - e.startTime, render: e.startTime + e.duration - (e.renderStart || e.startTime + e.duration), sl: e.startTime + e.duration - (e.styleAndLayoutStart || e.startTime + e.duration), scripts: (e.scripts || []).map((x) => `${x.invoker}:${Math.round(x.duration)}`).join(' ') }); }).observe({ type: "long-animation-frame", buffered: true });
  });
  await page.goto(`${base}?theme=light&heavy=1#/${view}`); await page.waitForTimeout(3000);
  // PIN=fs pins the type tokens, PIN=all also the side columns, to their px at load (isolates what the fluid tokens cost).
  if (process.env.PIN) await page.evaluate((all) => { const cs = getComputedStyle(document.documentElement), r = document.documentElement.style;
    for (const n of ["small","label","meta","data","tab","body","lede","panel","item","object","figure"]) for (const p of ["--fs-", "--lh-"]) { const probe = document.createElement("div"); probe.style.width = `var(${p}${n})`; document.body.append(probe); const px = probe.getBoundingClientRect().width; probe.remove(); if (px) r.setProperty(p + n, px + "px"); }
    if (all) for (const n of ["--list-w", "--details-w"]) { const probe = document.createElement("div"); probe.style.width = `var(${n})`; document.body.append(probe); r.setProperty(n, probe.getBoundingClientRect().width + "px"); probe.remove(); } }, process.env.PIN === "all");
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 6 });
  await page.evaluate(() => { window.__lag.frames.length = 0; window.__lag.loaf.length = 0; });
  const t0 = await page.evaluate(() => performance.now());
  const widths = [];
  for (let w = 1280; w <= 1920; w += 16) widths.push(w);
  for (let w = 1920; w >= 1280; w -= 16) widths.push(w);
  for (const w of widths) { await cdp.send("Emulation.setDeviceMetricsOverride", { width: w, height: 900, deviceScaleFactor: 1, mobile: false }); await page.waitForTimeout(16); }
  const lag = await page.evaluate(() => ({ frames: window.__lag.frames.slice(), loaf: window.__lag.loaf.slice(), rs: window.__lag.rs.slice() }));
  const f = lag.frames.filter((t) => t >= t0), d = f.slice(1).map((t, i) => t - f[i]).sort((a, b) => a - b);
  const q = (p) => +(d[Math.min(d.length - 1, Math.floor(p * d.length))] ?? 0).toFixed(1);
  const L = lag.loaf.filter((e) => e.start >= t0); const loaf = L.map((e) => Math.round(e.dur));
  if (process.env.WIDTHS) console.log('  long at widths', L.filter((e) => e.dur > 50).map((e) => { let w = 0; for (const [x, t] of lag.rs) if (t <= e.start + e.dur) w = x; return `${w}:${Math.round(e.dur)}`; }).join(' '));
  if (process.env.DETAIL) for (const e of L.sort((a, b) => b.dur - a.dur).slice(0, 5)) console.log('  loaf', Math.round(e.dur), 'work', Math.round(e.work), 'render', Math.round(e.render), 'styleLayout', Math.round(e.sl), e.scripts);
  console.log(JSON.stringify({ view, steps: widths.length, frames: d.length, p50: q(0.5), p95: q(0.95), max: +(d.at(-1) ?? 0).toFixed(1), over17: d.filter((x) => x > 17).length, loafMax: loaf.length ? Math.max(...loaf) : 0, loafs: loaf.length }));
  await page.context().close();
}
await b.close();
