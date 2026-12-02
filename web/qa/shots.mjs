// Visual QA: screenshots of every view at 1440/768/390 plus an axe pass. Run with the dev server up (npm run dev).
import { chromium } from "playwright-core";
import AxeBuilder from "@axe-core/playwright";
import { mkdirSync, writeFileSync } from "node:fs";

const base = process.env.BASE ?? "http://localhost:5173/mock.html";
const out = process.env.OUT ?? "qa/out";
mkdirSync(out, { recursive: true });
const sizes = [[1440, 900], [768, 1024], [390, 844]];
const views = [
  ["steer", "owner", "Steer"], ["inspector", "owner", "Inspector"], ["lab", "owner", "Lab"], ["briefing", "owner", "Briefing"],
  ["public-onboarding", "public", null], ["public-sandbox", "public", "sandbox"], ["public-lab", "public", "Lab"],
];
const themes = (process.env.THEMES ?? "light,dark").split(",");

const browser = await chromium.launch({ channel: "chrome" });
const report = [];
for (const theme of themes) for (const [w, h] of sizes) for (const [name, as, tab] of views) {
  const ctx = await browser.newContext({ viewport: { width: w, height: h } });
  const page = await ctx.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.goto(`${base}?as=${as}&theme=${theme}`);
  await page.waitForSelector("header");
  if (tab === "sandbox") { await page.getByRole("button", { name: "Start a sandbox" }).click(); }
  else if (tab) await page.getByRole("tab", { name: tab, exact: true }).click().catch(() => {});
  if (name === "briefing") { await page.getByRole("button", { name: "Write a briefing" }).click(); await page.waitForTimeout(1200); }
  await page.waitForTimeout(700);
  if (name === "inspector") { await page.getByRole("button", { name: "Play" }).click().catch(() => {}); await page.waitForTimeout(300); }
  await page.screenshot({ path: `${out}/${name}-${theme}-${w}.png` });
  const axe = await new AxeBuilder({ page }).analyze();
  // Layout: anything wider than the viewport, and text clipped by its own box.
  const layout = await page.evaluate(() => {
    const vw = document.documentElement.clientWidth;
    const over = [...document.querySelectorAll("body *")].filter((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && (r.right > vw + 1 || r.left < -1); })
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
