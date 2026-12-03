// Visual QA: screenshots of every view at 1440/1100/768/390 plus an axe pass. Run with the dev server up (npm run dev).
import { chromium } from "playwright-core";
import AxeBuilder from "@axe-core/playwright";
import { mkdirSync, writeFileSync } from "node:fs";

const base = process.env.BASE ?? "http://localhost:5173/mock.html";
const out = process.env.OUT ?? "qa/out";
mkdirSync(out, { recursive: true });
// SIZES=1440x900,1916x1032 and ONLY=jobs,queue narrow a run.
const sizes = (process.env.SIZES ?? "1440x900,1100x800,768x1024,390x844").split(",").map((s) => s.split("x").map(Number));
// Views are hash routes (#/inspect, #/lab, #/briefing); "sandbox" clicks through from the public demo.
const views = [
  ["steer", "owner", ""], ["inspect", "owner", "#/inspect"], ["lab", "owner", "#/lab"], ["briefing", "owner", "#/briefing"],
  ["public-demo", "public", ""], ["public-sandbox", "public", "sandbox"], ["public-lab", "public", "#/lab"],
  ["jobs-tailor", "owner", "#/jobs"], ["jobs-fit", "owner", "fit"], ["jobs-cover", "owner", "cover"], ["search", "owner", "#/search"], ["queue", "owner", "#/queue"], ["profile", "owner", "#/profile"], ["public-jobs", "public", "#/jobs"],
].filter(([n]) => !process.env.ONLY || process.env.ONLY.split(",").includes(n));
const themes = (process.env.THEMES ?? "light,dark").split(",");

const browser = await chromium.launch({ channel: "chrome" });
const report = [];
for (const theme of themes) for (const [w, h] of sizes) for (const [name, as, tab] of views) {
  const ctx = await browser.newContext({ viewport: { width: w, height: h } });
  const page = await ctx.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  // Skip the first-visit entrance so every shot is of the settled layout.
  await page.addInitScript(() => sessionStorage.setItem("wl-seen", "1"));
  await page.goto(`${base}?as=${as}&theme=${theme}${tab && tab.startsWith("#") ? tab : ""}`);
  await page.waitForSelector("header");
  if (tab === "cover") { await page.evaluate(() => { location.hash = "#/jobs"; }); await page.waitForTimeout(900); await page.getByRole("tab", { name: "Cover note" }).click(); await page.getByRole("button", { name: "Write a cover note" }).click(); await page.waitForTimeout(2600); }
  if (tab === "fit") { await page.evaluate(() => { location.hash = "#/jobs"; }); await page.waitForTimeout(900); await page.getByRole("tab", { name: "Fit to your CV" }).click(); }
  if (tab === "sandbox") { await page.getByRole("button", { name: "Start a sandbox" }).first().click(); }
  if (name === "briefing") { await page.getByRole("button", { name: "Write a briefing" }).click(); await page.waitForTimeout(1200); }
  await page.waitForTimeout(700);
  if (name === "inspect") { await page.getByRole("button", { name: "Play" }).click().catch(() => {}); await page.waitForTimeout(300); }
  await page.screenshot({ path: `${out}/${name}-${theme}-${w}.png` });
  const axe = await new AxeBuilder({ page }).analyze();
  // Layout: anything wider than the viewport, and text clipped by its own box.
  const layout = await page.evaluate(() => {
    const vw = document.documentElement.clientWidth;
    // Content clipped by a scrolling ancestor (wide tables, the panning network) is not overflow.
    const clipped = (e) => { for (let p = e.parentElement; p && p !== document.body; p = p.parentElement) { const o = getComputedStyle(p).overflowX; if (o !== "visible") return true; } return false; };
    const over = [...document.querySelectorAll("body *")].filter((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && (r.right > vw + 1 || r.left < -1) && !clipped(e); })
      .slice(0, 5).map((e) => e.tagName + "." + String(e.className).slice(0, 40));
    return { over, scrollW: document.documentElement.scrollWidth, vw };
  });
  report.push({ name, theme, w, errors, layout, axe: axe.violations.map((v) => ({ id: v.id, impact: v.impact, n: v.nodes.length, sample: v.nodes[0]?.target?.join(" ") })) });
  await ctx.close();
}
await browser.close();
writeFileSync(`${out}/report.json`, JSON.stringify(report, null, 1));
const bad = report.filter((r) => r.axe.length || r.errors.length || r.layout.over.length);
for (const r of bad) console.log(r.name, r.theme, r.w, JSON.stringify({ errors: r.errors, over: r.layout.over, axe: r.axe }));
console.log(`${report.length} shots, ${bad.length} with findings`);
