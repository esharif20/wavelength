#!/usr/bin/env bash
# Build the web app against the deployed api/briefing and deploy Firebase
# Hosting plus Firestore rules and indexes.
#   PROJECT_ID=... [VITE_FIREBASE_VAPID_KEY=...] [VITE_GMAIL_SCRIPT_URL=...] bash deploy/web.sh [channel]
#   VITE_GMAIL_SCRIPT_URL: the shared Gmail script's copy link (tools/gmail-linkedin/SETUP.md).
# With a channel name (e.g. pr-12), deploys a 7-day preview channel
# instead of the live site and leaves rules alone.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

# The web app's Firebase config is public by design (it ships in the
# bundle); read it from the project's wavelength-web app unless given.
# The Web Push VAPID key is made in the console (Cloud Messaging > Web
# Push certificates) and has no API; without it push stays switched off.
sdk="$(firebase apps:list WEB --project "$PROJECT_ID" --json | python3 -c \
  'import json,sys; a=[x for x in json.load(sys.stdin).get("result",[]) if x.get("displayName")=="wavelength-web"]; print(a[0]["appId"] if a else "")')"
cfgval() {
  firebase apps:sdkconfig WEB "$sdk" --project "$PROJECT_ID" --json |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["result"]["sdkConfig"].get(sys.argv[1],""))' "$1"
}
: "${VITE_FIREBASE_API_KEY:=$(cfgval apiKey)}"
: "${VITE_FIREBASE_MESSAGING_SENDER_ID:=$(cfgval messagingSenderId)}"
: "${VITE_FIREBASE_APP_ID:=$(cfgval appId)}"
: "${VITE_FIREBASE_API_KEY:?no Firebase web app: run deploy/bootstrap.sh}"
[ -n "${VITE_FIREBASE_VAPID_KEY:-}" ] || echo "no VITE_FIREBASE_VAPID_KEY: web push stays off" >&2

api="$(url api)"
briefing="$(url briefing)"
log "build web (api ${api:-not deployed}, briefing ${briefing:-not deployed})"
(
  cd web
  [ -d node_modules ] || npm ci
  VITE_API_URL="$api" \
  VITE_BRIEFING_WS="${briefing:+wss://${briefing#https://}/ws}" \
  VITE_AUTH_MODE=firebase \
  VITE_GMAIL_SCRIPT_URL="${VITE_GMAIL_SCRIPT_URL:-}" \
  VITE_GOOGLE_CLOUD_PROJECT="$PROJECT_ID" \
  VITE_FIREBASE_API_KEY="$VITE_FIREBASE_API_KEY" \
  VITE_FIREBASE_AUTH_DOMAIN="${PROJECT_ID}.firebaseapp.com" \
  VITE_FIREBASE_MESSAGING_SENDER_ID="$VITE_FIREBASE_MESSAGING_SENDER_ID" \
  VITE_FIREBASE_APP_ID="$VITE_FIREBASE_APP_ID" \
  VITE_FIREBASE_VAPID_KEY="${VITE_FIREBASE_VAPID_KEY:-}" \
    npm run build
)

# firebase.json names no site, so it stays project-independent; deploy
# from a copy that sets the site. It sits next to firebase.json so the
# relative paths in it still resolve.
cfg=".firebase-deploy.json"
# firebase deploy leaves a hosting upload cache in .firebase/; it is not
# tracked and would show up as a stray change in the checkout.
trap 'rm -f "$cfg"; rm -rf .firebase' EXIT
python3 -c 'import json,sys; c=json.load(open("firebase.json")); c["hosting"]["site"]=sys.argv[1]; json.dump(c,open(sys.argv[2],"w"),indent=2)' \
  "$HOSTING_SITE" "$cfg"

if [ -n "${1:-}" ]; then
  log "deploy preview channel $1 on ${HOSTING_SITE}"
  firebase hosting:channel:deploy "$1" --expires 7d --project "$PROJECT_ID" --config "$cfg" --json
else
  log "deploy hosting (${HOSTING_SITE}) + firestore rules/indexes"
  firebase deploy --only hosting,firestore:rules,firestore:indexes --project "$PROJECT_ID" --config "$cfg" --non-interactive
fi
