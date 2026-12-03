# Owner setup: the shared Gmail script

Do this once. It makes one Apps Script project that everyone copies from
the "Open setup" link in Job Radar > Connections > Gmail accounts. Users
never see these steps; they follow the ones in [README.md](README.md).

The shared project holds no secret. Keyless setup signs each copy in as its
own Gmail account, and the owner approves each copy in Connections by its
pair code and fingerprint, so a copy cannot act for anyone else.

## 1. Create the project

1. Sign in to the Google account that will own the shared script (not one
   whose mail it should read; any copy reads only its runner's mail).
2. Open <https://script.google.com> and press New project. Rename it
   "Wavelength Gmail" (the name each copy starts with).
3. Project Settings (the gear) > tick "Show appsscript.json manifest file
   in editor".

## 2. Paste the repo files

1. Editor > `Code.gs`: replace everything with the contents of
   [`Code.gs`](Code.gs) from this folder at the commit you deploy.
2. Editor > `appsscript.json`: replace everything with
   [`appsscript.json`](appsscript.json). It turns on the Gmail advanced
   service and lists the scopes, including `openid` and `userinfo.email`
   for the sign-in token.
3. Near the top of `Code.gs`, set `DEFAULT_API` to the api's https URL
   (Cloud Run: `gcloud run services describe api --region <region>
   --format='value(status.url)'`). Leave `SETUP_TOKEN` empty: keyless
   copies need no token.
4. Save (Ctrl/Cmd+S).

Do not press Run here unless you want this account connected too.

## 3. Share and get the copy link

1. Share (top right) > General access: "Anyone with the link", role
   Viewer. Viewers can copy the project; they cannot edit yours.
2. Copy link. It ends in `/edit` (`https://script.google.com/d/<ID>/edit`
   or `.../home/projects/<ID>/edit`). Replace `/edit` and anything after it
   with `/copy`.
3. Check it: open the `/copy` link in a private window signed in to
   another Google account. It must offer to make a copy. If it does not,
   use the `/edit` link instead; users then press Overview (the "i") >
   Make a copy.

## 4. Point Job Radar at it

Build the web app with the link:

    VITE_GMAIL_SCRIPT_URL='https://script.google.com/d/<ID>/copy' PROJECT_ID=... bash deploy/web.sh

Only an `https://script.google.com/...` link is used; anything else, or
unset, makes "Open setup" open this page's folder steps instead.

## Updating the script

Copies do not follow the shared project. After changing `Code.gs` or
`appsscript.json`, paste them into the shared project as in step 2 so new
copies get them, and tell existing users to paste the new `Code.gs` into
their copy (their Script Properties, trigger and pairing stay). A change to
`oauthScopes` asks each user to Allow again on the next Run.

## The api side

No api setting is needed for keyless copies. `MAIL_SCRIPT_CLIENT_IDS` is an
optional allowlist of the copies' OAuth client ids; leave it unset unless
you want to refuse every copy you have not listed.
