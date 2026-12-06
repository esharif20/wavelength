// Cover release 2 gate (.tsf/briefs/cover-improve-1.md): W1 to W5 in sample mode on the mock site, a shot each under
// .tsf/review/cover-improve/, with checks.
//
//   START=1 node qa/cover-improve.mjs        # builds and serves the mock site first (qa/vite.mockperf.config.ts)
//
// Sample mode has no SSE stream, so W5's notice is shown by the window event a `trimmed` frame becomes
// (coverstream.ts TRIMMED_EVENT), sent during a pass. Exit code 1 when a check fails.
import { chromium } from "playwright-core";
import { execSync, spawn } from "node:child_process";
import { mkdirSync } from "node:fs";
import { dirname, join } from "node:path";

const START = process.env.START === "1";
const site = process.env.SITE ?? "http://localhost:5203";
const root = dirname(execSync("git rev-parse --path-format=absolute --git-common-dir").toString().trim());
const OUT = process.env.OUT ?? join(root, ".tsf/review/cover-improve");
mkdirSync(OUT, { recursive: true });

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
  for (const [k, v] of [["wl.cover.demo", "seen"], ["wl.cover.nudged", "1"], ["wl.sp.nudged", "1"], ["wl.cover.tour", "done"]]) localStorage.setItem(k, v);
});
await pg.goto(`${site}/mock.html?jobs=sample&full=1&theme=light#/jobs`);
await pg.waitForTimeout(2500);
await pg.getByRole("button", { name: "Write note" }).first().click();
const knobEl = pg.locator(".sp-main").first();
await knobEl.waitFor({ timeout: 15000 });
async function settle() {
  let last = -1;
  for (let i = 0; i < 90; i++) {
    const n = await pg.evaluate(() => document.querySelector(".sp-text")?.textContent?.length ?? 0);
    const gen = await knobEl.evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
    if (n === last && !gen && n > 0) return;
    last = n; await pg.waitForTimeout(1000);
  }
}
await settle();
const knob = async () => { await knobEl.evaluate((k) => k.scrollIntoView({ block: "center" })); await pg.waitForTimeout(50); const r = await knobEl.boundingBox(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; };

// W1: requirement pins in the right margin and the count above the letter.
await pg.locator(".req-pin").first().waitFor({ timeout: 8000 }).catch(() => {});
// Pins glide into place (--pin transition): measured once they settle.
await pg.waitForTimeout(800);
const covers = await pg.locator('[data-testid="cover-covers"]').textContent().catch(() => null);
const reqPins = await pg.evaluate(() => {
  // The lines' right edge (the text block is wider than its lines).
  const range = document.createRange(); range.selectNodeContents(document.querySelector(".sp-text"));
  const col = { right: Math.max(...[...range.getClientRects()].map((r) => r.right)) };
  return [...document.querySelectorAll(".req-pin")].map((p) => { const r = p.getBoundingClientRect(); return { label: p.textContent, left: Math.round(r.left), textRight: Math.round(col.right), rightOfText: r.left >= col.right - 1 }; });
});
log("covers", covers, "pins", JSON.stringify(reqPins));
check(/^Covers \d of 6 requirements$/.test(covers?.trim() ?? ""), "W1 the count shows above the letter");
check(reqPins.length > 0 && reqPins.every((p) => p.rightOfText), "W1 requirement pins sit right of the text");
// The count and the first pins in one view: the count at the top.
await pg.locator('[data-testid="cover-covers"]').evaluate((e) => e.scrollIntoView({ block: "start" })).catch(() => {});
await pg.mouse.move(5, 5);
await pg.waitForTimeout(300);
const countInView = await pg.locator('[data-testid="cover-covers"]').evaluate((e) => { const r = e.getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight && r.width > 0; }).catch(() => false);
const pinsInView = await pg.evaluate(() => [...document.querySelectorAll(".req-pin")].some((p) => { const r = p.getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight; }));
check(countInView && pinsInView, "W1 the count and a pin are in view together");
await pg.screenshot({ path: `${OUT}/w1-requirement-pins.png` });

// W2: the CV line behind a pin on hover; pressing it leads the next pass (a box).
if (reqPins.length) {
  await pg.locator(".req-pin").first().hover();
  await pg.waitForTimeout(200);
  const tip = await pg.evaluate(() => { const t = document.querySelector(".sp-evidence"); return t && !t.hidden ? t.textContent : null; });
  log("evidence", tip);
  check(!!tip && tip.startsWith("From your CV"), "W2 hovering a pin shows its CV line");
  await pg.screenshot({ path: `${OUT}/w2-evidence.png` });
  const boxes = () => pg.evaluate(() => Number(document.querySelector('.sp-status [data-field="boxes"] b')?.textContent ?? 0));
  const before = await boxes();
  await pg.locator(".req-pin").first().click();
  await pg.waitForTimeout(400);
  check((await boxes()) === before + 1, "W2 pressing a pin adds its CV line as a box");
}

// W4: a vector's menu lists the ad's axes first, tagged.
{
  const k = await knob();
  await pg.mouse.move(k.x, k.y);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(60);
  await pg.mouse.down(); await pg.waitForTimeout(650);
  await pg.mouse.move(k.x, k.y + 50, { steps: 8 });
  await pg.waitForTimeout(400);
  const menu = await pg.evaluate(() => [...document.querySelectorAll(".sp-hud text")].filter((t) => !t.hasAttribute("data-readout")).map((t) => t.textContent));
  log("menu", JSON.stringify(menu));
  check(menu.filter((m) => m.endsWith("from the ad")).length === 2, "W4 the ad's two axes are in the menu, tagged");
  await pg.screenshot({ path: `${OUT}/w4-menu-from-the-ad.png` });
  await pg.mouse.move(k.x, k.y + 170, { steps: 10 });
  await pg.mouse.up();
  await pg.waitForTimeout(800);
}

// W5 and W3: a steered pass (a drag back, the knob then rests) cut before an unsupported claim; the passes are versions.
await settle();
{
  const k = await knob(), t = await pg.locator(".sp-text").boundingBox();
  await pg.mouse.move(k.x, k.y); await pg.mouse.down();
  await pg.mouse.move(t.x + 200, k.y - 22 * 3, { steps: 20 }); await pg.mouse.up();
  // As coverEvents does on a `trimmed` frame, while the pass streams.
  await pg.waitForTimeout(400);
  await pg.evaluate(() => dispatchEvent(new CustomEvent("wl:cover-trimmed", { detail: { reason: "40% is not in the CV" } })));
}
await settle();
await pg.waitForTimeout(500);
const trimmed = await pg.getByText("Stopped before an unsupported claim").isVisible().catch(() => false);
check(trimmed, "W5 the trimmed notice shows after the pass");
const versions = await pg.evaluate(() => [...document.querySelectorAll(".sp-version")].map((v) => ({ current: v.hasAttribute("aria-current"), title: v.title })));
log("versions", JSON.stringify(versions));
check(versions.length >= 2 && versions.at(-1).current, "W3 passes are kept as versions, the last current");
await pg.locator(".sp-versions").scrollIntoViewIfNeeded().catch(() => {});
await pg.waitForTimeout(500);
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
log("knobs over the rows", JSON.stringify(overRows));
check(!overRows.length, "W3/W5 no knob or label lies over the notice or the versions strip");
await pg.screenshot({ path: `${OUT}/w3-w5-versions-trimmed.png` });
if (versions.length >= 2) {
  const after = await pg.evaluate(() => document.querySelector(".sp-text").textContent);
  await pg.locator(".sp-version").first().click();
  await pg.waitForTimeout(500);
  const restored = await pg.evaluate(() => document.querySelector(".sp-text").textContent);
  check(restored !== after && (await pg.locator(".sp-version").first().getAttribute("aria-current")) === "true", "W3 clicking a version restores it");
  await pg.screenshot({ path: `${OUT}/w3-restored.png` });
}

await b.close();
server?.kill();
console.log(`\n${fails.length ? `FAIL: ${fails.join("; ")}` : "PASS"}; shots in ${OUT}`);
process.exit(fails.length ? 1 : 0);
