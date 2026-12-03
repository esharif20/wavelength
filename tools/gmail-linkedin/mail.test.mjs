// Recruiting mail (JR-70) and setup, against fake Gmail, UrlFetchApp,
// ScriptApp and Script Properties. All mail here is synthetic.
// node --test tools/gmail-linkedin/mail.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const source = readFileSync(new URL("./Code.gs", import.meta.url), "utf8");
const TOKEN = "t".repeat(43);
const b64 = (s) => Buffer.from(s).toString("base64url");

function load({ props = {}, mail = {}, status = 200, answer = '{"settled":"rules","label":"applied"}', source: src = source } = {}) {
  const calls = { fetch: [], modify: [], logs: [], queries: [], created: [], triggers: [] };
  const store = { ...props };
  const ctx = {
    PropertiesService: { getScriptProperties: () => ({ getProperty: (k) => store[k] ?? null, setProperty: (k, v) => { store[k] = v; } }) },
    ScriptApp: {
      getProjectTriggers: () => calls.triggers.map((f) => ({ getHandlerFunction: () => f.split("/")[0] })),
      newTrigger: (f) => ({ timeBased: () => ({ everyMinutes: (n) => ({ create: () => calls.triggers.push(f + "/" + n) }) }) }),
    },
    Gmail: {
      Users: {
        Messages: {
          list: (_me, o) => {
            calls.queries.push(o.q);
            // Alert searches get nothing here; the mail search gets every message.
            return { messages: o.q.startsWith("from:(jobalerts") ? [] : Object.keys(mail).map((id) => ({ id })) };
          },
          get: (_me, id) => mail[id],
          modify: (body, _me, id) => calls.modify.push({ id, label: body.addLabelIds[0] }),
        },
        Labels: {
          list: () => ({ labels: [{ id: "L1", name: "INBOX" }] }),
          create: (l) => { calls.created.push(l.name); return { id: "id:" + l.name }; },
        },
      },
    },
    UrlFetchApp: {
      fetch: (url, o) => { calls.fetch.push({ url, o, body: JSON.parse(o.payload) }); return { getResponseCode: () => status, getContentText: () => answer }; },
    },
    Utilities: {
      base64DecodeWebSafe: (s) => Buffer.from(s, "base64url"),
      newBlob: (b) => ({ getDataAsString: () => Buffer.from(b).toString("utf8") }),
    },
    Logger: { log: (f, ...a) => calls.logs.push(a.reduce((s, x) => s.replace("%s", String(x)), f)) },
    JSON,
  };
  vm.createContext(ctx);
  vm.runInContext(src, ctx);
  return { ctx, calls, store };
}

const msg = (from, subject, parts) => ({
  internalDate: "1764748800000",
  payload: { mimeType: "multipart/alternative", headers: [{ name: "From", value: from }, { name: "Subject", value: subject }], parts },
});
const plain = (t) => ({ mimeType: "text/plain", body: { data: b64(t) } });
const html = (t) => ({ mimeType: "text/html", body: { data: b64(t) } });

const props = { WAVELENGTH_TOKEN: TOKEN, WAVELENGTH_API: "https://api.example.invalid" };
const mail = {
  a: msg("Acme Recruiting <no-reply@greenhouse.io>", "Thank you for applying to Acme", [plain("We received your application. SECRET-BODY")]),
  b: msg("HackerRank <support-noreply@hackerrank.com>", "Globex invited you", [html("<p>Please complete the assessment&nbsp;by 12 Dec.</p><style>x{}</style>")]),
  c: msg("Mum <mum@example.org>", "Sunday lunch", [plain("SECRET-BODY")]),
  d: msg("Deals <hello@shop.example>", "Interview tips: 20% off", [plain("SECRET-BODY")]),
  e: msg("LinkedIn <jobs-noreply@linkedin.com>", "Your application was sent", [plain("alert")]),
};

