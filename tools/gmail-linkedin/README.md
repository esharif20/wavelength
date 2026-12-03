# LinkedIn job alerts into Job Radar

LinkedIn has no API for job alerts, but it emails them. `Code.gs` is a Google
Apps Script that runs in your own Gmail every 15 minutes and forwards those
emails to the Wavelength api, which turns each job card into a job Event
(source `linkedin_alert`).

## What it reads and sends

- Gmail search: `from:(jobalerts-noreply@linkedin.com OR jobs-noreply@linkedin.com) newer_than:2d -label:wavelength/sent`.
  The script checks the sender again before sending, so no other mail leaves
  the mailbox even if the search is edited.
- For each match it POSTs the message's HTML to `POST /jobs/email` with your
  email-ingest token in the `X-Wavelength-Token` header, the From line in
  `X-Wavelength-From`, and when Gmail received the message in
  `X-Wavelength-Date` (ISO 8601). That time is what Job Radar's "Vs LinkedIn"
  lead is measured against.
- On a 2xx it labels the message `wavelength/sent`, so the next run skips it.
  On a 422 (not an alert the api can read) or a server error it leaves the
  message unlabelled; `newer_than:2d` stops retries after two days.
- Scopes, pinned in `appsscript.json`: `gmail.modify` (read the alerts, add
  the label) and `script.external_request` (the POST). Nothing else.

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

`node --test tools/gmail-linkedin/code.test.mjs` runs `Code.gs` against fake
Gmail, UrlFetchApp and Script Properties: sender filter, headers, labelling
only on 2xx, and the dry run.
