// Cover feel gate (.tsf/briefs/cover-feel-1206.md): in sample mode on the mock site, shots under .tsf/review/cover-feel/
// with checks: A the centred stage (1512 px; the 390 px phone view, where the writer is not offered), B a stored letter
// written on from the knob (three frames), C a hold opening the vector fan.
//
//   SITE=http://localhost:5173 node qa/cover-feel.mjs     # a running dev or preview server of web/ (mock.html)
//
// Exit code 1 when a check fails.
import { chromium } from "playwright-core";
import { execSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { dirname, join } from "node:path";

const site = process.env.SITE ?? "http://localhost:5173";
const root = dirname(execSync("git rev-parse --path-format=absolute --git-common-dir").toString().trim());
const OUT = process.env.OUT ?? join(root, ".tsf/review/cover-feel");
mkdirSync(OUT, { recursive: true });
const fails = [];
const check = (ok, what) => { if (!ok) fails.push(what); console.log(ok ? "ok  " : "FAIL", what); };

const b = await chromium.launch({ channel: "chrome" });
const seeded = () => { for (const [k, v] of [["wl.cover.demo", "seen"], ["wl.cover.nudged", "1"], ["wl.sp.nudged", "1"], ["wl.cover.tour", "done"]]) localStorage.setItem(k, v); };

async function openPage(width) {
  const pg = await b.newPage({ viewport: { width, height: width < 700 ? 844 : 982 } });
  pg.on("pageerror", (e) => fails.push(`page error: ${e.message.slice(0, 80)}`));
  await pg.addInitScript(seeded);
  await pg.goto(`${site}/mock.html?jobs=sample&full=1&theme=light#/jobs`);
  await pg.waitForTimeout(2500);
  return pg;
}
const box = (pg, s) => pg.evaluate((s) => { const e = document.querySelector(s); if (!e) return null; const r = e.getBoundingClientRect(); return { l: r.left, r: r.right, t: r.top, b: r.bottom }; }, s);
const shownWords = (pg) => pg.evaluate(() => (document.querySelector(".sp-text")?.textContent ?? "").split(/\s+/).filter(Boolean).length);

// A: the centred stage, on the first letter once written.
const pg = await openPage(1512);
await pg.getByRole("button", { name: "Write note" }).first().click();
await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
for (let last = -1, i = 0; i < 60; i++) {
  const n = await shownWords(pg);
  const busy = await pg.locator(".sp-main").first().evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
  if (n === last && !busy && n > 0) break;
  last = n; await pg.waitForTimeout(1000);
}
const sp = await box(pg, ".sp"), text = await box(pg, ".sp-text"), head = await box(pg, ".sp-head"), rail = await box(pg, ".sp-rail"), aside = await box(pg, ".sp-aside");
const mid = (x) => (x.l + x.r) / 2;
check(Math.abs(mid(text) - mid(sp)) <= 2, `A text column centred in the panel (text ${Math.round(mid(text))}, panel ${Math.round(mid(sp))})`);
check(Math.abs(head.l - text.l) <= 2 && Math.abs(head.r - text.r) <= 2, "A the head row takes the text's column");
check(Math.abs((text.l - sp.l) - (sp.r - text.r)) <= 2, `A gutters equal (${Math.round(text.l - sp.l)} and ${Math.round(sp.r - text.r)} px)`);
check(rail.r <= text.l && aside.l >= text.r, "A rail left of the text, map right of it");
await pg.screenshot({ path: join(OUT, "a-stage-1512.png") });

// B: close and open again; the stored letter is written on from the knob (the seen flag cleared to show it again).
await pg.getByRole("button", { name: "Close and show the list" }).click();
await pg.waitForTimeout(800);
await pg.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith("wl.cover.seen.")) localStorage.removeItem(k); });
await pg.getByRole("button", { name: "Write note" }).first().click();
await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
const frames = [];
for (const [k, at] of [[1, 150], [2, 500], [3, 1100]]) {
  await pg.waitForTimeout(at - (frames.at(-1)?.at ?? 0));
  frames.push({ at, words: await shownWords(pg) });
  await pg.screenshot({ path: join(OUT, `b-writing-${k}.png`) });
}
const total = await pg.evaluate(() => document.querySelector(".sp-main")?.closest(".sp") && document.querySelector(".sp-text")?.textContent);
console.log("     words shown at", frames.map((f) => `${f.at} ms: ${f.words}`).join(", "));
check(frames[0].words < frames[1].words && frames[1].words < frames[2].words, "B the body writes on (words grow frame by frame)");
const header = await pg.locator('[data-testid="cover-header"]').textContent();
check(/Dear/.test(header ?? ""), "B the greeting shows at once");
let settled = await shownWords(pg);
for (let i = 0; i < 20; i++) { await pg.waitForTimeout(500); const n = await shownWords(pg); if (n === settled) break; settled = n; }
check(settled > frames[2].words && !!total, `B the whole body is written on (${settled} words)`);
// Opened again the same day: shown whole at once.
await pg.getByRole("button", { name: "Close and show the list" }).click();
await pg.waitForTimeout(600);
await pg.getByRole("button", { name: "Write note" }).first().click();
await pg.locator(".sp-main").first().waitFor({ timeout: 15000 });
await pg.waitForTimeout(150);
const again = await shownWords(pg);
console.log("     reopened:", again, "of", settled, await pg.evaluate(() => Object.entries(localStorage).filter(([k]) => k.startsWith("wl.cover.seen.")).map((e) => e.join("=")).join(" ")));
check(again === settled, "B seen today: shown whole at once");

