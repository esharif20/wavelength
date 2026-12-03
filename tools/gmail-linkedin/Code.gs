/**
 * Wavelength: Gmail into Job Radar (JR-34 LinkedIn alerts, JR-70 recruiting mail).
 *
 * Runs in your own Gmail on a 15-minute time trigger, one copy per Gmail
 * account. No key to copy: each call carries the script's Google ID token
 * (ScriptApp.getIdentityToken), which names the Gmail account it runs in,
 * and Job Radar matches it to the address you added under Connections.
 *
 * 1. LinkedIn job alerts: mail from LinkedIn's two alert senders is POSTed as
 *    HTML to /jobs/email and labelled wavelength/sent.
 * 2. Recruiting mail (confirmations, assessments, interviews, offers,
 *    rejections): a Gmail search and the same pre-filter the api uses pick
 *    it out, so other mail never leaves Gmail. Each match is POSTed as
 *    sender, subject, date and plain text (cut to 8000 characters) to
 *    /mail/events. The api keeps the fields it extracts, the message id and
 *    one quoted sentence; never the text.
 *    MAIL_MODE "dry" (the default) only counts: the api runs its rules and
 *    tallies per account, keeps nothing else, and the message is labelled
 *    wavelength/mail-counted so it is counted once. "live" sends for real
 *    and labels wavelength/mail. "off" skips recruiting mail.
 *
 * 3. Calendar: in the one account Job Radar marks as the calendar writer,
 *    assessment deadlines and interviews go into a calendar named
 *    "Wavelength" (made on first use), with popup reminders 1 day and 2 hours
 *    before. Each event carries its Wavelength key as a tag, so a retry
 *    updates it instead of adding another. Other accounts write nothing.
 *    Once you connect a Google account for the calendar in Wavelength
 *    (Profile > Connections > Google accounts), Wavelength writes the
 *    calendar itself and no script writes it: GET /mail/calendar answers
 *    writer false. Keep the calendar scope only while you rely on this
 *    script's writer.
 *
 * Scopes (pinned in appsscript.json): gmail.modify (read, add labels),
 * script.external_request (the POSTs), script.scriptapp (setup makes the
 * trigger), calendar (the Wavelength calendar), openid and userinfo.email
 * (the ID token and the address in it).
 *
 * Setup: open setup, press Run, then Allow. That is all.
 *
 * Script Properties (setup writes WAVELENGTH_API and MAIL_MODE):
 *   WAVELENGTH_API    the api base URL
 *   WAVELENGTH_TOKEN  only for a script set up before keyless setup (a token
 *                     from Connections); while it is set, it is sent instead
 *   DRY_RUN           "1" to log the alerts that would be sent and send nothing
 *   MAIL_MODE         dry | live | off (default dry)
 */

var SETUP_TOKEN = '';
var DEFAULT_API = 'https://api.example.invalid';

var SENDERS = ['jobalerts-noreply@linkedin.com', 'jobs-noreply@linkedin.com'];
var LABEL = 'wavelength/sent';
var QUERY = 'from:(jobalerts-noreply@linkedin.com OR jobs-noreply@linkedin.com) newer_than:2d -label:wavelength/sent';
var MAX_PER_RUN = 25;
var MAX_BYTES = 1024 * 1024;

var MAIL_LABEL = 'wavelength/mail';
var MAIL_COUNTED_LABEL = 'wavelength/mail-counted';
var MAIL_MAX_PER_RUN = 40;
var MAIL_MAX_TEXT = 8000;

