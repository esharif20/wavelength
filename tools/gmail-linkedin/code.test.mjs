// Runs Code.gs against fake Gmail, UrlFetchApp and Script Properties.
// node --test tools/gmail-linkedin/code.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const source = readFileSync(new URL("./Code.gs", import.meta.url), "utf8");
const TOKEN = "t".repeat(43);
const b64 = (s) => Buffer.from(s).toString("base64url");

function load({ props = {}, messages = {}, status = 200 } = {}) {
  const calls = { fetch: [], modify: [], logs: [], queries: [], created: [] };
  const ctx = {
    PropertiesService: { getScriptProperties: () => ({ getProperty: (k) => props[k] ?? null }) },
    Gmail: {
      Users: {
        Messages: {
          list: (_me, o) => { calls.queries.push(o.q); return { messages: Object.keys(messages).map((id) => ({ id })) }; },
          get: (_me, id) => messages[id],
          modify: (body, _me, id) => calls.modify.push({ id, body }),
        },
        Labels: {
          list: () => ({ labels: [{ id: "L1", name: "INBOX" }] }),
          create: (l) => { calls.created.push(l.name); return { id: "L9" }; },
        },
      },
    },
    UrlFetchApp: {
      fetch: (url, o) => { calls.fetch.push({ url, o }); return { getResponseCode: () => status, getContentText: () => '{"code":"format_unrecognised"}' }; },
    },
    Utilities: {
      base64DecodeWebSafe: (s) => Buffer.from(s, "base64url"),
      newBlob: (b) => ({ getDataAsString: () => Buffer.from(b).toString("utf8") }),
    },
    Logger: { log: (f, ...a) => calls.logs.push(a.reduce((s, x) => s.replace("%s", String(x)), f)) },
    JSON,
  };
  vm.createContext(ctx);
  vm.runInContext(source, ctx);
  return { ctx, calls };
}

const alert = (from, html) => ({
  internalDate: "1764748800000",
  payload: {
    mimeType: "multipart/alternative",
    headers: [{ name: "From", value: from }, { name: "Subject", value: "Your job alert" }],
    parts: [
      { mimeType: "text/plain", body: { data: b64("plain") } },
      { mimeType: "text/html", body: { data: b64(html) } },
    ],
  },
});
const HTML = '<a href="https://www.linkedin.com/comm/jobs/view/4100000001/?t=1">Graduate Software Engineer</a><p>Northwind · London</p>';
const props = { WAVELENGTH_TOKEN: TOKEN, WAVELENGTH_API: "https://api.example.invalid/", MAIL_MODE: "off" };

test("searches only LinkedIn alert senders, posts HTML with the token, labels on 2xx", () => {
  const { ctx, calls } = load({ props, messages: { m1: alert("LinkedIn <jobalerts-noreply@linkedin.com>", HTML) } });
  const s = ctx.run().alerts;
  assert.equal(calls.queries[0], "from:(jobalerts-noreply@linkedin.com OR jobs-noreply@linkedin.com) newer_than:2d -label:wavelength/sent");
  assert.equal(calls.fetch.length, 1);
  const { url, o } = calls.fetch[0];
  assert.equal(url, "https://api.example.invalid/jobs/email");
  assert.equal(o.payload, HTML);
  assert.equal(o.headers["X-Wavelength-Token"], TOKEN);
  assert.equal(o.headers["X-Wavelength-From"], "LinkedIn <jobalerts-noreply@linkedin.com>");
  assert.equal(o.headers["X-Wavelength-Date"], new Date(1764748800000).toISOString());
  assert.equal(o.followRedirects, false);
  assert.deepEqual(calls.created, ["wavelength/sent"]);
  assert.equal(JSON.stringify(calls.modify), JSON.stringify([{ id: "m1", body: { addLabelIds: ["L9"] } }]));
  assert.equal(s.sent, 1);
  assert.ok(!calls.logs.join("\n").includes(TOKEN));
});

test("never sends mail from another sender, even if the search returns it", () => {
  const { ctx, calls } = load({ props, messages: { m1: alert("Friend <friend@example.org>", HTML), m2: alert("jobalerts-noreply@linkedin.com.evil.example", HTML) } });
  assert.equal(ctx.run().alerts.skipped, 2);
  assert.equal(calls.fetch.length, 0);
});

test("leaves the message unlabelled on 422 and on server errors", () => {
  for (const status of [422, 503]) {
    const { ctx, calls } = load({ props, status, messages: { m1: alert("jobs-noreply@linkedin.com", HTML) } });
    ctx.run();
    assert.equal(calls.fetch.length, 1);
    assert.equal(calls.modify.length, 0);
  }
});

test("dry run logs what it would send and sends and labels nothing", () => {
  for (const run of ["dryRun", "run"]) {
    const { ctx, calls } = load({ props: { ...props, DRY_RUN: run === "run" ? "1" : "0" }, messages: { m1: alert("jobs-noreply@linkedin.com", HTML) } });
    ctx[run]();
    assert.equal(calls.fetch.length, 0);
    assert.equal(calls.modify.length, 0);
    assert.equal(calls.created.length, 0);
    assert.match(calls.logs[0], /^DRY RUN would POST https:\/\/api\.example\.invalid\/jobs\/email: message m1 from jobs-noreply@linkedin\.com, \d+ bytes, 1 job links$/);
    assert.ok(!calls.logs.join("\n").includes(TOKEN));
  }
});

test("refuses to run without an https api and a token", () => {
  assert.throws(() => load({ props: { WAVELENGTH_TOKEN: TOKEN, WAVELENGTH_API: "http://x" } }).ctx.run(), /WAVELENGTH_API/);
  // No token and no identity token (the fake has no getIdentityToken): keyless setup is not done.
  assert.throws(() => load({ props: { WAVELENGTH_API: "https://x" } }).ctx.run(), /Allow/);
});
