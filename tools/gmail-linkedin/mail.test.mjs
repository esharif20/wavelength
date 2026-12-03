// Recruiting mail (JR-70) and setup, against fake Gmail, UrlFetchApp,
// ScriptApp and Script Properties. All mail here is synthetic.
// node --test tools/gmail-linkedin/mail.test.mjs
import { createHash } from "node:crypto";
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const source = readFileSync(new URL("./Code.gs", import.meta.url), "utf8");
const TOKEN = "t".repeat(43);
const b64 = (s) => Buffer.from(s).toString("base64url");

function load({ props = {}, mail = {}, status = 200, answer = '{"settled":"rules","label":"applied"}', source: src = source, calendar = { writer: false, events: [] }, events = [], retry = [], idToken = "", pairStatus = 202 } = {}) {
  const calls = { fetch: [], modify: [], logs: [], queries: [], created: [], triggers: [], acks: [], calendars: [], deleted: [], all: [], pairs: [] };
  const mkEvent = (title, start, end, o) => {
    const ev = { id: "cal" + (events.length + 1), title, start, end, description: o?.description, tags: {}, reminders: [] };
    ev.getId = () => ev.id;
    ev.getTag = (k) => ev.tags[k] ?? null;
    ev.setTag = (k, v) => { ev.tags[k] = v; };
    ev.setTitle = (t) => { ev.title = t; };
    ev.setTime = (a, b) => { ev.start = a; ev.end = b; };
    ev.setDescription = (d) => { ev.description = d; };
    ev.removeAllReminders = () => { ev.reminders = []; };
    ev.addPopupReminder = (m) => ev.reminders.push(m);
    ev.deleteEvent = () => { calls.deleted.push(ev.id); events.splice(events.indexOf(ev), 1); };
    events.push(ev);
    return ev;
  };
  const cal = {
    createEvent: mkEvent,
    getEventById: (id) => events.find((e) => e.id === id) ?? null,
    getEvents: () => events.slice(),
  };
  const store = { ...props };
  const ctx = {
    PropertiesService: { getScriptProperties: () => ({ getProperty: (k) => store[k] ?? null, setProperty: (k, v) => { store[k] = v; } }) },
    ScriptApp: {
      getProjectTriggers: () => calls.triggers.map((f) => ({ getHandlerFunction: () => f.split("/")[0] })),
      newTrigger: (f) => ({ timeBased: () => ({ everyMinutes: (n) => ({ create: () => calls.triggers.push(f + "/" + n) }) }) }),
      getIdentityToken: () => idToken,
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
      fetch: (url, o) => {
        calls.all.push({ url, headers: { ...(o.headers || {}) } });
        if (url.endsWith("/mail/calendar")) return { getResponseCode: () => 200, getContentText: () => JSON.stringify(calendar) };
        if (url.endsWith("/mail/retry")) return { getResponseCode: () => 200, getContentText: () => JSON.stringify({ message_ids: retry }) };
        if (url.endsWith("/email-ingest/pair")) { calls.pairs.push(JSON.parse(o.payload)); return { getResponseCode: () => pairStatus, getContentText: () => '{"expires_at":"2026-12-03T10:15:00Z"}' }; }
        if (url.endsWith("/mail/calendar/ack")) { calls.acks.push(JSON.parse(o.payload)); return { getResponseCode: () => 204, getContentText: () => "" }; }
        calls.fetch.push({ url, o, body: JSON.parse(o.payload) });
        return { getResponseCode: () => status, getContentText: () => answer };
      },
    },
    CalendarApp: {
      getCalendarsByName: (n) => calls.calendars.filter((c) => c === n).map(() => cal),
      createCalendar: (n) => { calls.calendars.push(n); return cal; },
    },
    Utilities: {
      base64DecodeWebSafe: (s) => Buffer.from(s, "base64url"),
      getUuid: () => "9f1c2b7e-0d4a-4c3e-8b1f-6a2d5e7c9b10",
      // Apps Script gives signed bytes.
      computeDigest: (_alg, text) => Array.from(createHash("sha256").update(text, "utf8").digest(), (b) => (b > 127 ? b - 256 : b)),
      DigestAlgorithm: { SHA_256: "SHA_256" },
      Charset: { UTF_8: "UTF-8" },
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
});

const upsert = (over = {}) => ({ key: "alice__ev-globex:assessment", application_id: "alice__ev-globex", kind: "assessment", action: "upsert",
  title: "Assessment due: Globex (HackerRank)", start: "2026-12-10T23:29:00Z", end: "2026-12-10T23:59:00Z", description: "d", version: "v1", ...over });

test("the writer account makes one Wavelength calendar, tags events, sets reminders and acks; retries update", () => {
  const events = [];
  const { ctx, calls } = load({ props, calendar: { writer: true, events: [upsert()] }, events });
  const s = ctx.run().calendar;
  assert.equal(s.written, 1);
  assert.deepEqual(calls.calendars, ["Wavelength"]);
  assert.equal(events.length, 1);
  assert.equal(events[0].getTag("wavelength_key"), "alice__ev-globex:assessment");
  assert.deepEqual(events[0].reminders, [1440, 120]);
  assert.deepEqual(calls.acks, [{ key: "alice__ev-globex:assessment", calendar_event_id: "cal1", version: "v1", deleted: false }]);
  // The ack was lost: the next run finds the event by its tag and updates it.
  const again = load({ props, calendar: { writer: true, events: [upsert({ version: "v2", title: "New title" })] }, events });
  again.calls.calendars.push("Wavelength");
  again.ctx.run();
  assert.equal(events.length, 1);
  assert.equal(events[0].title, "New title");
  assert.equal(again.calls.calendars.length, 1, "no second calendar");
  // Delete by stored id.
  const del = load({ props, calendar: { writer: true, events: [{ key: "alice__ev-globex:assessment", action: "delete", calendar_event_id: "cal1" }] }, events });
  del.calls.calendars.push("Wavelength");
  assert.equal(del.ctx.run().calendar.deleted, 1);
  assert.equal(events.length, 0);
  assert.equal(del.calls.acks[0].deleted, true);
});

test("a non-writer account writes nothing to any calendar", () => {
  const events = [];
  const { ctx, calls } = load({ props, calendar: { writer: false, events: [] }, events });
  assert.equal(ctx.run().calendar.writer, false);
  assert.equal(calls.calendars.length, 0);
  assert.equal(events.length, 0);
});

test("pre-filter matches whole words and the address only, like the api", () => {
  const { ctx } = load({ props });
  for (const [from, subject, want] of [
    ["News <news@example.org>", "Weekly roundup", false],
    ["Clinic <a@hospital.net>", "Your appointment", false],
    ["Portal <x@portal.net>", "Update", false],
    ["greenhouse.io <spam@example.org>", "Hello", false],
    ["Events <e@example.org>", "Invitation to our launch party", false],
    ["Shop <deals@shop.example>", "Interview tips: 20% off", false],
    ["Acme <no-reply@greenhouse.io>", "Hello", true],
    ["Acme <x@acme.tal.net>", "Hello", true],
    ["Acme <careers@acme.com>", "Hello", true],
    ["Acme <a@acme.com>", "Final round interview", true],
    ["Acme <a@acme.com>", "Your application to Acme was successfully submitted", true],
  ]) {
    assert.equal(ctx.mailPrefilter_(from, subject), want, `${from} ${subject}`);
  }
});

test("live mode resends the mails the api lists as not read yet", () => {
  const { ctx, calls } = load({ props: { ...props, MAIL_MODE: "live" }, mail: { a: mail.a, b: mail.b }, retry: ["b", "old"] });
  // The search returns a and b; the api asks for b (sent this run) and old.
  const all = { ...mail, old: msg("Acme <careers@acme.com>", "Application received", [plain("x")]) };
  const r = load({ props: { ...props, MAIL_MODE: "live" }, mail: { a: mail.a }, retry: ["old"] });
  r.ctx.Gmail.Users.Messages.get = (_me, id) => all[id];
  const s = r.ctx.run().mail;
  assert.equal(s.resent, 1);
  assert.deepEqual(r.calls.fetch.map((f) => f.body.message_id), ["a", "old"]);
  assert.equal(r.calls.fetch[1].o.headers["X-Wavelength-Dry-Run"], undefined);
  ctx.run();
  assert.deepEqual(calls.fetch.map((f) => f.body.message_id).sort(), ["a", "b"], "b is not sent twice in one run");
});

// Option A, keyless: the script proves which Gmail account it runs in with
// its Google ID token; there is no token to paste.
// An ID token whose aud the api fingerprints as VLHJ-LDTB (api test TestPendingPairingShowsTheScriptFingerprint).
const ID = "eyJhbGciOiJSUzI1NiJ9.eyJlbWFpbCI6Im93bmVyQGdtYWlsLmNvbSIsImF1ZCI6ImNvcHktYS5hcHBzLmdvb2dsZXVzZXJjb250ZW50LmNvbSJ9.c2ln";
const keyless = { WAVELENGTH_API: "https://api.example.invalid", MAIL_MODE: "live" };

test("keyless: every call sends the Google ID token as Bearer and no token header", () => {
  const { ctx, calls } = load({ props: keyless, mail: { a: mail.a }, idToken: ID, calendar: { writer: true, events: [upsert()] }, events: [] });
  ctx.run();
  const urls = calls.all.map((c) => c.url.replace("https://api.example.invalid", ""));
  for (const want of ["/mail/events", "/mail/retry", "/mail/calendar", "/mail/calendar/ack"]) assert.ok(urls.includes(want), want);
  for (const c of calls.all) {
    assert.equal(c.headers.Authorization, "Bearer " + ID, c.url);
    assert.equal(c.headers["X-Wavelength-Token"], undefined, c.url);
  }
  assert.ok(!calls.logs.join("\n").includes(ID), "the ID token is never logged");
});

test("keyless setup asks to pair: logs only a 6-digit code and sends it with the ID token", () => {
  const { ctx, calls, store } = load({ props: {}, mail: { a: mail.a }, idToken: ID });
  ctx.setup();
  assert.equal(store.WAVELENGTH_TOKEN, undefined);
  assert.equal(store.MAIL_MODE, "dry");
  assert.deepEqual(calls.triggers, ["run/15"]);
  assert.equal(calls.pairs.length, 1);
  const code = calls.pairs[0].code;
  assert.match(code, /^[0-9]{6}$/);
  // The fingerprint lets the owner tell this script's request from a phish.
  assert.deepEqual(calls.logs, ["Pair code " + code + " · script fingerprint VLHJ-LDTB: approve it in Wavelength (Connections) within 15 minutes"]);
  // Only the pair request: nothing is read or sent before the owner approves.
  assert.equal(calls.all.length, 1);
  assert.match(calls.all[0].url, /\/email-ingest\/pair$/);
  assert.equal(calls.all[0].headers.Authorization, "Bearer " + ID);
  assert.equal(calls.all[0].headers["X-Wavelength-Token"], undefined);
  assert.equal(calls.queries.length, 0);
});

test("pair refused: setup says to add the address in Connections first", () => {
  assert.throws(() => load({ props: {}, idToken: ID, pairStatus: 401 }).ctx.setup(), /Connections/);
  assert.throws(() => load({ props: {}, idToken: ID, pairStatus: 429 }).ctx.setup(), /15 minutes/);
  assert.throws(() => load({ props: {}, idToken: ID, pairStatus: 409 }).ctx.setup(), /Re-pair/);
});

test("a token setup still runs at once and does not pair", () => {
  const { ctx, calls } = load({ props: { ...props }, mail: { a: mail.a }, idToken: ID });
  ctx.setup();
  assert.equal(calls.pairs.length, 0);
  assert.ok(calls.all.length > 0);
});

test("a script set up with a token keeps sending it (fallback for one release)", () => {
  const { ctx, calls } = load({ props: { ...props, MAIL_MODE: "live" }, mail: { a: mail.a }, idToken: ID });
  ctx.run();
  for (const c of calls.all) {
    assert.equal(c.headers["X-Wavelength-Token"], TOKEN, c.url);
    assert.equal(c.headers.Authorization, undefined, c.url);
  }
});

test("no token and no identity token: an error that says what to allow", () => {
  assert.throws(() => load({ props: keyless, mail: { a: mail.a } }).ctx.run(), /Allow/);
});
