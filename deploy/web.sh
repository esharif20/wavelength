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

if [ -n "${1:-}" ]; then
  log "deploy preview channel $1"
  firebase hosting:channel:deploy "$1" --expires 7d --project "$PROJECT_ID" --json
else
  log "deploy hosting + firestore rules/indexes"
  firebase deploy --only hosting,firestore:rules,firestore:indexes --project "$PROJECT_ID" --non-interactive
fi
