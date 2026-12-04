// Cover v4 live e2e on the fictional e2e account: open, outline, write (one letter), lock, aim, flip a version,
// steer twice, reopen. Shots at 1512 px. Logs each /cover call's mode and status (never letter text).
const path = require("path");
const fs = require("fs");
const auth = require("./auth");
const { chromium } = require("/Users/eshansharif/dev/projects/wavelength/.tsf/lanes/cover/web/node_modules/playwright-core");
const SITE = "https://wavelength-es01.web.app";
const JOB = process.argv[2] || "48926d883cea1db4";
const OUT = "/Users/eshansharif/dev/projects/wavelength/.tsf/lanes/cover/.tsf/review/cover-v4/live";
fs.mkdirSync(OUT, { recursive: true });
const log = [];
const step = (name, data = {}) => { const row = { t: new Date().toISOString().slice(11, 19), step: name, ...data }; log.push(row); console.log(JSON.stringify(row)); };

(async () => {
  const a = await auth();
  const b = await chromium.launch({ channel: "chrome" });
  const ctx = await b.newContext({ viewport: { width: 1512, height: 982 } });
  const pg = await ctx.newPage();
  const calls = [];
  pg.on("request", (r) => {
    const u = new URL(r.url());
    if (!/\/cover\//.test(u.pathname) || r.method() !== "POST") return;
    let mode = "";
    try { const j = JSON.parse(r.postData() || "{}"); mode = j.mode || (j.outline ? "outline" : u.pathname.split("/").pop()); } catch { /* not JSON */ }
    calls.push({ path: u.pathname.replace(/\/cover\/[^/]+/, "/cover/{id}"), mode, at: Date.now(), req: r });
  });
  pg.on("response", (res) => { const c = calls.find((x) => x.req === res.request()); if (c) c.status = res.status(); });
  // Seed Firebase Auth's IndexedDB record on the site's origin, then load the app signed in.
  await pg.goto(`${SITE}/__/firebase/init.json`);
  await pg.evaluate(async ({ a }) => {
    const key = `firebase:authUser:${a.apiKey}:[DEFAULT]`;
    const user = { uid: a.uid, email: "wl-e2e@example.com", emailVerified: false, isAnonymous: false,
      providerData: [{ providerId: "password", uid: "wl-e2e@example.com", email: "wl-e2e@example.com", displayName: null, phoneNumber: null, photoURL: null }],
      stsTokenManager: { refreshToken: a.refreshToken, accessToken: a.idToken, expirationTime: Date.now() + a.expiresIn * 1000 },
      createdAt: String(Date.now()), lastLoginAt: String(Date.now()), apiKey: a.apiKey, appName: "[DEFAULT]" };
    await new Promise((ok, bad) => {
      const req = indexedDB.open("firebaseLocalStorageDb", 1);
      req.onupgradeneeded = () => req.result.createObjectStore("firebaseLocalStorage", { keyPath: "fbase_key" });
      req.onerror = () => bad(req.error);
      req.onsuccess = () => { const tx = req.result.transaction("firebaseLocalStorage", "readwrite"); tx.objectStore("firebaseLocalStorage").put({ fbase_key: key, value: user }); tx.oncomplete = ok; tx.onerror = () => bad(tx.error); };
    });
  }, { a });
  const shot = async (name) => { await pg.screenshot({ path: path.join(OUT, `${name}.png`) }); step("shot", { name }); };
  const sentencesShown = () => pg.getByTestId("cover-text").textContent();

  await pg.goto(`${SITE}/#/jobs/${JOB}`);
  await pg.waitForTimeout(8000);
  step("open", { url: pg.url() });
  await shot("01-job");
  // Open the writer.
  await pg.getByRole("button", { name: "Write note" }).first().click();
  const outline = pg.getByRole("region", { name: "Outline" });
  const gotOutline = await outline.waitFor({ timeout: 30000 }).then(() => true, () => false);
  step("outline", { shown: gotOutline, paragraphs: gotOutline ? await outline.getByRole("article").count() : 0 });
  await shot("02-outline");
  if (process.env.DRY) { fs.writeFileSync(path.join(OUT, "steps-dry.json"), JSON.stringify(log, null, 1)); await b.close(); return; }
  if (gotOutline) await pg.getByRole("button", { name: "Write this letter" }).click();
  const t0 = Date.now();
  await pg.waitForTimeout(2500);
  await shot("03-writing");
  const done = await pg.getByText(/^(All claims backed by your CV|\d+ claims? to check|No claims flagged)$/).first().waitFor({ timeout: 120000 }).then(() => true, () => false);
  step("written", { done, ms: Date.now() - t0 });
  await pg.waitForTimeout(4000); // the axes (3 s floor)
  await shot("04-written");

  // Lock: pick the second sentence by clicking it, then Lock.
  const text = pg.getByTestId("cover-text");
  const box = await text.boundingBox();
  const all = (await sentencesShown()) || "";
  await pg.mouse.click(box.x + 60, box.y + 12); // the first line of the body
  const pick = pg.getByRole("region", { name: "Selected sentence" });
  await pick.waitFor({ timeout: 10000 });
  const picked = (await pick.locator("p.ov-text").textContent().catch(() => "")) || "";
  await pick.getByRole("button", { name: "Lock" }).click();
  step("lock", { picked_chars: picked.length });
  await shot("05-locked");

  // Aim: pick another sentence through the knob (keyboard, not screen points: the page scrolls), then the first
  // evidence option offered for it.
  const knob = pg.getByRole("button", { name: /^Drag to read the letter/ });
  await knob.focus();
  await pg.keyboard.press("End");
  for (let i = 0; i < 6; i++) await pg.keyboard.press("ArrowLeft");
  await pg.keyboard.press("l"); await pg.waitForTimeout(150); await pg.keyboard.press("l"); // pick, then unlock it again
  await pg.waitForTimeout(400);
  const opts = pick.getByRole("list", { name: "Evidence to use instead" }).getByRole("button");
  const nOpts = await opts.count().catch(() => 0);
  let aimOk = false;
  if (nOpts) {
    const before = await sentencesShown();
    await opts.first().click();
    aimOk = await pg.getByRole("status", { name: "Swapped" }).or(pick.locator(".sp-aimed")).first().waitFor({ timeout: 30000 }).then(() => true, () => false);
    const after = await sentencesShown();
    step("aim", { options: nOpts, swapped: aimOk, changed: before !== after, locked_kept: after.includes(picked.trim()) });
  } else step("aim", { options: 0 });
  await shot("06-aimed");

  // Variant flip: other versions of the picked sentence's paragraph, flip once, then Use.
  const alts = pick.getByRole("button", { name: "Other versions of this paragraph" });
  if (await alts.count()) {
    await alts.click();
    const group = pick.getByRole("group", { name: "Paragraph versions" });
    const ok = await group.waitFor({ timeout: 30000 }).then(() => true, () => false);
    let label1 = "", label2 = "";
    if (ok) {
      label1 = await group.locator("[aria-live]").textContent();
      await shot("07-version-1");
      await group.getByRole("button", { name: "Next version" }).click();
      label2 = await group.locator("[aria-live]").textContent();
      await shot("08-version-flipped");
      if (/Original/.test(label2)) await group.getByRole("button", { name: "Next version" }).click();
      await group.getByRole("button", { name: "Use" }).click();
    }
    const after = await sentencesShown();
    step("versions", { shown: ok, first: label1, flipped_to: label2, locked_kept: after.includes(picked.trim()),
      refused: ok ? "" : await pick.getByRole("status").first().textContent().catch(() => "") });
  } else step("versions", { button: false });
  await pick.getByRole("button", { name: "Clear the selection" }).click().catch(() => {});

  // Steer twice: a requirement card's More (or Add), each a paragraph lean.
  for (const n of [1, 2]) {
    const card = pg.locator("article.sp-req").filter({ has: pg.getByRole("button", { name: /^(More|Add)$/ }) }).nth(n - 1);
    if (!(await card.count())) { step(`steer${n}`, { card: false }); continue; }
    const label = await card.getAttribute("aria-label");
    const before = await sentencesShown();
    await card.getByRole("button", { name: /^(More|Add)$/ }).click();
    const ghost = pg.getByRole("status", { name: "Paragraph rewrite" });
    await ghost.waitFor({ timeout: 30000 }).catch(() => {});
    await pg.waitForFunction(() => { const g = document.querySelector('[aria-label="Paragraph rewrite"]'); return g && g.getAttribute("data-state") !== "loading"; }, null, { timeout: 60000 }).catch(() => {});
    const state = await ghost.getAttribute("data-state").catch(() => null);
    const after = await sentencesShown();
    step(`steer${n}`, { requirement: label, state, changed: before !== after, locked_kept: after.includes(picked.trim()) });
    await shot(`09-steer-${n}`);
    await pg.waitForTimeout(3500);
  }
  const final = await sentencesShown();

  // Reopen: close the writer and open it again; the saved letter comes back with no model call.
  await pg.getByRole("button", { name: /close|back/i }).first().click().catch(() => {});
  await pg.waitForTimeout(2000);
  await pg.goto(`${SITE}/#/jobs/${JOB}`);
  await pg.reload();
  await pg.waitForTimeout(8000);
  const n0 = calls.length;
  await pg.getByRole("button", { name: "Write note" }).first().click();
  await pg.waitForTimeout(6000);
  const reopened = await sentencesShown().catch(() => "");
  step("reopen", { same_as_final: reopened.replace(/\s+/g, " ").trim() === final.replace(/\s+/g, " ").trim(), locked_kept: reopened.includes(picked.trim()),
    lock_marked: await pg.getByRole("region", { name: "Selected sentence" }).count(), stream_calls_on_reopen: calls.slice(n0).filter((c) => c.path.endsWith("/stream")).map((c) => c.mode || "note") });
  await shot("10-reopened");

  const split = {};
  for (const c of calls) { const k = `${c.path} ${c.mode || "note"} ${c.status ?? "?"}`; split[k] = (split[k] || 0) + 1; }
  step("calls", { split });
  fs.writeFileSync(path.join(OUT, "steps.json"), JSON.stringify(log, null, 1));
  await b.close();
})().catch((e) => { step("error", { message: e.message.split("\n")[0] }); fs.writeFileSync(path.join(OUT, "steps.json"), JSON.stringify(log, null, 1)); process.exit(1); });