// The pre-filter terms are adapted from JustAJobApp/jobseeker-analytics
// backend/email_query_filters/applied_email_filter.yaml (MIT licence,
// Copyright (c) JustAJobApp contributors). They must equal the lists in
// services/api/internal/mail/filter.go; a Go test checks this file.
var MAIL_SUBJECT_TERMS = [
  'application has been submitted',
  'application received',
  'application submitted',
  'application to * successfully submitted',
  'application was sent',
  'applied to',
  'confirmation of your application',
  'job application confirmation',
  'received your * application',
  'successfully submitted',
  'thank you for applying',
  'thank you for application to',
  'thank you for your application',
  'thank you for your interest',
  'thanks for applying',
  'thanks for your application',
  'thanks for your interest',
  'your application for',
  'your application to',
  'your job application has been received',
  'your recent job application',
  'next step',
  'interview',
  'assessment',
  'online test',
  'coding challenge',
  'invitation to interview',
  'invitation to complete',
  'recruiting screen',
  'recruitment screen',
  'first round',
  'second round',
  'final round',
  'schedule an interview',
  'schedule your interview',
  'offer of employment',
  'job offer',
  'offer letter',
  'update on your application',
  'application update',
  'application status',
];
var MAIL_SENDER_TERMS = [
  'careers@',
  'recruiting@',
  'recruitment@',
  'talent@',
  'graduates@',
  '@ashbyhq.com',
  'greenhouse.io',
  'greenhouse-mail.io',
  'smartrecruiters.com',
  'myworkday.com',
  '@hire.lever.co',
  '@lever.co',
  'workablemail.com',
  '@workable.com',
  '@docusign.net',
  'hackerrank.com',
  'codesignal.com',
  'codility.com',
  'hirevue.com',
  'pymetrics.ai',
  'pymetrics.com',
  'harver.com',
  'testgorilla.com',
  'mettl.com',
  'oleeo.com',
  'tal.net',
];
var MAIL_EXCLUDE_SUBJECTS = [
  'blog',
  'do you want to finish your application',
  'you have new application updates this week',
  'verify your candidate account',
  'account created',
  'welcome to the',
  '% off',
  'sign in link',
  'matched new opportunities',
  'newsletter',
  'found jobs',
  'jobs for you',
  'job alert',
  'mock interview',
  'mock coding',
  'webinar',
];
var MAIL_EXCLUDE_SENDERS = [
  '@groups.io',
  '@mail.beehiiv.com',
  'info@',
  'support@',
  'hi@',
  'member@',
  'hello@',
  'newsletter@',
  '@substack.com',
  'notifications@github.com',
  'messaging-digest-noreply@linkedin.com',
  'jobalerts-noreply@linkedin.com',
  'jobs-listings@linkedin.com',
  '@interviewing.io',
  'huntr.co',
  'hello@tryexponent.com',
];

/** Open setup, Run, Allow: makes the 15-minute trigger and runs once. */
function setup() {
  var token = String(SETUP_TOKEN || '').trim();
  var props = PropertiesService.getScriptProperties();
  // A token pasted here is the old setup, kept working for one release.
  if (token.length >= 40) props.setProperty('WAVELENGTH_TOKEN', token);
  if (!props.getProperty('WAVELENGTH_API')) props.setProperty('WAVELENGTH_API', DEFAULT_API);
  if (!props.getProperty('MAIL_MODE')) props.setProperty('MAIL_MODE', 'dry');
  var have = ScriptApp.getProjectTriggers().some(function (t) { return t.getHandlerFunction() === 'run'; });
  if (!have) ScriptApp.newTrigger('run').timeBased().everyMinutes(15).create();
  var cfg = config_();
  if (cfg.token.length >= 40) {
    Logger.log('wavelength: set up. Mail mode: %s', cfg.mailMode);
    return run();
  }
  // Keyless: ask Wavelength to connect this copy. The owner types the code
  // below in Connections; until then every call is refused. Only the code
  // is logged, never the sign-in token.
  return pair_(cfg);
}

/** Sends a new pair code with this script's Google sign-in; logs the code. */
function pair_(cfg) {
  checkConfig_(cfg);
  var code = pairCode_();
  var res = UrlFetchApp.fetch(cfg.api + '/email-ingest/pair', {
    method: 'post', contentType: 'application/json', payload: JSON.stringify({ code: code }),
    headers: headers_(cfg), muteHttpExceptions: true, followRedirects: false,
  });
  var st = res.getResponseCode();
  if (st === 429) throw new Error('Too many pair requests: wait 15 minutes, then run setup again');
  if (st === 409) throw new Error('This Gmail account is already connected to a script: press Re-pair in Connections, then run setup again');
  if (st === 401 || st === 403) throw new Error('Wavelength does not know this Gmail address: add it in Connections, then run setup again');
  if (st !== 202) throw new Error('Pairing failed (HTTP ' + st + '): run setup again shortly');
  Logger.log('Pair code %s · script fingerprint %s: approve it in Wavelength (Connections) within 15 minutes', code, fingerprint_());
  return { pair: code };
}

/**
 * Names this copy by the aud of its sign-in token (its Cloud project's OAuth
 * client): the first 8 base32 characters of sha256(aud), as XXXX-XXXX. The
 * api shows the same beside the pending request, so the owner approves only
 * the script they just ran. Logs no part of the token.
 */
