// Release-gate item #8 (.tsf/briefs/spaceship-parity.md): the cost guard. Drives one scripted session on the local mock
// site in sample mode (10 scrubs, 3 attention boxes, 3 vectors, realisation passes), counts every /cover/* request by
// path and mode, and prices them with the rates of .tsf/research/spaceship-parity.md section 5 (Cerebras) and USD 0.30
// per million tokens (Decisions, assumed until the real price is known).
//
//   SITE=http://localhost:5203 node qa/cost-tally.mjs          # a running production build of the mock site
//   START=1 node qa/cost-tally.mjs                              # builds and serves it first (qa/vite.mockperf.config.ts)
//
// The model is not called in sample mode: the mock answers every request, and what each request WOULD cost the live
// service is priced from its path and mode. Pass: Cerebras at most 8p, peak at most 3 Cerebras calls in any second.
// Exit code 1 on a fail. It counts what the web sends, so it passes only once the web sends the gesture 4 and 5 calls
// (lookahead, links, relevance, realize): until then it reports what it measures and says which gestures were silent.
import { chromium } from "playwright-core";
import { spawn } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const START = process.env.START === "1";
const PORT = Number(process.env.PORT ?? 5203);
const site = process.env.SITE ?? `http://localhost:${PORT}`;
const out = process.env.OUT ?? join(tmpdir(), "wl-cost-tally");
const CAP_PENCE = 8, CAP_PEAK = 3;

// --- rates (spaceship-parity.md section 5), pence, at 0.78 GBP per USD
const GBP_PER_USD = 0.78;
const DECISIONS_USD_PER_MTOKEN = 0.30;
const CEREBRAS = {
  note: 0.20, // a rewrite from the knob (note + prefix, compact prompt): at most 0.20p
  cancelled: 0.08, // a cancelled rewrite settled on an estimate (0.8p for 10), not the old worst case 0.65p
  lookahead: 0.08, // phrases + 5 dimensions in one small call
  spokes: 0.23, variants: 0.16, // on demand only after the cost fixes
  small: 0.06, // gist, meter-like text-only calls
  rewrite: 0.20, // sentence, lean, aim, alts, prefetch, prewrite, select: a rewrite each
};
const GEMINI_CHECK_P = 0.10; // a claim check: Gemini's budget, not Cerebras
const FREE = new Set(["restore", "meter"]); // no model call

const calls = []; // {t, path, kind, mode, bytes, ok}
const t0 = Date.now();
const log = (...a) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s]`, ...a);

let server;
if (START) {
  const sh = (cmd) => new Promise((ok, bad) => spawn("sh", ["-c", cmd], { stdio: "inherit" }).on("exit", (c) => (c ? bad(new Error(cmd)) : ok())));
  await sh("npx vite build --config qa/vite.mockperf.config.ts");
  server = spawn("npx", ["vite", "preview", "--config", "qa/vite.mockperf.config.ts"], { stdio: "ignore" });
  for (let i = 0; i < 50; i++) { if ((await fetch(site).catch(() => null))?.ok) break; await new Promise((r) => setTimeout(r, 200)); }
}

const b = await chromium.launch({ channel: "chrome" });
const pg = await b.newPage({ viewport: { width: 1512, height: 982 } });
const byReq = new Map();
pg.on("request", (r) => {
  const u = new URL(r.url());
  const m = u.pathname.match(/^\/cover\/(?:[^/]+\/)?([a-z]+)$/);
  if (!m || r.method() !== "POST") return;
  let body = {};
  try { body = JSON.parse(r.postData() ?? "{}"); } catch { /* not JSON */ }
  const kind = m[1]; // stream, lookahead, links, relevance, realize, check, axes, research, warm
  const e = { t: Date.now() - t0, kind, mode: kind === "stream" ? (body.mode ?? "note") : kind, bytes: (r.postData() ?? "").length,
    empty: kind === "stream" && (body.mode ?? "note") === "note" && !String(body.from ?? body.prefix ?? "").trim(), body, cancelled: false };
  calls.push(e);
  byReq.set(r, e);
});
pg.on("requestfailed", (r) => { const e = byReq.get(r); if (e && /ABORT/i.test(r.failure()?.errorText ?? "")) e.cancelled = true; });

await pg.addInitScript(() => { localStorage.setItem("wl.cover.demo", "seen"); localStorage.setItem("wl.cover.nudged", "1"); });
await pg.goto(`${site}/mock.html?as=owner&theme=light&heavy=1#/jobs`);
await pg.waitForTimeout(2500);
await pg.getByRole("button", { name: "Write note" }).first().click();
const knobEl = pg.locator(".sp-main").first();
await knobEl.waitFor();
// Let the draft finish (the first draft is a letter, not part of the steering session).
let last = -1;
for (let i = 0; i < 90; i++) {
  const n = await pg.evaluate(() => document.querySelector(".sp-text")?.textContent?.length ?? 0);
  const gen = await knobEl.evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
  if (n === last && !gen && n > 0) break;
  last = n;
  await pg.waitForTimeout(1000);
}
const draftCalls = calls.length;
log("draft done;", draftCalls, "cover requests so far (not part of the session)");
calls.length = 0;
const session0 = Date.now() - t0;

