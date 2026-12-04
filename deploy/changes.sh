#!/usr/bin/env bash
# Decide what a push needs to rebuild and redeploy. Prints GitHub Actions
# outputs (key=value lines):
#   images   JSON list of images to build, e.g. ["router","matcher"]
#   services space-separated Cloud Run services to deploy
#   web      true if hosting or Firestore rules/indexes must deploy
#   assets   true if bucket assets (snapshot/, concepts/) changed
#   deploy/changes.sh <before-sha> <after-sha> [forced images...]
# An unknown base (first push, force push, manual run) rebuilds everything.
set -euo pipefail
cd "$(dirname "$0")/.."
before="${1:-}" after="${2:-HEAD}"; shift 2 || true
ALL_IMAGES="router matcher api ingest embedder briefing latex tailor"

if [ $# -gt 0 ] && [ -n "$*" ]; then
  files=""; images="$*"; everything=false
elif [ -z "$before" ] || [ "$before" = 0000000000000000000000000000000000000000 ] ||
  ! git cat-file -e "${before}^{commit}" 2>/dev/null; then
  files=""; images="$ALL_IMAGES"; everything=true
else
  files="$(git diff --name-only "$before" "$after")"; images=""; everything=false
fi

add() { case " $images " in *" $1 "*) ;; *) images="${images:+$images }$1" ;; esac; }
redeploy_all=false
while IFS= read -r f; do
  case "$f" in
    gen/* | go.work | go.work.sum) for s in router matcher api ingest; do add "$s"; done ;;
    libs/go/*) for s in api ingest; do add "$s"; done ;;
    services/*/*) add "$(cut -d/ -f2 <<<"$f")" ;;
    deploy/services.sh | deploy/config.sh) redeploy_all=true ;;
  esac
done <<<"$files"

# Only images whose Dockerfile exists can be built.
built=""
for s in $images; do [ -f "services/$s/Dockerfile" ] && built="${built:+$built }$s"; done

services=""
# Every service that runs an image is redeployed with it. jobs-packer runs
# the api image (ROLE=packer) and embedder-live the embedder's; without
# them here a rebuilt image never reached those services (jobs-packer ran
# a 2026-12-03 12:54 image all night, so company facts were never fetched).
expand() {
  case "$1" in
    matcher) echo "matcher-0 matcher-1 matcher-2" ;;
    api) echo "api jobs-packer" ;;
    embedder) echo "embedder embedder-live" ;;
    *) echo "$1" ;;
  esac
}
if $redeploy_all || $everything; then
  for s in $ALL_IMAGES; do services="${services:+$services }$(expand "$s")"; done
else
  for s in $built; do services="${services:+$services }$(expand "$s")"; done
fi

web=$everything; assets=$everything
grep -qE '^(web/|firebase\.json|firestore\.(rules|indexes\.json)|deploy/web\.sh)' <<<"$files" && web=true
# api or briefing URLs are baked into the web build.
case " $services " in *" api "* | *" briefing "*) web=true ;; esac
grep -qE '^(snapshot/|concepts/|deploy/assets\.sh)' <<<"$files" && assets=true

json="[$(for s in $built; do printf '"%s",' "$s"; done | sed 's/,$//')]"
echo "images=${json}"
echo "services=${services}"
echo "web=${web}"
echo "assets=${assets}"
