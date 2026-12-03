# Gmail into Job Radar: LinkedIn alerts and recruiting mail

## Recruiting mail (JR-70)

The same script also reads recruiting mail: application confirmations,
assessment invites (HackerRank, Codility, HireVue and others), interview
invites, offers and rejections. A Gmail search plus a pre-filter on sender
and subject (terms adapted from JustAJobApp/jobseeker-analytics, MIT) pick it
out, so other mail never leaves Gmail. The api runs the same pre-filter again.

Each match is POSTed to `POST /mail/events` as JSON: Gmail message id,
From, Subject, the time Gmail received it, and the plain text cut to 8000
characters. The api keeps only the fields it extracts (label, company, role,
deadline), the message id and one quoted sentence; never the text, and it
never fetches links.

What changes an application without you: only a rules reading of mail
from a known applicant tracking system or assessment platform (Greenhouse,
Lever, Ashby, Workday, HackerRank, Codility and the like) that moves an
existing "applied" application to assessment or interview. Everything else
waits in the Queue as a proposal for you to confirm or dismiss: anything
the model read, mail from a company's own address, mail with no matching
application (confirming creates one), every offer and rejection, and mail
that matches more than one application (you pick which).

The pre-filter matches whole words in the subject and the sender's
address only, never the display name.

If the api could not read a mail yet (its daily model budget was spent, or
the call failed), live mode sends it again on later runs: the api asks for
those message ids at `GET /mail/retry` and keeps nothing of the mail itself.

Script Property `MAIL_MODE`:
- `dry` (the default): the api runs its rules and counts per account
  (received, settled by rules, needs the model, per label) and keeps nothing
  else. Counts show in Connections. Looks back 30 days; each message is
  labelled `wavelength/mail-counted` so it is counted once.
- `live`: sends for real (looks back 2 days) and labels `wavelength/mail`.
- `off`: skips recruiting mail.

### Add a Gmail account (up to 3)

The owner creates the shared script once and puts its copy link into the
web build: see [SETUP.md](SETUP.md).

1. In Job Radar > Connections press "Add a Gmail account" and type that
   account's Gmail address (and a label if you like).
2. Open the "Make a copy" link while signed in to that Gmail account.
3. Open setup: select `setup` and press Run, then Allow. `setup` sets
   `MAIL_MODE` to `dry`, makes the 15-minute trigger and logs one line:
   `Pair code 482193 · script fingerprint VLHJ-LDTB: approve it in Wavelength (Connections) within 15 minutes`.
4. Back in Connections the account says a script wants to connect and shows
   its fingerprint. Only if it matches the one in your log, and you just
   pressed Run, type the code there. Until you do, every call from the
   script is refused. Never type a code a website or a message gave you.

There is no key to copy. Each call sends the script's Google ID token
(`ScriptApp.getIdentityToken()`, as `Authorization: Bearer`). The api checks
Google's signature, the issuer, that it has not expired and that its email is
verified and matches the address you typed in step 1 (on exactly one
profile). The token's `aud` is the OAuth client of that copy's Cloud project,
and every copy has its own. Step 4 binds that `aud` to the account, so only
the copy you approved works, not another script signed in to the same Gmail.
A connected account ignores new requests: to move it to another copy, press
Re-pair in Connections first (it stays open 15 minutes), run setup in the new
copy and approve its code. The fingerprint is the first 8 base32 characters of
sha256 of the `aud`. The code is stored only as a hash, lasts 15 minutes and allows
five wrong tries; a script may ask five times in 15 minutes. Deleting an
account in Connections stops its copy at once and frees the address. An
address added but not connected within a day is free for another profile to
add.

No Cloud project needs linking. The api's `MAIL_SCRIPT_CLIENT_IDS` is an
optional extra allowlist of `aud` values; unset, any copy may ask to pair.

A script set up before keyless setup keeps its `WAVELENGTH_TOKEN` and keeps
working for one release; delete that property to switch it to keyless.


LinkedIn has no API for job alerts, but it emails them. `Code.gs` is a Google
Apps Script that runs in your own Gmail every 15 minutes and forwards those
emails to the Wavelength api, which turns each job card into a job Event
(source `linkedin_alert`).