const text = await pg.locator(".sp-text").first().boundingBox();
const LH = await pg.evaluate(() => parseFloat(getComputedStyle(document.querySelector(".sp-text")).lineHeight) || 24);
// heavy=1 makes the letter taller than the viewport: bring the knob into view before each gesture, and aim drags
// relative to it, or the mouse lands off-screen and the gesture sends nothing.
const knob = async () => { await knobEl.evaluate((k) => k.scrollIntoView({ block: "center" })); await pg.waitForTimeout(50); const r = await knobEl.boundingBox(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; };
const textNow = () => pg.locator(".sp-text").first().boundingBox();
async function drag(to, steps = 20) { const k = await knob(); await pg.mouse.move(k.x, k.y); await pg.mouse.down(); await pg.mouse.move(to.x, to.y, { steps }); await pg.mouse.up(); }

// 1. Ten scrubs: back, rest (100 ms dwell plus a beat), forward, rest. Five out-and-back pairs.
for (let i = 0; i < 5; i++) {
  let k = await knob(), t = await textNow();
  await drag({ x: t.x + 200 + i * 20, y: k.y - LH * (5 + i % 2) });
  await pg.waitForTimeout(900);
  k = await knob(); t = await textNow();
  await drag({ x: t.x + 300, y: k.y + LH * (4 + i % 2) });
  await pg.waitForTimeout(900);
}
log("scrubs done", summary());

// 2. Attention boxes: a double click on the knob reveals the look-ahead's, then three selections make boxes.
{ const k = await knob(); await pg.mouse.dblclick(k.x, k.y); await pg.waitForTimeout(1200); }
for (let n = 0; n < 3; n++) {
  await pg.evaluate((n) => {
    const el = document.querySelector(".sp-text"); const t = el.firstChild; const s = t.textContent;
    const m = /\b[a-z]{6,}\b/g; m.lastIndex = Math.floor((s.length * (n + 1)) / 4); const w = m.exec(s) ?? (m.lastIndex = 0, m.exec(s));
    const r = document.createRange(); r.setStart(t, w.index); r.setEnd(t, w.index + w[0].length);
    getSelection().removeAllRanges(); getSelection().addRange(r);
    // A plain selection boxes on pointerup (upstream's attention-knobs); Alt+select is the cover's emphasis.
    el.dispatchEvent(new PointerEvent("pointerup", { bubbles: true }));
  }, n);
  await pg.waitForTimeout(1500);
  await pg.evaluate(() => getSelection().removeAllRanges());
}
log("boxes done", summary());

// 3. Three vectors: double press and hold on the knob, carry out past the gate, tune, drop.
async function spawnVector(angle, dist, tuneAngle, tuneDist) {
  const k = await knob();
  const rad = (d) => (d * Math.PI) / 180;
  const at = (a, r) => ({ x: k.x + Math.sin(rad(a)) * r, y: k.y + Math.cos(rad(a)) * r });
  await pg.mouse.move(k.x, k.y);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(60);
  await pg.mouse.down(); await pg.waitForTimeout(650);
  let p = at(angle, 50); await pg.mouse.move(p.x, p.y, { steps: 8 }); await pg.waitForTimeout(250);
  p = at(angle, dist); await pg.mouse.move(p.x, p.y, { steps: 10 });
  p = at(tuneAngle, tuneDist); await pg.mouse.move(p.x, p.y, { steps: 15 });
  await pg.mouse.up(); await pg.waitForTimeout(900);
}
await spawnVector(0, 160, -30, 150);
await spawnVector(40, 160, 50, 110);
await spawnVector(-40, 160, -50, 230);
await pg.mouse.move(5, 5);
await pg.waitForTimeout(1500);
log("vectors done", summary(), JSON.stringify(await pg.evaluate(() => [...document.querySelectorAll(".future")].map((f) => (f.textContent || "").trim() + ["tuned", "tracking", "parked", "pinned", "loading"].filter((a) => f.hasAttribute("data-" + a)).map((a) => ` [${a}]`).join("")))));

// 4. Realisation passes: move the knob on, six steps, a pause each for the scan.
for (let i = 1; i <= 6; i++) {
  const k = await knob(), t = await textNow();
  await drag({ x: t.x + 380, y: Math.min(k.y + LH * 2, t.y + t.height - 4) }, 15);
  await pg.waitForTimeout(1200);
}
await pg.waitForTimeout(2000);
const wall = (Date.now() - t0 - session0) / 1000;
await b.close();
server?.kill();

// --- price
function tokensOf(e) {
  // Decisions bill input plus output tokens: about 1 token per 3 bytes of body, and 40 output tokens per question.
  const q = e.kind === "links" ? Math.min(20, (String(e.body.text ?? "").match(/[.!?]/g) ?? []).length)
    : e.kind === "relevance" ? (e.body.leads?.length ?? 0)
    : e.kind === "realize" ? ((e.body.controls?.length ?? 0) + (e.body.reqs ? 6 : 0)) * (e.body.sentences?.length ?? 0) : 0;
  return Math.ceil(e.bytes / 3) + 40 * q;
}
const decisionsP = (tokens) => (tokens / 1e6) * DECISIONS_USD_PER_MTOKEN * GBP_PER_USD * 100;

function price(e) {
  if (e.kind === "lookahead") return { cerebras: CEREBRAS.lookahead };
  if (e.kind === "links" || e.kind === "relevance" || e.kind === "realize") { const t = tokensOf(e); return { decisions: decisionsP(t), tokens: t }; }
  if (e.kind === "check") return { gemini: GEMINI_CHECK_P };
  if (e.kind !== "stream") return {};
  if (FREE.has(e.mode)) return {};
  if (e.mode === "note" && e.empty) return { gemini: 0 }; // a letter from nothing is Gemini and metered as a letter
  if (e.cancelled) return { cerebras: CEREBRAS.cancelled };
  if (e.mode === "spokes") return { cerebras: CEREBRAS.spokes };
  if (e.mode === "variants") return { cerebras: CEREBRAS.variants };
  if (e.mode === "gist") return { cerebras: CEREBRAS.small };
  if (e.mode === "note") return { cerebras: CEREBRAS.note };
  return { cerebras: CEREBRAS.rewrite };
}
function summary() { return `${calls.length} cover requests`; }

const rows = new Map();
for (const e of calls) {
  const p = price(e);
  e.p = p;
  const key = `${e.kind}${e.kind === "stream" ? `:${e.mode}${e.empty ? "(empty)" : ""}` : ""}`;
  const r = rows.get(key) ?? { n: 0, cancelled: 0, cerebras: 0, decisions: 0, gemini: 0, tokens: 0 };
  r.n++; r.cancelled += e.cancelled ? 1 : 0; r.cerebras += p.cerebras ?? 0; r.decisions += p.decisions ?? 0; r.gemini += p.gemini ?? 0; r.tokens += p.tokens ?? 0;
  rows.set(key, r);
}
const cerebrasCalls = calls.filter((e) => e.p.cerebras).map((e) => e.t / 1000);
let peak = 0;
for (let i = 0; i < cerebrasCalls.length; i++) peak = Math.max(peak, cerebrasCalls.filter((t) => t >= cerebrasCalls[i] && t < cerebrasCalls[i] + 1).length);
const allModel = calls.filter((e) => e.p.cerebras || e.p.decisions).map((e) => e.t / 1000);
let peakAll = 0;
for (let i = 0; i < allModel.length; i++) peakAll = Math.max(peakAll, allModel.filter((t) => t >= allModel[i] && t < allModel[i] + 1).length);

const sum = (k) => [...rows.values()].reduce((a, r) => a + r[k], 0);
console.log(`\nSession: ${wall.toFixed(0)} s of gestures (the cost depends on the calls, not the wall time); ${calls.length} /cover requests after the draft\n`);
console.log("call".padEnd(22), "n".padStart(4), "cancelled".padStart(10), "Cerebras p".padStart(11), "Decisions p".padStart(12), "tokens".padStart(8));
for (const [k, r] of [...rows].sort()) console.log(k.padEnd(22), String(r.n).padStart(4), String(r.cancelled).padStart(10), r.cerebras.toFixed(2).padStart(11), r.decisions.toFixed(3).padStart(12), String(r.tokens).padStart(8));
console.log("-".repeat(70));
console.log("Cerebras total".padEnd(22), `${sum("cerebras").toFixed(2)}p (cap ${CAP_PENCE}p)`);
console.log("Decisions total".padEnd(22), `${sum("decisions").toFixed(3)}p, ${sum("tokens")} tokens (assumed USD ${DECISIONS_USD_PER_MTOKEN}/M)`);
console.log("Gemini claim checks".padEnd(22), `${sum("gemini").toFixed(2)}p (Gemini budget, not Cerebras)`);
console.log("Peak Cerebras calls/s".padEnd(22), `${peak} (cap ${CAP_PEAK}); all model calls ${peakAll}/s`);

// Which gestures sent their calls: a silent gesture means the web half is not built yet, not that it is free.
const seen = (k) => rows.has(k);
const silent = [
  ["gesture 1 (scrub regenerates)", "stream:note"],
  ["gesture 3 (boxes: lookahead)", "lookahead"],
  ["gesture 2 (rail: links)", "links"],
  ["gesture 3 (relevance)", "relevance"],
  ["gesture 5 (realisation: realize)", "realize"],
].filter(([, k]) => !seen(k)).map(([g]) => g);
if (silent.length) console.log(`\nNo requests seen for: ${silent.join("; ")}. Their cost is not in this total.`);

mkdirSync(out, { recursive: true });
writeFileSync(join(out, "cost-tally.json"), JSON.stringify({ cerebrasPence: sum("cerebras"), decisionsPence: sum("decisions"), peak, peakAll, rows: Object.fromEntries(rows), calls: calls.map(({ body, ...e }) => e) }, null, 1));
// A silent gesture is a failure of the gate, not a saving: its calls are missing from the total.
const ok = sum("cerebras") <= CAP_PENCE && peak <= CAP_PEAK && !silent.length;
console.log(`\n${ok ? "PASS" : silent.length ? "INCOMPLETE" : "FAIL"}: Cerebras ${sum("cerebras").toFixed(2)}p (cap ${CAP_PENCE}p), peak ${peak}/s (cap ${CAP_PEAK}/s)${silent.length ? `, ${silent.length} gesture call(s) not sent yet` : ""}`);
process.exit(ok ? 0 : 1);
