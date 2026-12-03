#!/usr/bin/env bash
# Local end-to-end smoke (GH-25):
#   make e2e            # or: bash deploy/local/e2e.sh [--keep]
# Brings up the compose stack with every service that has a Dockerfile,
# loads a fixture index, publishes 3 Events, checks Matches (and Deliveries
# when the api is up), then stops matcher-1 and checks that no match is
# lost. With matcher-1 back, the jobs phase uploads a CV (stub tailor) and
# checks that a job Event becomes a profile Delivery, a senior one is
# removed by the seniority rule, and /activity and /search agree. Tears
# the stack down afterwards unless --keep is given.
set -euo pipefail
cd "$(dirname "$0")/../.."
keep=false
[ "${1:-}" = "--keep" ] && keep=true

dc() { docker compose -p wavelength-e2e -f docker-compose.yml -f deploy/local/e2e.compose.yml "$@"; }

# A service is available when its Dockerfile exists (the embedder builds
# from its own directory).
services=()
missing=()
for s in embedder router matcher api ingest; do
  if [ -f "services/$s/Dockerfile" ]; then
    case "$s" in
      matcher) services+=(matcher-0 matcher-1 matcher-2) ;;
      *) services+=("$s") ;;
    esac
  else
    missing+=("$s")
  fi
done
echo "e2e: services: ${services[*]}"
echo "e2e: missing (no Dockerfile on this branch): ${missing[*]+${missing[*]}}"
# The api cannot create subscriptions without the embedder.
if [[ " ${services[*]} " == *" api "* && " ${services[*]} " != *" embedder "* ]]; then
  echo "e2e: api is present without the embedder; leaving the api out" >&2
  services=("${services[@]/api/}")
fi

cleanup() {
  status=$?
  if [ $status -ne 0 ]; then
    echo "e2e: logs of the services under test (last 30 lines each):"
    dc logs --no-color --tail 30 "${services[@]}" 2>/dev/null || true
  fi
  if $keep; then
    echo "e2e: stack kept; stop it with: docker compose -p wavelength-e2e down -v"
  else
    dc --profile e2e down -v --remove-orphans >/dev/null 2>&1 || true
  fi
  exit $status
}
trap cleanup EXIT

dc down -v --remove-orphans >/dev/null 2>&1 || true
extra=()
[[ " ${services[*]} " == *" api "* ]] && extra=(tailor-stub)
dc up -d --build pubsub firestore gcs pubsub-init "${services[@]}" "${extra[@]+${extra[@]}}"
up="${services[*]}"
dc run --rm -e SERVICES="$up" e2e setup

echo "e2e: stopping matcher-1"
dc stop matcher-1 >/dev/null
dc run --rm -e SERVICES="$up" e2e killed
dc start matcher-1 >/dev/null
dc run --rm -e SERVICES="$up" e2e jobs
echo "e2e: PASS"