function fingerprint_() {
  var part = ScriptApp.getIdentityToken().split('.')[1] || '';
  while (part.length % 4) part += '=';
  var aud = JSON.parse(Utilities.newBlob(Utilities.base64DecodeWebSafe(part)).getDataAsString('UTF-8')).aud;
  if (Array.isArray(aud)) aud = aud[0];
  var bytes = Utilities.computeDigest(Utilities.DigestAlgorithm.SHA_256, String(aud || ''), Utilities.Charset.UTF_8);
  var abc = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567', out = '', bits = 0, n = 0;
  for (var i = 0; i < bytes.length && out.length < 8; i++) {
    n = (n << 8) | (bytes[i] & 255);
    bits += 8;
    while (bits >= 5 && out.length < 8) { bits -= 5; out += abc[(n >> bits) & 31]; }
    n &= (1 << bits) - 1;
  }
  return out.slice(0, 4) + '-' + out.slice(4);
}

/** Six digits from a random UUID (Apps Script has no other secure source). */
function pairCode_() {
  var hex = Utilities.getUuid().replace(/-/g, '').slice(0, 12);
  return String(parseInt(hex, 16) % 1000000 + 1000000).slice(1);
}

/** The trigger's entry point: alerts, recruiting mail, then calendar events. */
function run() {
  var cfg = config_();
  var out = { alerts: sendAlerts_(cfg), mail: sendMail_(cfg) };
  out.calendar = cfg.mailMode === 'off' ? { skipped: true } : syncCalendar_(cfg);
  return out;
}

/** Logs what run() would send, whatever DRY_RUN says. Sends nothing, labels nothing. */
function dryRun() {
  var cfg = config_();
  cfg.dry = true;
  return sendAlerts_(cfg);
}

function config_() {
  var props = PropertiesService.getScriptProperties();
  return {
    token: props.getProperty('WAVELENGTH_TOKEN') || '',
    api: (props.getProperty('WAVELENGTH_API') || '').replace(/\/+$/, ''),
    dry: props.getProperty('DRY_RUN') === '1',
    mailMode: props.getProperty('MAIL_MODE') || 'dry',
  };
}

