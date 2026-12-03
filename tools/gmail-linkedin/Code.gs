/**
 * Wavelength: LinkedIn job alert emails into Job Radar (JR-34).
 *
 * Runs in your own Gmail on a 15-minute time trigger. It reads ONLY mail from
 * LinkedIn's two job alert senders, POSTs each message's HTML to the
 * Wavelength api with your email-ingest token, and labels the message
 * wavelength/sent once the api accepts it. No other mail is read.
 *
 * Scopes (pinned in appsscript.json): gmail.modify (read the alerts, add the
 * label) and script.external_request (the POST). The token lives in Script
 * Properties, never in this file.
 *
 * Script Properties:
 *   WAVELENGTH_TOKEN  the token from Profile > LinkedIn alerts
 *   WAVELENGTH_API    the api base URL, e.g. https://api.example.run.app
 *   DRY_RUN           "1" to log what would be sent and send nothing
 */

var SENDERS = ['jobalerts-noreply@linkedin.com', 'jobs-noreply@linkedin.com'];
var LABEL = 'wavelength/sent';
var QUERY = 'from:(jobalerts-noreply@linkedin.com OR jobs-noreply@linkedin.com) newer_than:2d -label:wavelength/sent';
var MAX_PER_RUN = 25;
var MAX_BYTES = 1024 * 1024;

/** The trigger's entry point. */
function run() {
  var props = PropertiesService.getScriptProperties();
  var dry = props.getProperty('DRY_RUN') === '1';
  return sendAlerts_({
    token: props.getProperty('WAVELENGTH_TOKEN') || '',
    api: (props.getProperty('WAVELENGTH_API') || '').replace(/\/+$/, ''),
    dry: dry,
  });
}

/** Logs what run() would send, whatever DRY_RUN says. Sends nothing, labels nothing. */
function dryRun() {
  var props = PropertiesService.getScriptProperties();
  return sendAlerts_({
    token: props.getProperty('WAVELENGTH_TOKEN') || '',
    api: (props.getProperty('WAVELENGTH_API') || '').replace(/\/+$/, ''),
    dry: true,
  });
}

function sendAlerts_(cfg) {
  if (!/^https:\/\//.test(cfg.api)) throw new Error('Set WAVELENGTH_API (https://...) in Script Properties');
  if (cfg.token.length < 40) throw new Error('Set WAVELENGTH_TOKEN in Script Properties (Profile > LinkedIn alerts > Make token)');
  var list = Gmail.Users.Messages.list('me', { q: QUERY, maxResults: MAX_PER_RUN });
  var ids = (list.messages || []).map(function (m) { return m.id; });
  var labelId = cfg.dry ? null : labelId_();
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
      headers: { 'X-Wavelength-Token': cfg.token, 'X-Wavelength-From': from, 'X-Wavelength-Date': receivedAt_(msg) },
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

function labelId_() {
  var labels = Gmail.Users.Labels.list('me').labels || [];
  for (var i = 0; i < labels.length; i++) {
    if (labels[i].name === LABEL) return labels[i].id;
  }
  return Gmail.Users.Labels.create({ name: LABEL, labelListVisibility: 'labelShow', messageListVisibility: 'show' }, 'me').id;
}

function uniq_(xs) {
  return xs.filter(function (x, i) { return xs.indexOf(x) === i; });
}
