// Responsive QA: Jobs, Search, Profile and Queue on the mock build (?heavy=1: long titles, many skills) at the owner's
// sizes. Saves a shot per view and size, and audits each page:
//   hscroll   the page scrolls sideways
//   clipped   text cut off with no ellipsis (scrollWidth > clientWidth, overflow not visible, no text-overflow)
//   notip     text truncated with an ellipsis or line clamp but no title/aria-label to read it whole
//   spill     an element whose box leaves its panel
// node qa/responsive.mjs <out dir> [WxH ...]   (preview of qa/vite.mockperf.config.ts on :5203)
import { chromium } from "playwright-core";
import { mkdirSync, writeFileSync } from "node:fs";
const [out, ...sizes] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const SIZES = sizes.length ? sizes : ["1024x768", "1280x800", "1440x900", "1512x982", "1728x1117", "1920x1080", "2560x1440"];
const VIEWS = ["jobs", "search", "profile", "queue"];
const b = await chromium.launch({ channel: "chrome" });
const report = {};
for (const size of SIZES) {
  const [w, h] = size.split("x").map(Number);
  for (const view of VIEWS) {
    const page = await (await b.newContext({ viewport: { width: w, height: h } })).newPage();
    await page.addInitScript(() => { sessionStorage.setItem("wl-seen", "1"); localStorage.setItem("wl.jobs.tour", "done"); localStorage.setItem("wl-sound-hint", "1"); });
    await page.goto(`http://localhost:5203/mock.html?theme=light&heavy=1#/${view}`);
    await page.waitForSelector("header"); await page.waitForTimeout(2200);
    await page.screenshot({ path: `${out}/${size}-${view}.png` });
    report[`${size} ${view}`] = await page.evaluate(() => {
      const r = { hscroll: document.documentElement.scrollWidth > innerWidth + 1, clipped: [], notip: [], spill: [] };
      const label = (el) => `${el.tagName.toLowerCase()}${el.className && typeof el.className === "string" ? "." + el.className.split(/\s+/).slice(0, 3).join(".") : ""} "${(el.textContent ?? "").trim().slice(0, 40)}"`;
      // A tooltip counts on the element itself or on the link or button it sits in, not on a whole panel's label.
      const hasTip = (el) => [el, el.closest("a, button, [role=button], td, li")].some((x) => x && (x.title || x.getAttribute("data-tip")));
      for (const el of document.querySelectorAll("main *, header *")) {
        if (!(el instanceof HTMLElement) || !el.offsetParent || el.closest(".sr-only")) continue;
        const own = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
        if (!own) continue;
        const cs = getComputedStyle(el);
        const overX = el.scrollWidth > el.clientWidth + 1, overY = el.scrollHeight > el.clientHeight + 1;
        const clamp = cs.webkitLineClamp && cs.webkitLineClamp !== "none";
        const ell = cs.textOverflow === "ellipsis";
        if ((overX && (ell || cs.overflowX !== "visible")) || (overY && clamp)) {
          // Hover it first: a title set on hover (lib/autotip) counts, as the user sees it.
          if (ell || clamp) el.dispatchEvent(new PointerEvent("pointerover", { bubbles: true }));
          if ((ell || clamp) && !hasTip(el)) r.notip.push(label(el));
          else if (!ell && !clamp && cs.overflowX === "hidden" && !el.closest(".scroll, [class*=overflow-auto], [class*=overflow-x-auto], .netwrap, table")) r.clipped.push(label(el));
        }
      }
      for (const p of document.querySelectorAll(".panel")) {
        const pr = p.getBoundingClientRect();
        for (const el of p.querySelectorAll("*")) {
          if (!(el instanceof HTMLElement) || !el.offsetParent || el.closest(".scroll, [class*=overflow-auto], .netwrap, .sr-only")) continue;
          const er = el.getBoundingClientRect();
          if (er.width && (er.right > pr.right + 1 || er.left < pr.left - 1)) { r.spill.push(label(el)); break; }
        }
      }
      return r;
    });
    await page.context().close();
  }
}
const rows = Object.entries(report).map(([k, r]) => `${k.padEnd(20)} hscroll=${r.hscroll ? "YES" : "no"} clipped=${r.clipped.length} notip=${r.notip.length} spill=${r.spill.length}`);
console.log(rows.join("\n"));
writeFileSync(`${out}/audit.json`, JSON.stringify(report, null, 1));
await b.close();