function checkConfig_(cfg) {
  if (!/^https:\/\//.test(cfg.api)) throw new Error('Set WAVELENGTH_API (https://...) in Script Properties');
  auth_(cfg);
}

/**
 * The headers that say which account is calling: the Google ID token as
 * Bearer, or, for a script set up with a token before keyless setup, that
 * token. Neither is ever logged.
 */
function auth_(cfg) {
  if (cfg.token.length >= 40) return { 'X-Wavelength-Token': cfg.token };
  var id = '';
  try { id = ScriptApp.getIdentityToken() || ''; } catch (e) { id = ''; }
  if (!id) throw new Error('No Google sign-in for this script yet: open setup, press Run, then Allow');
  return { Authorization: 'Bearer ' + id };
}

/** auth_ plus extra headers. */
function headers_(cfg, extra) {
  var h = auth_(cfg);
  for (var k in extra || {}) h[k] = extra[k];
  return h;
}

function sendAlerts_(cfg) {
  checkConfig_(cfg);
  var list = Gmail.Users.Messages.list('me', { q: QUERY, maxResults: MAX_PER_RUN });
  var ids = (list.messages || []).map(function (m) { return m.id; });
  var labelId = cfg.dry ? null : labelId_(LABEL);
  var summary = { seen: ids.length, sent: 0, rejected: 0, failed: 0, skipped: 0 };
  ids.forEach(function (id) {
    var msg = Gmail.Users.Messages.get('me', id, { format: 'full' });
    var from = header_(msg.payload, 'From');
    // Gmail's search already limits the senders; check again so a search
    // edit can never widen what leaves the mailbox.
    if (!senderOk_(from)) { summary.skipped++; return; }
    var html = htmlBody_(msg.payload);
    if (!html || html.length > MAX_BYTES) { summary.skipped++; return; }
    if (cfg.dry) {
      var jobs = html.match(/linkedin\.com\/(?:comm\/)?jobs\/view\/\d+/g) || [];
      Logger.log('DRY RUN would POST %s/jobs/email: message %s from %s, %s bytes, %s job links',
        cfg.api, id, from, html.length, uniq_(jobs).length);
      return;
    }
    var res = UrlFetchApp.fetch(cfg.api + '/jobs/email', {
      method: 'post',
      contentType: 'text/html; charset=utf-8',
      payload: html,
      // When Gmail received the alert: the baseline time Wavelength's lead is
      // measured against.
      headers: headers_(cfg, { 'X-Wavelength-From': from, 'X-Wavelength-Date': receivedAt_(msg) }),
      muteHttpExceptions: true,
      followRedirects: false,
    });
    var code = res.getResponseCode();
    if (code >= 200 && code < 300) {
      Gmail.Users.Messages.modify({ addLabelIds: [labelId] }, 'me', id);
      summary.sent++;
    } else if (code === 422) {
      // Not an alert the api can read: the code says why. Left unlabelled;
      // newer_than:2d stops retries after two days.
      Logger.log('message %s rejected: %s', id, res.getContentText().slice(0, 200));
      summary.rejected++;
    } else {
      Logger.log('message %s failed with HTTP %s; retried next run', id, code);
      summary.failed++;
    }
  });
  Logger.log('wavelength: %s', JSON.stringify(summary));
  return summary;
}

function senderOk_(from) {
  var m = /<([^>]+)>\s*$/.exec(from || '');
  var addr = (m ? m[1] : from || '').trim().toLowerCase();
  return SENDERS.indexOf(addr) >= 0;
}

function receivedAt_(msg) {
  var ms = Number(msg.internalDate);
  if (ms > 0) return new Date(ms).toISOString();
  return header_(msg.payload, 'Date') || '';
}

function header_(payload, name) {
  var hs = (payload && payload.headers) || [];
  for (var i = 0; i < hs.length; i++) {
    if (hs[i].name.toLowerCase() === name.toLowerCase()) return hs[i].value;
  }
  return '';
}

/** The first text/html part, depth first. */
function htmlBody_(part) {
  if (!part) return '';
  if (part.mimeType === 'text/html' && part.body && part.body.data) {
    return Utilities.newBlob(Utilities.base64DecodeWebSafe(part.body.data)).getDataAsString('UTF-8');
  }
  var parts = part.parts || [];
  for (var i = 0; i < parts.length; i++) {
    var h = htmlBody_(parts[i]);
    if (h) return h;
  }
  return '';
}

function labelId_(name) {
  var labels = Gmail.Users.Labels.list('me').labels || [];
  for (var i = 0; i < labels.length; i++) {
    if (labels[i].name === name) return labels[i].id;
  }
  return Gmail.Users.Labels.create({ name: name, labelListVisibility: 'labelShow', messageListVisibility: 'show' }, 'me').id;
}

function uniq_(xs) {
  return xs.filter(function (x, i) { return xs.indexOf(x) === i; });
}

// ---- Recruiting mail (JR-70) ----

/** The Gmail search for recruiting mail; the pre-filter below then decides. */
function mailQuery_(mode) {
  var subj = MAIL_SUBJECT_TERMS.filter(function (t) { return t.indexOf('*') < 0; })
    .map(function (t) { return 'subject:"' + t + '"'; });
  var from = MAIL_SENDER_TERMS.map(function (t) { return 'from:' + t.replace(/^@/, ''); });
  // A dry run looks back 30 days so its counts mean something; the
  // counted label stops a message being counted twice.
  var since = mode === 'dry' ? 'newer_than:30d' : 'newer_than:2d';
  var skip = mode === 'dry' ? '-label:' + MAIL_COUNTED_LABEL : '-label:' + MAIL_LABEL;
  return since + ' ' + skip + ' -from:jobalerts-noreply@linkedin.com {' + subj.concat(from).join(' ') + '}';
}

/**
 * Same test as mail.Prefilter in the api: subject terms match whole words,
 * sender terms match the address only, never the display name.
 */
function mailPrefilter_(from, subject) {
  var addr = address_(from);
  var s = String(subject || '').toLowerCase();
  if (MAIL_EXCLUDE_SUBJECTS.some(function (t) { return termRe_(t).test(s); })) return false;
  if (MAIL_EXCLUDE_SENDERS.some(function (t) { return senderMatch_(addr, t); })) return false;
  if (MAIL_SENDER_TERMS.some(function (t) { return senderMatch_(addr, t); })) return true;
  return MAIL_SUBJECT_TERMS.some(function (t) { return termRe_(t).test(s); });
}

function termRe_(t) {
  var re = t.split('*').map(function (p) { return p.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); }).join('.*?');
  if (/\w/.test(t.charAt(0))) re = '\\b' + re;
  if (/\w/.test(t.charAt(t.length - 1))) re = re + '\\b';
  return new RegExp(re);
}

function address_(from) {
  var m = /<([^>]+)>\s*$/.exec(from || '');
  return (m ? m[1] : String(from || '')).trim().toLowerCase();
}

