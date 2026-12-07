// Cover release 2 live e2e (.tsf/briefs/cover-improve-1.md): the test account (wl-e2e, a fictional CV) writes a cover
// note on the live site and the release-2 items are checked: requirement pins and their count, evidence on hover,
// a pin as a box, the ad's axes in the fan, a steered pass and its version, the trimmed notice if the server cut one,
// and that every number in the letter is in the CV or the ad. Shots under .tsf/review/cover-improve/live/.
//
//   WL_E2E_PASSWORD="$(gcloud secrets versions access latest --secret wl-e2e-password)" node qa/cover-improve-live.mjs
//   MOCK=1 SITE=http://localhost:5173 node qa/cover-improve-live.mjs   # the same steps on the mock site, no sign-in
//
// The flow is the owner's since cover feel 2 C and 3: a saved letter opens with the knob at the body's start and the
// body hidden. The knob is dragged forward to write it on and let rest; it is moved only by drags (upstream has no
// keyboard path; ours, arrows and End, is not what an owner uses).
//
// The password and tokens come from the env and are never printed.
import { chromium } from "playwright-core";
import { execSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

const MOCK = process.env.MOCK === "1";
const site = process.env.SITE ?? (MOCK ? "http://localhost:5173" : "https://wavelength-es01.web.app");
const email = process.env.WL_E2E_EMAIL ?? "wl-e2e@example.com";
const password = process.env.WL_E2E_PASSWORD;
if (!password && !MOCK) throw new Error("set WL_E2E_PASSWORD");
const root = dirname(execSync("git rev-parse --path-format=absolute --git-common-dir").toString().trim());
const OUT = process.env.OUT ?? join(root, ".tsf/review/cover-improve/live");
mkdirSync(OUT, { recursive: true });

let apiKey, tok;
if (!MOCK) {
// The key the deployed bundle signs in with (Hosting's init.json names another web app's key).
const html = await (await fetch(site + "/")).text();
const bundle = html.match(/assets\/[^"]+\.js/)?.[0];
apiKey = process.env.WL_API_KEY ?? (await (await fetch(`${site}/${bundle}`)).text()).match(/AIza[0-9A-Za-z_-]{35}/)?.[0];
if (!apiKey) throw new Error("no web apiKey in the bundle");
const r = await fetch(`https://identitytoolkit.googleapis.com/v1/accounts:signInWithPassword?key=${apiKey}`, {
  method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email, password, returnSecureToken: true }),
});
if (!r.ok) throw new Error(`sign-in failed: HTTP ${r.status}`);
tok = await r.json();
}

const t0 = Date.now();
const log = (...a) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s]`, ...a);
const fails = [], notes = [];
const check = (ok, what) => { if (!ok) fails.push(what); log(ok ? "ok  " : "FAIL", what); };

const b = await chromium.launch({ channel: "chrome" });
const ctx = await b.newContext({ viewport: { width: 1440, height: 900 } });
const pg = await ctx.newPage();
pg.on("pageerror", (e) => log("pageerror", e.message.slice(0, 160)));
// What the server said: the CV (for the number check), realize answers, look-ahead answers, trimmed frames.
const seen = { profile: "", job: "", other: "", realize: [], lookahead: [], axes: [], lookaheadStatus: [], trimmed: 0 };
pg.on("response", async (res) => {
  const u = res.url();
  if (/\/cover\/[^/]+\/lookahead$/.test(u)) seen.lookaheadStatus.push(res.status());
  try {
    // Anything else the cover read (company research, the tailoring): where a number not in the CV came from.
    if (/\/(cover|tailorings|research)\b/.test(u) && (res.headers()["content-type"] ?? "").includes("json")) seen.other += " " + (await res.text().catch(() => ""));
    if (/\/profile(\?|$)/.test(u) && res.request().method() === "GET") seen.profile = await res.text();
    else if (/\/cover\/[^/]+\/realize$/.test(u)) seen.realize.push(await res.json());
    else if (/\/cover\/[^/]+\/lookahead$/.test(u)) seen.lookahead.push(await res.json());
    else if (/\/cover\/[^/]+\/axes$/.test(u)) seen.axes.push(await res.json());
    else if (/\/cover\/[^/]+(\/stream|\/note|\/write)?/.test(u) && (res.headers()["content-type"] ?? "").includes("event-stream")) {
      const body = await res.text().catch(() => "");
      seen.trimmed += (body.match(/^event: ?trimmed/gm) ?? []).length;
    }
  } catch { /* a body already gone */ }
});

if (MOCK) {
  await pg.goto(`${site}/mock.html?lookahead=refused&full=1&theme=light#/jobs`);
} else {
await pg.goto(site + "/");
await pg.evaluate(({ tok, apiKey, email }) => new Promise((ok, bad) => {
  const open = indexedDB.open("firebaseLocalStorageDb", 1);
  open.onupgradeneeded = () => open.result.createObjectStore("firebaseLocalStorage", { keyPath: "fbase_key" });
  open.onerror = () => bad(open.error);
  open.onsuccess = () => {
    const now = Date.now();
    const value = {
      uid: tok.localId, email, emailVerified: false, isAnonymous: false, apiKey, appName: "[DEFAULT]",
      providerData: [{ providerId: "password", uid: email, email, displayName: null, phoneNumber: null, photoURL: null }],
      stsTokenManager: { refreshToken: tok.refreshToken, accessToken: tok.idToken, expirationTime: now + Number(tok.expiresIn) * 1000 },
      createdAt: String(now), lastLoginAt: String(now),
    };
    const tx = open.result.transaction("firebaseLocalStorage", "readwrite");
    tx.objectStore("firebaseLocalStorage").put({ fbase_key: `firebase:authUser:${apiKey}:[DEFAULT]`, value });
    tx.oncomplete = () => ok(); tx.onerror = () => bad(tx.error);
  };
}), { tok, apiKey, email });
}
// Set in the page, then reloaded: an init script added here never ran, as going on to /#/jobs only changes the
// hash (no new document), so the tours' keys were never set and the cover tour opened on every run.
await pg.evaluate(() => {
  for (const [k, v] of [["wl.jobs.tour", "done"], ["wl.cover.demo", "seen"], ["wl.cover.nudged", "1"], ["wl.sp.nudged", "1"], ["wl.cover.tour", "done"]]) localStorage.setItem(k, v);
});
if (!MOCK) await pg.goto(site + "/#/jobs");
await pg.reload();
await pg.getByRole("button", { name: "Write note" }).first().waitFor({ timeout: 60000 });
await pg.waitForTimeout(1500);
if (!MOCK && await pg.getByRole("button", { name: "Sign in with Google" }).isVisible().catch(() => false)) { await b.close(); throw new Error("not signed in: the page shows the sample"); }
for (let i = 0; i < 3 && await pg.locator(".tour-root").count(); i++) await pg.keyboard.press("Escape");
// NEXT=n: n jobs down the list (J), for a job whose ad has two requirements the CV backs (the server's job axes).
for (let i = 0; i < Number(process.env.NEXT ?? 0); i++) { await pg.keyboard.press("j"); await pg.waitForTimeout(600); }
seen.job = (await pg.locator("main").first().textContent().catch(() => "")) ?? "";
await pg.getByRole("button", { name: "Write note" }).first().click();
const knobEl = pg.locator(".sp-main").first();
await knobEl.waitFor({ timeout: 30000 });
async function settle(max = 120) {
  let last = -1;
  for (let i = 0; i < max; i++) {
    const n = await pg.evaluate(() => document.querySelector(".sp-text")?.textContent?.length ?? 0);
    const gen = await knobEl.evaluate((k) => k.hasAttribute("data-generating") || k.hasAttribute("data-autoplay"));
    if (n === last && !gen && n > 0) return;
    last = n; await pg.waitForTimeout(1000);
  }
}
const shownWords = () => pg.evaluate(() => (document.querySelector(".sp-text")?.textContent ?? "").split(/\s+/).filter(Boolean).length);
const knob = async () => { await knobEl.evaluate((k) => k.scrollIntoView({ block: "center" })); await pg.waitForTimeout(50); const r = await knobEl.boundingBox(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; };
/** The text column's edges and its last two lines' middles (viewport). */
const column = () => pg.evaluate(() => {
  const el = document.querySelector(".sp-text"), r = el.getBoundingClientRect(), range = document.createRange();
  range.selectNodeContents(el);
  const ys = [...new Set([...range.getClientRects()].filter((q) => q.width > 2).map((q) => Math.round(q.top + q.height / 2)))].sort((a, b) => a - b);
  return { l: r.left, r: r.right, last: ys.at(-1), before: ys.at(-2) ?? ys.at(-1) };
});
/** Drags the knob to `to(knob, column)` (viewport) and lets it rest there (a rest past the written text asks for more). */
async function dragKnob(to) {
  const k = await knob();
  const p = to(k, await column());
  await pg.mouse.move(k.x, k.y);
  await pg.mouse.down();
  await pg.mouse.move(p.x, p.y, { steps: 12 });
  await pg.waitForTimeout(150);
  await pg.mouse.up();
  await pg.mouse.move(5, 5);
}
/**
 * Writes the letter on to its end by dragging: each drag goes to the column's right edge, 240 px down, then rests.
 * Stops when a drag and its rest add no words.
 */
async function writeOn(what) {
  const counts = [await shownWords()];
  for (let i = 0; i < 12; i++) {
    await dragKnob((k, c) => ({ x: c.r - 4, y: k.y + 240 }));
    await pg.waitForTimeout(1200);
    await settle(90);
    counts.push(await shownWords());
    if (counts.at(-1) <= counts.at(-2)) break;
  }
  log(what, "words shown after each drag", JSON.stringify(counts));
  notes.push(`${what}: words shown after each drag ${JSON.stringify(counts)}`);
  return counts;
}
await settle();
// Item 3: the saved letter waits with its body hidden; nothing is pinned or counted until sentences are shown.
const waiting = await shownWords();
log("opened with", waiting, "words shown");
const opened = await writeOn("write on");
// A letter written fresh (no saved one: the mock) is shown whole already; a saved one opens with its body hidden.
if (waiting < 40) check(opened.at(-1) > waiting + 40, "dragging the knob forward writes the saved letter on");
// With wl.cover.tour set the tour must stay closed: shown, it is a failure (and is skipped so the run goes on).
const skipTour = async () => { const t = pg.getByRole("button", { name: "Skip tour" }); if (await t.isVisible().catch(() => false)) { check(false, "the cover tour stays closed with wl.cover.tour=done"); await t.click(); await pg.waitForTimeout(300); } };
await skipTour();
log("first pass", await pg.evaluate(() => document.querySelector(".sp-text").textContent.split(/\s+/).length), "words");
const boxes = () => pg.evaluate(() => Number(document.querySelector('.sp-status [data-field="boxes"] b')?.textContent ?? 0));
notes.push(`boxes after the first pass ${await boxes()}`);

// W1
await pg.locator(".req-pin").first().waitFor({ timeout: 20000 }).catch(() => {});
await pg.waitForTimeout(1000);
const covers = (await pg.locator('[data-testid="cover-covers"]').textContent().catch(() => ""))?.trim();
const pins = await pg.evaluate(() => [...document.querySelectorAll(".req-pin")].map((p) => p.textContent));
log("covers", covers, "pins", JSON.stringify(pins));
check(/^Covers \d+ of \d+ requirements$/.test(covers ?? ""), "W1 the count shows");
check(pins.length > 0, "W1 requirement pins appear");
await pg.locator('[data-testid="cover-covers"]').evaluate((e) => e.scrollIntoView({ block: "start" })).catch(() => {});
await pg.mouse.move(5, 5); await pg.waitForTimeout(300);
await pg.screenshot({ path: `${OUT}/1-requirement-pins.png` });

// Upstream main.ts:210: a quick double click on the knob reveals the look-ahead's phrases as attention boxes, each
// with the boxRevealed sound (counted as audio sources started).
{
  await pg.evaluate(() => {
    window.__sounds = 0;
    const start = AudioScheduledSourceNode.prototype.start;
    AudioScheduledSourceNode.prototype.start = function (...a) { window.__sounds += 1; return start.apply(this, a); };
  });
  const before = await boxes();
  const k = await knob();
  await pg.mouse.dblclick(k.x, k.y);
  let after = before;
  for (let i = 0; i < 120 && after === before; i++) { await pg.waitForTimeout(250); after = await boxes(); }
  await pg.waitForTimeout(800);
  after = await boxes();
  const sounded = await pg.evaluate(() => window.__sounds);
  const shown = await pg.evaluate(() => [...document.querySelectorAll(".attention-knob, .sp-box, [data-box]")].length);
  const phrases = seen.lookahead.map((l) => l.phrases?.length ?? 0);
  log("double click", { before, after, sounded, shown, phrases });
  notes.push(`double click: boxes ${before} -> ${after}, sounds started ${sounded}, phrases per lookahead ${JSON.stringify(phrases)}`);
  check(after > before, "a double click on the knob reveals the look-ahead's phrases as boxes");
  check(sounded >= after - before, "each revealed box sounds");
  await pg.screenshot({ path: `${OUT}/0-double-click-boxes.png` });
  // Collapse again so the steps below start as before.
  await pg.mouse.dblclick(k.x, k.y);
  await pg.waitForTimeout(600);
}

// W2
if (pins.length) {
  await pg.locator(".req-pin").first().scrollIntoViewIfNeeded();
  await pg.locator(".req-pin").first().hover(); await pg.waitForTimeout(300);
  const tip = await pg.evaluate(() => { const t = document.querySelector(".sp-evidence"); return t && !t.hidden ? t.textContent : null; });
  log("evidence", tip);
  check(!!tip && tip.startsWith("From your CV"), "W2 hovering a pin shows its CV line");
  await pg.screenshot({ path: `${OUT}/2-evidence.png` });
  const before = await boxes();
  await pg.locator(".req-pin").first().click(); await pg.waitForTimeout(400);
  check((await boxes()) === before + 1, "W2 pressing a pin adds a box");
}

// W4: back a little (a drag onto the line before the last) so a vector has text after it, then double press and hold.
await dragKnob((k, c) => ({ x: c.l + (c.r - c.l) * 0.4, y: c.before }));
await pg.waitForTimeout(800);
notes.push(`W4 knob dragged back to ${await shownWords()} words`);
{
  const k = await knob();
  await pg.mouse.move(k.x, k.y);
  await pg.mouse.down(); await pg.mouse.up(); await pg.waitForTimeout(60);
  await pg.mouse.down(); await pg.waitForTimeout(650);
  await pg.mouse.move(k.x, k.y + 50, { steps: 8 });
  let menu = [];
  for (let i = 0; i < 40 && !menu.length; i++) {
    await pg.waitForTimeout(250);
    menu = await pg.evaluate(() => [...document.querySelectorAll(".sp-hud text")].filter((t) => !t.hasAttribute("data-readout")).map((t) => t.textContent));
  }
  log("menu", JSON.stringify(menu));
  check(menu.some((m) => m.endsWith("from the ad")), "W4 the ad's axes are in the menu, tagged");
  check(menu.length && menu[0].endsWith("from the ad"), "W4 an ad axis comes first");
  await pg.screenshot({ path: `${OUT}/3-menu-from-the-ad.png` });
  await pg.mouse.move(k.x, k.y + 170, { steps: 10 });
  await pg.mouse.up();
}
// The dropped knob steers the next pass from the knob on.
await skipTour();
const lenAt = await pg.evaluate(() => document.querySelector(".sp-text").textContent.length);
let started = false;
for (let i = 0; i < 12 && !started; i++) {
  await pg.waitForTimeout(250);
  started = await pg.evaluate((n) => document.querySelector(".sp-main")?.hasAttribute("data-generating") || document.querySelector(".sp-text").textContent.length > n, lenAt);
}
// W is not a key since cover feel 3 (the controls are Spaceship's): no fallback, a drop that starts nothing is a finding.
notes.push(`the vector drop ${started ? "started a pass" : "started no pass in 3 s"}`);
await pg.waitForTimeout(1500);
await settle();
await skipTour();
await pg.waitForTimeout(3000);
// A knob pins once the main knob reads into a sentence that delivers it: read on to the end of what was written.
await writeOn("read on");
await pg.waitForTimeout(2500);
const pinnedKnobs = await pg.evaluate(() => [...document.querySelectorAll(".future[data-pinned]")].map((f) => (f.textContent || "").trim()));
log("pinned knobs", JSON.stringify(pinnedKnobs));
notes.push(`knobs pinned after reading on ${JSON.stringify(pinnedKnobs)}`);
if (pinnedKnobs.length) await pg.screenshot({ path: `${OUT}/5-knob-pinned.png` });
const versions = await pg.evaluate(() => [...document.querySelectorAll(".sp-version")].map((v) => ({ current: v.hasAttribute("aria-current"), title: v.title })));
log("versions", JSON.stringify(versions));
check(versions.length >= 2 && versions.at(-1).current, "W3 the steered pass is a version, current");
const trimmedShown = await pg.getByText("Stopped before an unsupported claim").isVisible().catch(() => false);
notes.push(`trimmed frames ${seen.trimmed}, notice ${trimmedShown ? "shown" : "not shown"}`);
if (seen.trimmed) check(trimmedShown, "W5 a trimmed frame shows the notice");
await pg.locator(".sp-versions").scrollIntoViewIfNeeded().catch(() => {});
await pg.waitForTimeout(500);
await pg.screenshot({ path: `${OUT}/4-versions${trimmedShown ? "-trimmed" : ""}.png` });

// No invented number: every number in the letter is in the CV or the ad.
const letter = await pg.evaluate(() => document.querySelector(".sp-text").textContent);
const norm = (s) => s.replace(/[,\s]/g, "");
const source = norm(seen.profile + " " + seen.job);
const body = letter.split(/Dear [^,\n]*,/).slice(1).join(" ") || letter;
const nums = [...new Set(body.match(/\d[\d,.]*%?/g) ?? [])].map((n) => n.replace(/[.,]$/, ""));
// The company research is a source too (a fact about the company, not a claim about the owner).
const invented = nums.filter((n) => !norm(source + seen.other).includes(norm(n).replace(/%$/, "")));
const fromResearch = nums.filter((n) => !source.includes(norm(n).replace(/%$/, "")) && !invented.includes(n));
if (fromResearch.length) notes.push(`numbers from the company research ${JSON.stringify(fromResearch)}`);
log("numbers", JSON.stringify(nums), "in none of the CV, the ad, the research", JSON.stringify(invented));
for (const n of invented) {
  const at = body.indexOf(n);
  log("  in context:", JSON.stringify(body.slice(Math.max(0, at - 80), at + 40)), norm(seen.other).includes(norm(n)) ? "(found in the cover's research or tailoring answers)" : "(found nowhere the page read)");
}
check(seen.profile.length > 0, "the CV was read for the number check");
check(!invented.length, "no invented number in the letter");
if (versions.length >= 2) {
  await pg.locator(".sp-version").first().click(); await pg.waitForTimeout(500);
  const restored = await pg.evaluate(() => document.querySelector(".sp-text").textContent);
  check(restored !== letter, "W3 clicking the first version restores it");
}

const reqAnswers = seen.realize.filter((a) => a.req_hits);
const evid = seen.realize.flatMap((a) => [...(a.hits ?? []), ...(a.req_hits ?? [])]).filter((h) => h.evidence).length;
notes.push(`realize calls ${seen.realize.length} (${reqAnswers.length} with reqs, ${evid} hits with evidence)`);
notes.push(`lookahead calls ${seen.lookahead.length}: ${seen.lookahead.map((l) => `${l.phrases?.length ?? 0} phrases, dims ${(l.dims ?? []).map((d) => `${d.name}/${d.source ?? "?"}`).join(" ")}`).join("; ")}`);
notes.push(`boxes at the end ${await boxes()}`);
notes.push(`knob pins ${await pg.evaluate(() => document.querySelector('.sp-status [data-field="pinned"] b')?.textContent ?? "?")}, knobs ${JSON.stringify(await pg.evaluate(() => [...document.querySelectorAll(".future")].map((f) => (f.textContent || "").trim() + ["tuned", "tracking", "pinned"].filter((a) => f.hasAttribute("data-" + a)).map((a) => ` [${a}]`).join(""))))}`);
notes.push(`job: ${(await pg.locator("h1, h2").first().textContent().catch(() => "?"))?.trim().slice(0, 80)}`);
// The server makes job axes from the ad's themes the CV backs: two requirement themes for emphasis, two research ones for company.
const axes = seen.axes.at(-1)?.axes ?? [];
const backed = (src) => axes.filter((t) => t.source === src && t.evidence?.length).map((t) => t.label);
notes.push(`axes ${axes.length}: backed requirements ${JSON.stringify(backed("requirement"))}, backed research ${JSON.stringify(backed("research"))}`);
notes.push(`lookahead statuses ${JSON.stringify(seen.lookaheadStatus)}, letter ${letter.length} characters`);
writeFileSync(`${OUT}/result.json`, JSON.stringify({ covers, pins, versions, nums, invented, notes, fails }, null, 2));
writeFileSync(`${OUT}/letter.txt`, letter);
await b.close();
for (const n of notes) log("note", n);
console.log(`\n${fails.length ? `FAIL: ${fails.join("; ")}` : "PASS"}; shots in ${OUT}`);
process.exit(fails.length ? 1 : 0);
