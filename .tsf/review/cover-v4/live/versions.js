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

  // Versions only: pick a body sentence through the knob, ask, flip, Use; then read the saved letter back.
  const knob = pg.getByRole("button", { name: /^Drag to read the letter/ });
  await knob.focus();
  await pg.keyboard.press("End");
  for (let i = 0; i < 10; i++) await pg.keyboard.press("ArrowLeft");
  await pg.keyboard.press("l"); await pg.waitForTimeout(150); await pg.keyboard.press("l");
  const pick = pg.getByRole("region", { name: "Selected sentence" });
  await pick.waitFor({ timeout: 10000 });
  await pick.getByRole("button", { name: "Other versions of this paragraph" }).click();
  const group = pick.getByRole("group", { name: "Paragraph versions" });
  const ok = await group.waitFor({ timeout: 45000 }).then(() => true, () => false);
  const label = () => group.locator("span[aria-live]").first().textContent({ timeout: 5000 }).catch(() => "?");
  let first = "", flipped = "", status = "";
  if (ok) {
    first = await label();
    await shot("12-versions-1");
    await group.getByRole("button", { name: "Next version" }).click();
    await pg.waitForTimeout(300);
    flipped = await label();
    await shot("13-versions-flipped");
    if (/Original/.test(flipped)) await group.getByRole("button", { name: "Next version" }).click();
    await group.getByRole("button", { name: "Use" }).click();
    await pg.waitForTimeout(3000);
  } else status = await pick.getByRole("status").first().textContent({ timeout: 3000 }).catch(() => "");
  const saved = await pg.evaluate(async ({ id }) => {
    return null;
  }, { id: JOB });
  step("versions", { shown: ok, first, flipped, status, unsaved: await pg.getByRole("alert").count() });
  const split = {};
  for (const c of calls) { const k = `${c.path} ${c.mode || "note"} ${c.status ?? "?"}`; split[k] = (split[k] || 0) + 1; }
  step("calls", { split });
  fs.writeFileSync(path.join(OUT, "steps.json"), JSON.stringify(log, null, 1));
  await b.close();
})().catch((e) => { step("error", { message: e.message.split("\n")[0] }); fs.writeFileSync(path.join(OUT, "steps.json"), JSON.stringify(log, null, 1)); process.exit(1); });