function senderMatch_(addr, t) {
  var at = addr.lastIndexOf('@');
  if (at < 0) return false;
  var domain = addr.slice(at + 1);
  if (t.charAt(t.length - 1) === '@') return addr.indexOf(t) === 0;
  if (t.charAt(0) === '@') t = t.slice(1);
  else if (t.indexOf('@') >= 0) return addr === t;
  return domain === t || domain.slice(-(t.length + 1)) === '.' + t;
}

function sendMail_(cfg) {
  var mode = cfg.mailMode;
  var summary = { mode: mode, seen: 0, sent: 0, skipped: 0, failed: 0, byRules: 0, needsModel: 0 };
  if (mode === 'off') return summary;
  if (mode !== 'dry' && mode !== 'live') throw new Error('MAIL_MODE must be dry, live or off');
  checkConfig_(cfg);
  var list = Gmail.Users.Messages.list('me', { q: mailQuery_(mode), maxResults: MAIL_MAX_PER_RUN });
  var ids = (list.messages || []).map(function (m) { return m.id; });
  summary.seen = ids.length;
  var labelId = null;
  ids.forEach(function (id) {
    var msg = Gmail.Users.Messages.get('me', id, { format: 'full' });
    var from = header_(msg.payload, 'From');
    var subject = header_(msg.payload, 'Subject');
    // The search is broad on purpose; this is the gate for what leaves Gmail.
    if (!mailPrefilter_(from, subject) || senderOk_(from)) { summary.skipped++; return; }
    var body = {
      message_id: id,
      from: from,
      subject: subject,
      date: receivedAt_(msg),
      text: plainText_(msg.payload).slice(0, MAIL_MAX_TEXT),
    };
    var headers = headers_(cfg);
    if (mode === 'dry') headers['X-Wavelength-Dry-Run'] = '1';
    var res = UrlFetchApp.fetch(cfg.api + '/mail/events', {
      method: 'post',
      contentType: 'application/json',
      payload: JSON.stringify(body),
      headers: headers,
      muteHttpExceptions: true,
      followRedirects: false,
    });
    var code = res.getResponseCode();
    if (code >= 200 && code < 300) {
      if (!labelId) labelId = labelId_(mode === 'dry' ? MAIL_COUNTED_LABEL : MAIL_LABEL);
      Gmail.Users.Messages.modify({ addLabelIds: [labelId] }, 'me', id);
      summary.sent++;
      var out = {};
      try { out = JSON.parse(res.getContentText()); } catch (e) { out = {}; }
      if (out.settled === 'rules') summary.byRules++; else summary.needsModel++;
    } else {
      // Message id and status only: never the subject or text.
      Logger.log('mail %s failed with HTTP %s; retried next run', id, code);
      summary.failed++;
    }
  });
  if (mode === 'live') resendMail_(cfg, summary, ids);
  Logger.log('wavelength mail: %s', JSON.stringify(summary));
  return summary;
}

/**
 * Sends again the mails the api could not read yet (its model budget was
 * spent or the call failed). The api kept nothing of them, so the copy in
 * Gmail is the only source. Already labelled; no label change.
 */
function resendMail_(cfg, summary, done) {
  summary.resent = 0;
  var res = UrlFetchApp.fetch(cfg.api + '/mail/retry', {
    method: 'get', headers: headers_(cfg), muteHttpExceptions: true, followRedirects: false,
  });
  if (res.getResponseCode() !== 200) return;
  var ids = (JSON.parse(res.getContentText()).message_ids || []).filter(function (id) { return done.indexOf(id) < 0; });
  ids.forEach(function (id) {
    var msg;
    // A mail deleted from Gmail since is skipped.
    try { msg = Gmail.Users.Messages.get('me', id, { format: 'full' }); } catch (e) { return; }
    if (!msg) return;
    var from = header_(msg.payload, 'From');
    var subject = header_(msg.payload, 'Subject');
    if (!mailPrefilter_(from, subject)) return;
    var r = UrlFetchApp.fetch(cfg.api + '/mail/events', {
      method: 'post', contentType: 'application/json',
      payload: JSON.stringify({ message_id: id, from: from, subject: subject, date: receivedAt_(msg), text: plainText_(msg.payload).slice(0, MAIL_MAX_TEXT) }),
      headers: headers_(cfg), muteHttpExceptions: true, followRedirects: false,
    });
    if (r.getResponseCode() >= 200 && r.getResponseCode() < 300) summary.resent++;
  });
}

