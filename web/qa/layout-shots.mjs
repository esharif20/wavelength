// Stage layout QA: every stage tab of the Jobs view at the given sizes, with a filled mock inbox.
// node qa/layout-shots.mjs <out dir> <prefix> [WxH ...]   (BASE defaults to the dev server's mock page)
import { chromium } from "playwright-core";
import { mkdirSync } from "node:fs";

const base = process.env.BASE ?? "http://localhost:5173/mock.html";
const [out, prefix, ...sizes] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const tabs = [["why", "Why it fits"], ["steer", "Steer"], ["tailor", "Tailor CV"], ["cover", "Cover note"]];
const browser = await chromium.launch({ channel: "chrome" });
for (const size of sizes.length ? sizes : ["1512x982", "1280x800", "390x844", "2560x1440"]) {
  const [w, h] = size.split("x").map(Number);
  for (const [name, label] of tabs) {
    const ctx = await browser.newContext({ viewport: { width: w, height: h } });
    const page = await ctx.newPage();
    const errs = [];
    page.on("pageerror", (e) => errs.push(String(e)));
    await page.addInitScript(() => { sessionStorage.setItem("wl-seen", "1"); localStorage.setItem("wl.jobs.tour", "done"); });
    await page.goto(`${base}?as=owner&theme=light#/jobs`);
    await page.waitForSelector("header");
    await page.waitForTimeout(1200);
    const tab = page.getByRole("tab", { name: label, exact: true });
    if (await tab.isVisible().catch(() => false)) await tab.click();
    await page.waitForTimeout(500);
    const keep = page.getByRole("button", { name: "Keep and tailor" });
    if (await keep.isVisible().catch(() => false)) { await keep.click(); await page.waitForTimeout(2500); }
    if (name === "tailor") {
      const sp = page.getByRole("button", { name: "Steer with the spider" });
      if (await sp.isVisible().catch(() => false)) { await sp.click(); await page.waitForTimeout(400); }
    }
    if (name === "cover") {
      const wr = page.getByRole("button", { name: "Write a cover note" });
      if (await wr.isVisible().catch(() => false)) { await wr.click(); await page.waitForTimeout(2600); }
    }
    await page.waitForTimeout(500);
    // Measure what e2e-live #13/#14 measured: the radar and the tailor panes.
    const m = await page.evaluate(() => {
      const r = (sel) => { const e = document.querySelector(sel); if (!e) return null; const b = e.getBoundingClientRect(); return `${Math.round(b.width)}x${Math.round(b.height)}`; };
      return { stage: r(".a-stage"), list: r(".a-list"), details: r(".a-details"), dock: r(".a-dock"),
        radar: r(".a-stage svg[aria-label*='adar'], .a-stage .idle-radar svg"), spider: r("[aria-label='Requirement spider'] svg"), pdf: r(".tailor-split [aria-label*='PDF'], .tailor-split iframe, .tailor-split .paper"),
        overflowX: document.documentElement.scrollWidth > document.documentElement.clientWidth };
    });
    const file = `${out}/${prefix}-${w}-${name}.png`;
    await page.screenshot({ path: file });
    console.log(file, JSON.stringify(m), errs.length ? "ERRORS " + errs.slice(0, 2).join(" | ") : "");
    await ctx.close();
  }
}
await browser.close();
