// Lag trace (.tsf/review/lag.md): drags the Steer spoke on the stage, the Why
// column's small spider and the Stretch dial on a live site as a real user,
// with a Chrome performance trace, and prints per-drag numbers: frame times,
// main-thread work per pointermove, forced layouts, and the api calls made
// during the drag versus after release.
//
//   WL_E2E_PASSWORD="$(gcloud secrets versions access latest --secret wl-e2e-password)" \
//   WL_API_KEY=<public web apiKey> node qa/lag-trace.mjs [site] [outdir]
//
// The password and tokens are read from the env and never printed. Traces
// (job titles in them) go to outdir, which should not be committed.
import { chromium } from "playwright-core";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";

const site = process.argv[2] ?? "https://wavelength-es01.web.app";
const out = process.argv[3] ?? "/tmp/wl-lag";
const email = process.env.WL_E2E_EMAIL ?? "wl-e2e@example.com";
const password = process.env.WL_E2E_PASSWORD;
const apiKey = process.env.WL_API_KEY;
const throttle = Number(process.env.CPU_THROTTLE ?? 1);
// SAMPLE=1: the local mock build (site = a vite server), no sign-in; for checking a fix before it ships.
const sample = process.env.SAMPLE === "1";
if (!sample && (!password || !apiKey)) throw new Error("set WL_E2E_PASSWORD and WL_API_KEY");
mkdirSync(out, { recursive: true });

const r = sample ? null : await fetch(`https://identitytoolkit.googleapis.com/v1/accounts:signInWithPassword?key=${apiKey}`, {
  method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email, password, returnSecureToken: true }),
});
if (r && !r.ok) throw new Error(`sign-in failed: HTTP ${r.status}`);
const tok = r ? await r.json() : null;

const browser = await chromium.launch({ channel: "chrome" });
const ctx = await browser.newContext({ viewport: { width: 1512, height: 982 } });
const page = await ctx.newPage();
if (!sample) await page.goto(site + "/");
// Firebase Auth keeps the signed-in user in IndexedDB; seed it as the SDK writes it.
if (!sample) await page.evaluate(({ tok, apiKey, email }) => new Promise((ok, bad) => {
  const open = indexedDB.open("firebaseLocalStorageDb", 1);
  open.onupgradeneeded = () => open.result.createObjectStore("firebaseLocalStorage", { keyPath: "fbase_key" });
  open.onerror = () => bad(open.error);
  open.onsuccess = () => {
    const now = Date.now();
    const value = {
      uid: tok.localId, email, emailVerified: false, isAnonymous: false, apiKey, appName: "[DEFAULT]",
      providerData: [{ providerId: "password", uid: email, email, displayName: null, phoneNumber: null, photoURL: null }],
      stsTokenManager: { refreshToken: tok.refreshToken, accessToken: tok.idToken, expirationTime: now + Number(tok.expiresIn) * 1000 },
      createdAt: String(now), lastLoginAt: String(now),
    };
    const tx = open.result.transaction("firebaseLocalStorage", "readwrite");
    tx.objectStore("firebaseLocalStorage").put({ fbase_key: `firebase:authUser:${apiKey}:[DEFAULT]`, value });
    tx.oncomplete = () => ok(); tx.onerror = () => bad(tx.error);
  };
}), { tok, apiKey, email });
await page.addInitScript(() => { try { localStorage.setItem("wl.jobs.tour", "done"); } catch { /* private mode */ } });
// A full inbox: INBOX_N pads the real /inbox reply with copies of its own
// jobs (new ids) so ranking and the list carry that many; 0 leaves it real.
const inboxN = Number(process.env.INBOX_N ?? 0);
const inboxSeen = {};
await page.route(/\/inbox(\?|$)/, async (route) => {
  const res = await route.fetch();
  const body = await res.json();
  const n = (k) => (k === "below" ? body.below?.items?.length : body[k]?.length) ?? 0;
  Object.assign(inboxSeen, { top: n("top"), below: n("below"), older: body.older?.items?.length ?? 0 });
  if (inboxN > 0) {
    const pool = [...(body.top ?? []), ...(body.below?.items ?? [])];
    const pad = (arr, want) => { const out = [...arr]; for (let i = 0; out.length < want && pool.length; i++) { const c = structuredClone(pool[i % pool.length]); c.event_id = `${c.event_id}-pad${i}`; if (c.event) c.event = { ...c.event, id: `${c.event.id ?? c.event_id}-pad${i}` }; out.push(c); } return out; };
    body.top = pad(body.top ?? [], Math.ceil(inboxN / 3));
    if (body.below) body.below.items = pad(body.below.items ?? [], inboxN - body.top.length);
  }
  await route.fulfill({ response: res, json: body });
});
// HEAVY=1 (sample only): the dense fictional profile and jobs (src/mock/heavy.ts).
const heavy = sample && process.env.HEAVY === "1";
await page.goto(sample ? `${site}/mock.html?as=owner&theme=light${heavy ? "&heavy=1" : ""}#/jobs` : site + "/#/jobs");
// The page may open on Tailor (a kept job), where the dials step aside: wait for the stage, skip the tour, open Why it fits.
await page.getByRole("tab", { name: "Why it fits" }).waitFor({ timeout: 60000 });
await page.waitForTimeout(2500);
// The first-visit tour covers the page: skip it if it shows.
for (let i = 0; i < 3 && await page.locator(".tour-root").count(); i++) {
  await page.locator(".tour-root").getByRole("button", { name: "Skip" }).click().catch(() => page.keyboard.press("Escape"));
  await page.waitForTimeout(400);
}
await page.getByRole("tab", { name: "Why it fits" }).click();
await page.waitForSelector('[aria-label="Concept weights"] [role="slider"]', { timeout: 30000 });
const cdp = await ctx.newCDPSession(page);
if (throttle > 1) await cdp.send("Emulation.setCPUThrottlingRate", { rate: throttle });