/** The first text/plain part, else the first text/html part with tags removed. */
function plainText_(payload) {
  var t = partOf_(payload, 'text/plain');
  if (t) return t;
  return partOf_(payload, 'text/html')
    .replace(/<(style|script)[^>]*>[\s\S]*?<\/\1>/gi, ' ')
    .replace(/<br\s*\/?>|<\/p>|<\/div>|<\/li>/gi, '\n')
    .replace(/<[^>]+>/g, ' ')
    .replace(/&nbsp;/g, ' ').replace(/&amp;/g, '&').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&#39;|&apos;/g, "'").replace(/&quot;/g, '"')
    .replace(/[ \t]+/g, ' ')
    .replace(/\n\s*\n+/g, '\n')
    .trim();
}

function partOf_(part, mime) {
  if (!part) return '';
  if (part.mimeType === mime && part.body && part.body.data) {
    return Utilities.newBlob(Utilities.base64DecodeWebSafe(part.body.data)).getDataAsString('UTF-8');
  }
  var parts = part.parts || [];
  for (var i = 0; i < parts.length; i++) {
    var h = partOf_(parts[i], mime);
    if (h) return h;
  }
  return '';
}

// ---- Calendar (JR-70) ----

var CALENDAR_NAME = 'Wavelength';
var EVENT_TAG = 'wavelength_key';
var REMINDERS_MIN = [24 * 60, 120];

function syncCalendar_(cfg) {
  checkConfig_(cfg);
  var summary = { writer: false, written: 0, deleted: 0, failed: 0 };
  var res = UrlFetchApp.fetch(cfg.api + '/mail/calendar', {
    method: 'get', headers: headers_(cfg), muteHttpExceptions: true, followRedirects: false,
  });
  if (res.getResponseCode() !== 200) {
    Logger.log('calendar: HTTP %s', res.getResponseCode());
    summary.failed++;
    return summary;
  }
  var view = JSON.parse(res.getContentText());
  summary.writer = !!view.writer;
  if (!view.writer || !(view.events || []).length) return summary;
  var cal = calendar_();
  view.events.forEach(function (e) {
    try {
      var ev = findEvent_(cal, e);
      if (e.action === 'delete') {
        if (ev) ev.deleteEvent();
        ackCalendar_(cfg, { key: e.key, calendar_event_id: e.calendar_event_id || '', version: '', deleted: true });
        summary.deleted++;
        return;
      }
      var start = new Date(e.start), end = new Date(e.end);
      if (ev) {
        ev.setTitle(e.title);
        ev.setTime(start, end);
        ev.setDescription(e.description);
      } else {
        ev = cal.createEvent(e.title, start, end, { description: e.description });
        ev.setTag(EVENT_TAG, e.key);
      }
      ev.removeAllReminders();
      REMINDERS_MIN.forEach(function (m) { ev.addPopupReminder(m); });
      ackCalendar_(cfg, { key: e.key, calendar_event_id: ev.getId(), version: e.version, deleted: false });
      summary.written++;
    } catch (err) {
      // The key and error name only: titles can name the company.
      Logger.log('calendar %s failed: %s', e.key, err && err.name);
      summary.failed++;
    }
  });
  Logger.log('wavelength calendar: %s', JSON.stringify(summary));
  return summary;
}

/** The Wavelength calendar in this account, made on first use. */
function calendar_() {
  var cals = CalendarApp.getCalendarsByName(CALENDAR_NAME);
  return cals.length ? cals[0] : CalendarApp.createCalendar(CALENDAR_NAME);
}

/** The event by the id Wavelength stored, else by its tag near its time. */
function findEvent_(cal, e) {
  if (e.calendar_event_id) {
    var byId = cal.getEventById(e.calendar_event_id);
    if (byId) return byId;
  }
  var from = new Date(new Date(e.start || Date.now()).getTime() - 60 * 24 * 3600 * 1000);
  var to = new Date(new Date(e.end || Date.now()).getTime() + 60 * 24 * 3600 * 1000);
  var found = cal.getEvents(from, to).filter(function (x) { return x.getTag(EVENT_TAG) === e.key; });
  return found.length ? found[0] : null;
}

function ackCalendar_(cfg, body) {
  var res = UrlFetchApp.fetch(cfg.api + '/mail/calendar/ack', {
    method: 'post', contentType: 'application/json', payload: JSON.stringify(body),
    headers: headers_(cfg), muteHttpExceptions: true, followRedirects: false,
  });
  if (res.getResponseCode() !== 204) throw { name: 'ack HTTP ' + res.getResponseCode() };
}