## What it reads and sends

- Gmail search: `from:(jobalerts-noreply@linkedin.com OR jobs-noreply@linkedin.com) newer_than:2d -label:wavelength/sent`.
  The script checks the sender again before sending, so no other mail leaves
  the mailbox even if the search is edited.
- For each match it POSTs the message's HTML to `POST /jobs/email` with the
  script's Google ID token as `Authorization: Bearer` (or, for a script set
  up before keyless setup, its token in `X-Wavelength-Token`), the From line in
  `X-Wavelength-From`, and when Gmail received the message in
  `X-Wavelength-Date` (ISO 8601). That time is what Job Radar's "Vs LinkedIn"
  lead is measured against.
- On a 2xx it labels the message `wavelength/sent`, so the next run skips it.
  On a 422 (not an alert the api can read) or a server error it leaves the
  message unlabelled; `newer_than:2d` stops retries after two days.
- Scopes, pinned in `appsscript.json`: `gmail.modify` (read the mail, add
  the labels), `script.external_request` (the POSTs) and `script.scriptapp`
  (`setup` makes the trigger) and `calendar` (the Wavelength calendar, used
  only in the writer account), `openid` and `userinfo.email` (the ID token
  and the address in it). Nothing else.
- Calendar writer: once you connect a Google account for the calendar in
  Wavelength (Profile > Connections > Google accounts), the api writes the
  Wavelength calendar itself with `calendar.app.created` (only calendars it
  made) and the script stops writing. The script keeps reading Gmail.

The api keeps no copy of the email: it reads title, company, location and the
LinkedIn job id from the HTML (1 MB cap, no links followed, no images
fetched) and drops the rest. A job already open from a company's own board is
not published again: the board's Event carries the full ad.

## Setup (6 steps)

1. Open <https://script.new> while signed in to the Gmail account that gets the alerts.
2. Project Settings: tick "Show appsscript.json manifest file in editor". In the
   editor, replace `appsscript.json` with the one in this folder.
3. Replace `Code.gs` with the one in this folder. Save.
4. Project Settings > Script Properties: add `WAVELENGTH_TOKEN` (from Job
   Radar > Profile > LinkedIn alerts > Make token) and `WAVELENGTH_API` (the api
   base URL, `https://...`).
5. Select `dryRun` and press Run. Google asks you to authorise the two scopes
   above. The log lists what would be sent: message id, sender, size and the
   number of job links. Nothing is sent or labelled.
6. Triggers (clock icon) > Add Trigger: function `run`, time-driven, minutes
   timer, every 15 minutes.

To pause without removing the trigger, set Script Property `DRY_RUN` to `1`.
To stop, delete the trigger, or press Turn off in Job Radar (the token stops
working at once; the script then logs 401s).

## Updating the script (needed once for `X-Wavelength-Date`)

A script pasted before 2026-12-03 does not send `X-Wavelength-Date`, so every
alert is timed when the api received it rather than when Gmail did. To update
it (the token, properties and trigger stay as they are):

1. Open <https://script.google.com>, signed in to the Gmail account that gets
   the alerts, and open the Wavelength project.
2. Click `Code.gs`, select all of it, and paste the `Code.gs` from this folder
   over it. Press Save.
3. Select `dryRun` and press Run. The log should list the alerts it would send
   and nothing should fail; Google asks for no new permission.
4. Leave the trigger alone: the next 15-minute run uses the new code.
5. Check: after the next LinkedIn alert arrives, Job Radar > Search > More >
   "Vs LinkedIn and Trackr" shows it with LinkedIn's time as Gmail received it.

## Rotating the token

Make token again in Job Radar and paste the new value into `WAVELENGTH_TOKEN`.
The old token stops working as soon as the new one is made.

## Tests

`node --test tools/gmail-linkedin/*.test.mjs` runs `Code.gs` against fake
Gmail, UrlFetchApp, ScriptApp and Script Properties: sender filter, headers,
labelling only on 2xx, the dry runs, the recruiting-mail pre-filter and
setup. A Go test in `services/api/internal/mail` checks the script's filter
lists equal the api's.
