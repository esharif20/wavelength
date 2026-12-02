// Quick look: one screenshot per (url, size), plus page errors. BASE defaults to the dev server.
// node qa/look.mjs <out dir> <path>@<w>x<h>[@dark][@reduce] ...
import { chromium } from "playwright-core";
import { mkdirSync } from "node:fs";

const base = process.env.BASE ?? "http://localhost:5173";
const [out, ...shots] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ channel: "chrome" });
for (const s of shots) {
  const [path, size, ...flags] = s.split("@");
  const [w, h] = size.split("x").map(Number);
  const ctx = await browser.newContext({ viewport: { width: w, height: h }, reducedMotion: flags.includes("reduce") ? "reduce" : "no-preference" });
  const page = await ctx.newPage();
  const errs = [];
  page.on("pageerror", (e) => errs.push(String(e)));
  page.on("console", (m) => m.type() === "error" && errs.push(m.text()));
  await page.addInitScript((dark) => { localStorage.setItem("wl-theme", dark ? "dark" : "light"); sessionStorage.setItem("wl-seen", "1"); }, flags.includes("dark"));
  await page.goto(base + path);
  await page.waitForTimeout(Number(process.env.WAIT ?? 1500));
  const name = `${path.replace(/[^a-z0-9]+/gi, "_")}-${w}${flags.length ? "-" + flags.join("-") : ""}.png`;
  await page.screenshot({ path: `${out}/${name}`, fullPage: flags.includes("full") });
  console.log(name, errs.length ? "ERRORS: " + errs.slice(0, 3).join(" | ") : "ok");
  await ctx.close();
}
await browser.close();
