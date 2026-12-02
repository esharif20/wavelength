#!/usr/bin/env bash
# Build the web app against the deployed api/briefing and deploy Firebase
# Hosting plus Firestore rules and indexes.
#   PROJECT_ID=... VITE_FIREBASE_API_KEY=... bash deploy/web.sh [channel]
# With a channel name (e.g. pr-12), deploys a 7-day preview channel
# instead of the live site and leaves rules alone.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh
: "${VITE_FIREBASE_API_KEY:?set VITE_FIREBASE_API_KEY (printed by deploy/bootstrap.sh)}"

api="$(url api)"
briefing="$(url briefing)"
log "build web (api ${api:-not deployed}, briefing ${briefing:-not deployed})"
(
  cd web
  [ -d node_modules ] || npm ci
  VITE_API_URL="$api" \
  VITE_BRIEFING_WS="${briefing:+wss://${briefing#https://}/ws}" \
  VITE_AUTH_MODE=firebase \
  VITE_GOOGLE_CLOUD_PROJECT="$PROJECT_ID" \
  VITE_FIREBASE_API_KEY="$VITE_FIREBASE_API_KEY" \
  VITE_FIREBASE_AUTH_DOMAIN="${PROJECT_ID}.firebaseapp.com" \
    npm run build
)

# firebase.json names no site, so it stays project-independent; deploy
# from a copy that sets the site. It sits next to firebase.json so the
# relative paths in it still resolve.
cfg=".firebase-deploy.json"
trap 'rm -f "$cfg"' EXIT
python3 -c 'import json,sys; c=json.load(open("firebase.json")); c["hosting"]["site"]=sys.argv[1]; json.dump(c,open(sys.argv[2],"w"),indent=2)' \
  "$HOSTING_SITE" "$cfg"

if [ -n "${1:-}" ]; then
  log "deploy preview channel $1 on ${HOSTING_SITE}"
  firebase hosting:channel:deploy "$1" --expires 7d --project "$PROJECT_ID" --config "$cfg" --json
else
  log "deploy hosting (${HOSTING_SITE}) + firestore rules/indexes"
  firebase deploy --only hosting,firestore:rules,firestore:indexes --project "$PROJECT_ID" --config "$cfg" --non-interactive
fi