// C: a press held still on the knob opens the vector fan.
await pg.locator(".sp-main").first().evaluate((k) => k.scrollIntoView({ block: "center" }));
await pg.waitForTimeout(300);
const kb = await pg.locator(".sp-main").first().boundingBox();
await pg.mouse.move(kb.x + kb.width / 2, kb.y + kb.height / 2);
await pg.mouse.down();
await pg.waitForTimeout(900);
await pg.mouse.move(kb.x + kb.width / 2 + 30, kb.y + kb.height / 2 + 40, { steps: 6 });
await pg.waitForTimeout(1200);
const fan = await pg.evaluate(() => ({ knob: !!document.querySelector(".knob.future"), hud: document.querySelector(".sp-hud")?.textContent ?? "", page: document.body.textContent ?? "" }));
await pg.screenshot({ path: join(OUT, "c-hold-vector-fan.png") });
// Lead review of the fan: nothing of it off the panel, no requirement pin or map row beside its labels, and the rows
// under the letter on top of its backdrop.
const overlap = await pg.evaluate(() => {
  const box = (e) => e.getBoundingClientRect();
  const hit = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
  const sp = box(document.querySelector(".sp"));
  const texts = [...document.querySelectorAll(".sp-hud text")].map((t) => ({ t: t.textContent, b: box(t) }));
  const off = texts.filter(({ b }) => b.width && (b.left < sp.left - 1 || b.right > sp.right + 1)).map(({ t }) => t);
  const visible = (e) => getComputedStyle(e).visibility !== "hidden" && box(e).width > 0;
  const pins = [...document.querySelectorAll(".req-pin")].filter(visible);
  const pinsUnder = pins.filter((p) => texts.some(({ b }) => hit(box(p), b)) || [...p.querySelectorAll("span")].some((l) => texts.some(({ b }) => hit(box(l), b)))).map((p) => p.textContent);
  const aside = document.querySelector(".sp-aside");
  const asideShown = !!aside && visible(aside);
  // The backdrop takes no pointer: let it, then ask what is on top of each row's words.
  const hud = [...document.querySelectorAll(".sp-hud, .sp-hud *")];
  hud.forEach((e) => (e.style.pointerEvents = "auto"));
  const covered = [];
  for (const row of document.querySelectorAll(".sp-flagline, .sp-versions, .sp-trimmed, .sp-signoff")) {
    const range = document.createRange();
    range.selectNodeContents(row);
    for (const r of range.getClientRects()) for (let x = r.left + 2; x < r.right; x += 6) {
      const top = document.elementFromPoint(x, r.top + r.height / 2);
      if (top && !row.contains(top) && top.closest(".sp-hud")) { covered.push(row.className.split(" ")[0]); break; }
    }
  }
  hud.forEach((e) => (e.style.pointerEvents = ""));
  return { off, pinsUnder, pinsShown: pins.length, asideShown, covered: [...new Set(covered)] };
});
check(!overlap.off.length, `C fan labels and readout inside the panel${overlap.off.length ? `: ${overlap.off.join(" | ")}` : ""}`);
check(!overlap.pinsShown && !overlap.pinsUnder.length && !overlap.asideShown, `C no requirement pin or map row while the fan chooses (${overlap.pinsShown} pins, map ${overlap.asideShown ? "shown" : "hidden"})`);
check(!overlap.covered.length, `C rows under the letter not covered by the fan${overlap.covered.length ? `: ${overlap.covered.join(", ")}` : ""}`);
await pg.mouse.up();
check(fan.knob, "C a hold opens a vector knob");
check(!/Finding spokes/.test(fan.page), "C no \"Finding spokes…\"");
console.log("     fan hud:", fan.hud.slice(0, 160));
await pg.close();

// 390: the phone view (the writer is not offered on phones: .hide-phone); the shot shows it unchanged.
const ph = await openPage(390);
await ph.screenshot({ path: join(OUT, "a-phone-390.png") });
check(!(await ph.locator(".sp").count()), "390 the phone view opens without the writer, as before");
await ph.close();

await b.close();
console.log(fails.length ? `\n${fails.length} failed` : "\nall passed");
process.exit(fails.length ? 1 : 0);