test("dry run by default: posts only pre-filtered mail with the dry-run header and labels it counted", () => {
  const { ctx, calls } = load({ props, mail });
  const s = ctx.run().mail;
  assert.equal(s.mode, "dry");
  assert.deepEqual(calls.fetch.map((f) => f.body.message_id), ["a", "b"]);
  for (const f of calls.fetch) {
    assert.equal(f.url, "https://api.example.invalid/mail/events");
    assert.equal(f.o.headers["X-Wavelength-Token"], TOKEN);
    assert.equal(f.o.headers["X-Wavelength-Dry-Run"], "1");
    assert.equal(f.o.followRedirects, false);
    assert.equal(f.body.date, new Date(1764748800000).toISOString());
  }
  assert.equal(calls.fetch[1].body.text, "Please complete the assessment by 12 Dec.");
  assert.deepEqual(calls.modify.map((m) => m.label), ["id:wavelength/mail-counted", "id:wavelength/mail-counted"]);
  assert.equal(s.skipped, 3);
  assert.equal(s.byRules, 2);
  const q = calls.queries.find((x) => !x.startsWith("from:(jobalerts"));
  assert.match(q, /^newer_than:30d -label:wavelength\/mail-counted -from:jobalerts-noreply@linkedin\.com \{/);
  assert.match(q, /subject:"thank you for applying"/);
  assert.match(q, /from:hackerrank\.com/);
  const logs = calls.logs.join("\n");
  assert.ok(!logs.includes("SECRET") && !logs.includes(TOKEN) && !logs.includes("Sunday"));
});

test("live mode sends without the header and labels wavelength/mail; failures stay unlabelled", () => {
  const { ctx, calls } = load({ props: { ...props, MAIL_MODE: "live" }, mail: { a: mail.a } });
  ctx.run();
  assert.equal(calls.fetch[0].o.headers["X-Wavelength-Dry-Run"], undefined);
  assert.deepEqual(calls.modify, [{ id: "a", label: "id:wavelength/mail" }]);
  assert.match(calls.queries.at(-1), /^newer_than:2d -label:wavelength\/mail /);
  for (const status of [409, 503, 401]) {
    const r = load({ props: { ...props, MAIL_MODE: "live" }, mail: { a: mail.a }, status });
    assert.equal(r.ctx.run().mail.failed, 1);
    assert.equal(r.calls.modify.length, 0);
    assert.ok(!r.calls.logs.join("\n").includes("SECRET"));
  }
});

test("off sends no recruiting mail; a bad mode refuses to run", () => {
  const { ctx, calls } = load({ props: { ...props, MAIL_MODE: "off" }, mail });
  ctx.run();
  assert.equal(calls.fetch.length, 0);
  assert.throws(() => load({ props: { ...props, MAIL_MODE: "yes" }, mail }).ctx.run(), /MAIL_MODE/);
});

test("text is cut to 8000 characters", () => {
  const { ctx, calls } = load({ props, mail: { a: msg("x <careers@acme.com>", "Application received", [plain("y".repeat(9000))]) } });
  ctx.run();
  assert.equal(calls.fetch[0].body.text.length, 8000);
});

test("setup stores the pasted token, sets dry mode, makes one trigger and runs", () => {
  const pasted = source.replace("var SETUP_TOKEN = '';", `var SETUP_TOKEN = '  ${TOKEN} ';`);
  const { ctx, calls, store } = load({ source: pasted, mail: { a: mail.a } });
  ctx.setup();
  assert.equal(store.WAVELENGTH_TOKEN, TOKEN);
  assert.equal(store.MAIL_MODE, "dry");
  assert.match(store.WAVELENGTH_API, /^https:\/\//);
  assert.deepEqual(calls.triggers, ["run/15"]);
  ctx.setup();
  assert.deepEqual(calls.triggers, ["run/15"], "a second setup makes no second trigger");
  assert.equal(calls.fetch.length >= 1, true);
  assert.ok(!calls.logs.join("\n").includes(TOKEN));
  assert.throws(() => load({}).ctx.setup(), /SETUP_TOKEN/);
});