// In-page probes: every frame's timestamp and long animation frames with their scripts.
await page.evaluate(() => {
  const w = window;
  w.__lag = { frames: [], loaf: [] };
  const tick = (t) => { w.__lag.frames.push(t); requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
  try {
    new PerformanceObserver((l) => { for (const e of l.getEntries()) w.__lag.loaf.push({ start: e.startTime, dur: e.duration, block: e.blockingDuration, style: e.styleAndLayoutStart ? e.startTime + e.duration - e.styleAndLayoutStart : 0, scripts: (e.scripts ?? []).map((s) => ({ inv: s.invoker, dur: s.duration, forced: s.forcedStyleAndLayoutDuration })) }); })
      .observe({ type: "long-animation-frame", buffered: false });
  } catch { /* older Chrome */ }
});

const requests = [];
page.on("requestfinished", async (q) => { const t = q.timing(); const hit = requests.find((x) => x.q === q); if (hit) hit.ms = Math.round(t.responseEnd); });
page.on("request", (q) => { if (!/\.(js|css|woff2?|png|svg)(\?|$)/.test(q.url())) requests.push({ q, t: Date.now(), method: q.method(), path: new URL(q.url()).pathname }); });
// The list's order: the first 12 rows' names, to see when it re-ranks.
const order = () => page.locator("button.delivery-row").evaluateAll((b) => b.slice(0, 12).map((x) => (x.getAttribute("aria-label") ?? "").split(",")[0] + "|" + (x.querySelector(".t-data")?.textContent ?? "")));
const same = (a, b) => a.filter((x, i) => b[i] === x).length;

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
  await browser.startTracing(page, { path: `${out}/${name}.json`, categories: ["devtools.timeline", "disabled-by-default-devtools.timeline", "blink.user_timing", "v8.execute"] });
  await page.mouse.move(x0, y0);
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

const res = { site, throttle, inboxN, inboxReal: inboxSeen, rows: await page.locator("button.delivery-row").count() };
// 1. Steer: the stage's Steer tab, its first spoke dragged out along a diagonal.
await page.getByRole("tab", { name: "Steer" }).click();
await page.waitForTimeout(1500);
res.steer = await drag("steer", '.a-stage [aria-label="Concept weights"] [role="slider"]', "inward");
// 2. Why's small spider: back on "Why it fits", drag its first spoke.
await page.getByRole("tab", { name: "Why it fits" }).click();
await page.waitForTimeout(2000);
const whySel = '.a-details [aria-label="Concept weights"] [role="slider"]';
res.why = (await page.locator(whySel).count()) ? await drag("why-spider", whySel, "inward") : { skipped: "no Why spider (fewer than 3 own spokes, or no job)" };
// 3. Stretch: across the dial's track.
res.stretch = (await page.locator(".dial-track:has([aria-labelledby=\"job-stretch-label\"])").count())
  ? await drag("stretch", ".dial-track:has([aria-labelledby=\"job-stretch-label\"])", (f) => [-60 + f * 160, 0], '[role="slider"][aria-labelledby="job-stretch-label"]')
  : { skipped: "no Stretch dial" };
// 4. The aim box (Profile): type a sentence key by key, propose, then press a tier on the first chip. Frames are
// timed from the first key to 1.5 s after the tier press; the proposals render inside that window.
async function measure(name, act) {
  await page.evaluate(() => { window.__lag.frames.length = 0; window.__lag.loaf.length = 0; });
  const t0 = await page.evaluate(() => performance.now());
  await browser.startTracing(page, { path: `${out}/${name}.json`, categories: ["devtools.timeline", "disabled-by-default-devtools.timeline", "blink.user_timing", "v8.execute"] });
  await act();
  await page.waitForTimeout(1500);
  await browser.stopTracing();
  const t1 = await page.evaluate(() => performance.now());
  const lag = await page.evaluate(() => ({ frames: window.__lag.frames.slice(), loaf: window.__lag.loaf.slice() }));
  const f = lag.frames.filter((t) => t >= t0 && t <= t1), d = f.slice(1).map((t, i) => t - f[i]);
  const s = [...d].sort((a, b) => a - b), q = (p) => s[Math.min(s.length - 1, Math.floor(p * s.length))] ?? 0;
  return { name, frames: d.length, p50: +q(0.5).toFixed(1), p95: +q(0.95).toFixed(1), max: +(s.at(-1) ?? 0).toFixed(1), over16_7: d.filter((x) => x > 16.7).length,
    loaf: lag.loaf.filter((e) => e.start >= t0 && e.start < t1).map(trim) };
}
await page.goto(sample ? `${site}/mock.html?as=owner&theme=light${heavy ? "&heavy=1" : ""}#/profile` : site + "/#/profile");
await page.waitForTimeout(2500);
for (let i = 0; i < 3 && await page.locator(".tour-root").count(); i++) {
  await page.locator(".tour-root").getByRole("button", { name: "Skip" }).click().catch(() => page.keyboard.press("Escape"));
}
const aimBox = page.getByRole("textbox", { name: "Open to" });
res.aim = (await aimBox.count()) ? await measure("aim", async () => {
  await aimBox.scrollIntoViewIfNeeded();
  await aimBox.click();
  await page.keyboard.type("mainly AI engineering, open to FDE and data systems, maybe low-level, grad roles", { delay: 30 });
  await page.getByRole("button", { name: "Propose" }).click();
  await page.getByRole("list", { name: "Proposed interests" }).waitFor({ timeout: 8000 });
  await page.getByRole("list", { name: "Proposed interests" }).getByRole("button", { name: "Primary" }).first().click();
}) : { skipped: "no aim box" };
// 5. Live search: type a query key by key on Search; the results re-rank under the typing (one request per pause).
await page.goto(sample ? `${site}/mock.html?as=owner&theme=light${heavy ? "&heavy=1" : ""}#/search` : site + "/#/search");
await page.waitForTimeout(2500);
const qBox = page.getByLabel("What are you looking for?");
res.type = (await qBox.count()) ? await measure("type", async () => {
  await qBox.click();
  await qBox.fill("");
  await page.keyboard.type("ai engeineer london", { delay: 90 });
  await page.waitForTimeout(400);
  await page.keyboard.press("Control+a");
  await page.keyboard.type("data platform engineer", { delay: 60 });
}) : { skipped: "no search box" };
writeFileSync(`${out}/summary.json`, JSON.stringify(res, null, 2));
console.log(JSON.stringify(res, null, 2));
await page.unrouteAll({ behavior: "ignoreErrors" });
await browser.close();
