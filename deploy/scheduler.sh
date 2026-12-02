#!/usr/bin/env bash
# Create or update the Cloud Scheduler job that runs the Job Radar poll:
# POST ingest /tick every 15 min with an OIDC token from wl-scheduler.
#   PROJECT_ID=... bash deploy/scheduler.sh
# Run after deploy/services.sh: the target is the deployed ingest URL.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

g() { gcloud --project "$PROJECT_ID" --quiet "$@"; }

base="$(url ingest)"
if [ -z "$base" ]; then
  echo "skip ingest-tick: ingest is not deployed" >&2
  exit 0
fi
g run services add-iam-policy-binding ingest --region "$REGION" \
  --member "serviceAccount:$(sa scheduler)" --role roles/run.invoker >/dev/null

# ingest answers 409 when a tick is still running; no retries, because the
# next tick 15 min later picks up whatever was due. The attempt deadline
# matches ingest's 15 min request timeout.
args=(--location "$REGION" --schedule "*/15 * * * *" --time-zone "Etc/UTC"
  --uri "${base}/tick" --http-method POST
  --oidc-service-account-email "$(sa scheduler)" --oidc-token-audience "$base"
  --attempt-deadline 900s --max-retry-attempts 0)
log "scheduler ingest-tick -> ${base}/tick"
if g scheduler jobs describe ingest-tick --location "$REGION" >/dev/null 2>&1; then
  g scheduler jobs update http ingest-tick "${args[@]}" >/dev/null
else
  g scheduler jobs create http ingest-tick "${args[@]}" >/dev/null
fi
