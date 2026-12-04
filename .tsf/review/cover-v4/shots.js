// Cover v4 shots (sample mode, 1512 px) and the overlap check (brief F): no control box and no text box of another
// element intersect inside the cover writer. Run: node shots.js [base url]. Writes PNGs and overlap.json beside it.
const path = require("path");
const { chromium } = require(path.resolve(__dirname, "../../../web/node_modules/playwright-core"));
const BASE = process.argv[2] || "http://localhost:5251";
const OUT = __dirname;

/** Boxes of controls and of text runs inside `root`, and every pair that overlaps (nested ones excluded). */
async function overlaps(pg) {
  return pg.evaluate(() => {
    const root = document.querySelector(".cover-col") ?? document.body;
    const visible = (r) => r.width > 1 && r.height > 1 && r.bottom > 0 && r.top < innerHeight;
    const CONTROL = "button, [role=slider], input, select, textarea, a[href], .pill, .knob";
    // Hidden: [hidden], inert, templates and a closed <details>' body. The playhead knob is not counted: it is the
    // caret, drawn on the line it reads by design (the Spaceship writer).
    const hidden = (e) => !!e.closest("[hidden], [inert], template, .sp-main") || [...document.querySelectorAll("details:not([open])")].some((d) => d.contains(e) && !e.closest("summary"));
    const controls = [...root.querySelectorAll(CONTROL)].filter((e) => !hidden(e) && getComputedStyle(e).visibility !== "hidden")
      .map((e) => ({ e, r: e.getBoundingClientRect() })).filter((x) => visible(x.r));
    const texts = [];
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n; (n = walk.nextNode());) {
      if (!n.textContent.trim() || hidden(n.parentElement) || n.parentElement.closest("svg")) continue;
      const range = document.createRange();
      range.selectNodeContents(n);
      for (const r of range.getClientRects()) if (visible(r)) texts.push({ e: n.parentElement, r });
    }
    const hit = (a, b) => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1;
    const name = (e) => (e.getAttribute("aria-label") || e.textContent || e.className || e.tagName).toString().trim().slice(0, 50);
    const out = [];
    for (const c of controls) {
      for (const t of texts) if (!c.e.contains(t.e) && !t.e.contains(c.e) && hit(c.r, t.r)) out.push({ control: name(c.e), text: t.e.textContent.trim().slice(0, 50) });
      for (const d of controls) if (c !== d && !c.e.contains(d.e) && !d.e.contains(c.e) && c.e.compareDocumentPosition(d.e) & 4 && hit(c.r, d.r)) out.push({ control: name(c.e), other: name(d.e) });
    }
    return { controls: controls.length, texts: texts.length, overlaps: out.slice(0, 20), count: out.length };
  });
}

(async () => {
  const b = await chromium.launch({ channel: "chrome" });
  const pg = await b.newPage({ viewport: { width: 1512, height: 982 } });
  const report = {};
  await pg.goto(`${BASE}/?jobs=sample#/jobs`);
  await pg.waitForTimeout(2500);
  await pg.getByRole("button", { name: "Write note" }).first().click();
  // D1: the outline first (no letter used), then write from it.
  const write = pg.getByRole("button", { name: "Write this letter" });
  await write.waitFor({ timeout: 15000 });
  await pg.waitForTimeout(300);
  await pg.screenshot({ path: path.join(OUT, "0-outline.png") });
  report.outline = await overlaps(pg);
  await pg.getByRole("region", { name: "Outline" }).getByRole("button", { name: /^Move paragraph 3 up$/ }).click().catch(() => {});
  await write.click();
  // While writing: the sample writes at the model's pace.
  await pg.waitForTimeout(1200);
  await pg.screenshot({ path: path.join(OUT, "2-writing.png") });
  report.writing = await overlaps(pg);
  // Open: the letter written, the checks said.
  await pg.getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/).first().waitFor({ timeout: 30000 });
  await pg.waitForTimeout(3500); // the axes reading (3 s floor)
  await pg.screenshot({ path: path.join(OUT, "1-open.png") });
  report.open = await overlaps(pg);
  // A flagged claim: its link in Checks, and the underline's reason on hover.
  const flag = pg.locator('section[aria-label="Checks"] li button').first();
  if (await flag.count()) {
    report.flagReason = await flag.getAttribute("title");
    await flag.hover();
    await pg.waitForTimeout(300);
  }
  await pg.screenshot({ path: path.join(OUT, "4-flagged.png") });
  report.flagged = await overlaps(pg);
  // Steered: a requirement card's More (a lean in the sample), then the result in the side panel.
  const more = pg.locator("article.sp-req button", { hasText: /^(More|Add)$/ }).first();
  if (await more.count()) {
    await more.click();
    await pg.waitForTimeout(1500);
  } else report.steer = "no requirement card";
  await pg.getByTestId("cover-text").scrollIntoViewIfNeeded().catch(() => {});
  await pg.getByTestId("cover-text").evaluate((e) => e.scrollIntoView({ block: "start" })).catch(() => {});
  await pg.waitForTimeout(300);
  await pg.screenshot({ path: path.join(OUT, "3-steered.png") });
  report.steered = await overlaps(pg);
  // Lock and aim: press L on the knob after moving it back, then the first evidence option.
  const knob = pg.getByRole("button", { name: /^Drag to read the letter/ });
  await knob.focus();
  for (let i = 0; i < 25; i++) await pg.keyboard.press("ArrowLeft");
  await pg.keyboard.press("l");
  await pg.waitForTimeout(300);
  await pg.getByTestId("cover-text").evaluate((e) => e.scrollIntoView({ block: "start" })).catch(() => {});
  await pg.waitForTimeout(300);
  report.lockedRegion = await pg.getByRole("region", { name: "Selected sentence" }).count();
  await pg.screenshot({ path: path.join(OUT, "5-locked.png") });
  report.locked = await overlaps(pg);
  // Live 2026-12-04: after a paragraph version went in, "Write on" stayed 1287 px from the knob, over the cards.
  const chipGap = () => pg.evaluate(() => {
    const k = document.querySelector('[aria-label^="Drag to read the letter"]').getBoundingClientRect();
    const ch = document.querySelector('[data-chip="write"]');
    return ch && !ch.hidden ? Math.round(ch.getBoundingClientRect().top - k.bottom) : null;
  });
  const lockedPick = pg.getByRole("region", { name: "Selected sentence" });
  if (await lockedPick.getByRole("button", { name: "Other versions of this paragraph" }).count()) {
    await lockedPick.getByRole("button", { name: "Other versions of this paragraph" }).click();
    await lockedPick.getByRole("group", { name: "Paragraph versions" }).waitFor({ timeout: 10000 }).catch(() => {});
    await pg.waitForTimeout(400);
    report.chipGapAfterVersion = await chipGap();
    await pg.screenshot({ path: path.join(OUT, "7-version.png") });
    report.version = await overlaps(pg);
    await lockedPick.getByRole("button", { name: "Keep original" }).click().catch(() => {});
  }
  require("fs").writeFileSync(path.join(OUT, "overlap.json"), JSON.stringify(report, null, 1));
  console.log(JSON.stringify(Object.fromEntries(Object.entries(report).map(([k, v]) => [k, v && v.count !== undefined ? v.count : v])), null, 1));
  await b.close();
})().catch((e) => { console.error(e); process.exit(1); });
