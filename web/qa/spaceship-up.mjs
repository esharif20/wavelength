import { chromium } from "playwright-core";
const OUT = new URL("../../.tsf/review/spaceship-parity", import.meta.url).pathname;
const b = await chromium.launch({ channel: "chrome" });
const pg = await b.newPage({ viewport: { width: 1440, height: 900 } });
const t0 = Date.now();
const log = (...a) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s]`, ...a);
pg.on("console", (m) => log("console:", m.text().slice(0, 140)));
await pg.goto("https://chuanqisun.github.io/spaceship/", { waitUntil: "networkidle" });
await pg.waitForTimeout(1200);
const st = () => pg.evaluate(() => document.querySelector("#status")?.textContent);
const knob = async () => { const r = await pg.locator("#pointer").boundingBox(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; };
const textBox = await pg.locator("#text").boundingBox();
const LH = await pg.evaluate(() => parseFloat(getComputedStyle(document.querySelector("#text")).lineHeight));
log("lineHeight", LH, "text", JSON.stringify(textBox));
async function dragKnob(to, steps = 25) { const k = await knob(); await pg.mouse.move(k.x, k.y); await pg.mouse.down(); await pg.mouse.move(to.x, to.y, { steps }); await pg.mouse.up(); }
const shownText = () => pg.evaluate(() => document.querySelector("#text").textContent);

// 1. Scrub forward, then back, then forward: fresh text past the rest point.
await dragKnob({ x: textBox.x + 300, y: textBox.y + LH * 9.5 });
await pg.waitForTimeout(700);
log("after fwd", await st());
const first = await shownText();
await pg.screenshot({ path: `${OUT}/up-1a-forward.png` });
await dragKnob({ x: textBox.x + 200, y: textBox.y + LH * 3.5 });
await pg.waitForTimeout(150);
log("after back (pre-rest)", await st());
await pg.waitForTimeout(700);
log("after back (rested)", await st());
await dragKnob({ x: textBox.x + 300, y: textBox.y + LH * 9.5 });
await pg.waitForTimeout(700);
const second = await shownText();
log("after fwd again", await st(), "same tail?", first.slice(-80) === second.slice(-80));
log("tail1", JSON.stringify(first.slice(-80)), "tail2", JSON.stringify(second.slice(-80)));
await pg.screenshot({ path: `${OUT}/up-1b-back-and-forward.png` });

// 2. Rail: meters lit per line (tip connection), no gesture.
await pg.waitForTimeout(800);
const rail = await pg.evaluate(() => ({ focus: document.querySelector("#rail").dataset.focus, rows: [...document.querySelectorAll("#rail .row")].map((r) => r.querySelectorAll("i[data-on]").length) }));
log("rail", JSON.stringify(rail));
await pg.screenshot({ path: `${OUT}/up-2-rail.png` });

// 3. Attention boxes: double click the knob reveals generated boxes; then drag one box's keyword.
let k = await knob();
await pg.mouse.dblclick(k.x, k.y);
await pg.waitForTimeout(1200);
log("after expand", await st());
const kw = await pg.evaluate(() => { const h = CSS.highlights.get("attention-word"); return h ? [...h].map((r) => { const b = r.getBoundingClientRect(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, w: r.toString() }; }) : []; });
log("keywords", JSON.stringify(kw));
await pg.screenshot({ path: `${OUT}/up-3a-boxes.png` });
if (kw.length) {
  const a = kw[0];
  await pg.mouse.move(a.x, a.y); await pg.mouse.down(); await pg.mouse.move(a.x + 120, a.y + LH, { steps: 20 });
  await pg.screenshot({ path: `${OUT}/up-3b-box-drag.png` });
  await pg.mouse.up();
  await pg.waitForTimeout(800);
  const kw2 = await pg.evaluate(() => [...(CSS.highlights.get("attention-word") ?? [])].map((r) => r.toString()).concat([...(CSS.highlights.get("attention-word-active") ?? [])].map((r) => "*" + r.toString())));
  log("keywords after drag", JSON.stringify(kw2), await st());
}
// A selection makes a box too.
await pg.screenshot({ path: `${OUT}/up-3c-after-box-drag.png` });
await pg.mouse.move(5, 5);
await pg.waitForTimeout(400);

// 4. Future knob: double press and hold on the main knob, carry through the gate, tune, drop.
async function spawn(angleDeg, dist, tuneAngle, tuneDist, name) {
  const k = await knob();
  await pg.mouse.move(k.x, k.y);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(60);
  await pg.mouse.down();
  await pg.waitForTimeout(650);
  const n = await pg.locator(".future").count();
  const rad = (d) => (d * Math.PI) / 180;
  const at = (a, r) => ({ x: k.x + Math.sin(rad(a)) * r, y: k.y + Math.cos(rad(a)) * r });
  // menu shows past the dead zone
  let p = at(angleDeg, 50); await pg.mouse.move(p.x, p.y, { steps: 8 });
  await pg.waitForTimeout(250);
  const hud1 = await pg.evaluate(() => document.querySelector("#future-hud")?.textContent);
  await pg.screenshot({ path: `${OUT}/up-4-${name}-menu.png` });
  p = at(angleDeg, dist); await pg.mouse.move(p.x, p.y, { steps: 10 });
  p = at(tuneAngle, tuneDist); await pg.mouse.move(p.x, p.y, { steps: 15 });
  const hud2 = await pg.evaluate(() => document.querySelector("#future-hud")?.textContent);
  await pg.screenshot({ path: `${OUT}/up-4-${name}-tune.png` });
  await pg.mouse.up();
  await pg.waitForTimeout(700);
  const labels = await pg.evaluate(() => [...document.querySelectorAll(".future")].map((f) => f.textContent + (f.hasAttribute("data-tuned") ? " [tuned]" : "") + (f.hasAttribute("data-pinned") ? " [pinned]" : "")));
  log(name, "knobs before", n, "hud menu", JSON.stringify(hud1), "hud tune", JSON.stringify(hud2), "labels", JSON.stringify(labels), await st());
}
await spawn(0, 160, -30, 150, "v1");
await spawn(40, 160, 50, 110, "v2");
await spawn(-40, 160, -50, 230, "v3");
await pg.mouse.move(5, 5);
await pg.waitForTimeout(1500);
await pg.screenshot({ path: `${OUT}/up-4-three-vectors.png` });
log("after 3 vectors", await st());

// 5. Move the knob on: realization scan pins knobs beside sentences that deliver them.
k = await knob();
for (let i = 1; i <= 6; i++) {
  const kk = await knob();
  await dragKnob({ x: textBox.x + 380, y: kk.y + LH * 2 }, 15);
  await pg.waitForTimeout(1200);
  const labels = await pg.evaluate(() => [...document.querySelectorAll(".future")].map((f) => (f.textContent || "") + (f.hasAttribute("data-pinned") ? " [pinned]" : f.hasAttribute("data-tracking") ? " [tracking " + getComputedStyle(f).getPropertyValue("--fill") + "]" : "")));
  log("scan step", i, await st(), JSON.stringify(labels));
}
await pg.screenshot({ path: `${OUT}/up-5-realized.png`, fullPage: true });
await b.close();
