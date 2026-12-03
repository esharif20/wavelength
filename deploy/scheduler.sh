#!/usr/bin/env bash
# Create or update the Cloud Scheduler jobs, each POSTing with an OIDC token:
#   ingest-tick:    ingest /tick every 15 min, as wl-scheduler (the Job Radar poll)
#   profile-expire: api /admin/expire daily, as the push identity
#   jobs-pack:      jobs-packer /admin/pack-jobs every 15 min, as wl-scheduler
#   push-tick:      api /admin/push-tick every 10 min, as the push identity
#   PROJECT_ID=... bash deploy/scheduler.sh
# Run after deploy/services.sh: the targets are the deployed URLs.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

g() { gcloud --project "$PROJECT_ID" --quiet "$@"; }

job() { # name, then the remaining gcloud scheduler args
  local name="$1"; shift
  local args=(--location "$REGION" --time-zone "Etc/UTC" --http-method POST "$@")
  if g scheduler jobs describe "$name" --location "$REGION" >/dev/null 2>&1; then
    g scheduler jobs update http "$name" "${args[@]}" >/dev/null
  else
    g scheduler jobs create http "$name" "${args[@]}" >/dev/null
  fi
}

ingest="$(url ingest)"
if [ -z "$ingest" ]; then
  echo "skip ingest-tick: ingest is not deployed" >&2
else
  g run services add-iam-policy-binding ingest --region "$REGION" \
    --member "serviceAccount:$(sa scheduler)" --role roles/run.invoker >/dev/null
  # ingest answers 409 when a tick is still running; no retries, because
  # the next tick 15 min later picks up whatever was due. The attempt
  # deadline matches ingest's 15 min request timeout. POST /check-now on
  # the api runs this same job.
  log "scheduler ingest-tick -> ${ingest}/tick"
  job ingest-tick --schedule "*/15 * * * *" --uri "${ingest}/tick" \
    --oidc-service-account-email "$(sa scheduler)" --oidc-token-audience "$ingest" \
    --attempt-deadline 900s --max-retry-attempts 0
fi

# Packs each day's job vectors into one object 10 min into each tick slot,
# so a cold /search reads one object per day, not one per job. It runs on
# the private jobs-packer service, not the api (one instance, owner
# traffic). Packing is an idempotent rewrite, so a retry is harmless.
packer="$(url jobs-packer)"
if [ -z "$packer" ]; then
  echo "skip jobs-pack: jobs-packer is not deployed" >&2
else
  g run services add-iam-policy-binding jobs-packer --region "$REGION" \
    --member "serviceAccount:$(sa scheduler)" --role roles/run.invoker >/dev/null
  log "scheduler jobs-pack -> ${packer}/admin/pack-jobs"
  job jobs-pack --schedule "10,25,40,55 * * * *" --uri "${packer}/admin/pack-jobs" \
    --oidc-service-account-email "$(sa scheduler)" --oidc-token-audience "$packer" \
    --attempt-deadline 300s --max-retry-attempts 1
fi

api="$(url api)"
if [ -z "$api" ]; then
  echo "skip profile-expire: api is not deployed" >&2
else
  # The api is public, so it checks the token itself: /admin/expire takes
  # a token for PUSH_AUDIENCE signed as PUSH_SA, the same check as the
  # Pub/Sub pushes. Retries are safe: expiring twice deletes nothing more.
  log "scheduler profile-expire -> ${api}/admin/expire"
  job profile-expire --schedule "30 3 * * *" --uri "${api}/admin/expire" \
    --oidc-service-account-email "$PUSH_SA" --oidc-token-audience "$API_PUSH_AUDIENCE" \
    --attempt-deadline 300s --max-retry-attempts 3
  # Recalibrates every job subscription's bar to its k-th best job of the
  # month (core.Recalibrate). After the 03:30 expiry; retries are safe
  # (an unchanged bar is not rewritten). The cold scan takes ~2 min.
  log "scheduler calibrate -> ${api}/admin/calibrate"
  job calibrate --schedule "45 3 * * *" --uri "${api}/admin/calibrate" \
    --oidc-service-account-email "$PUSH_SA" --oidc-token-audience "$API_PUSH_AUDIENCE" \
    --attempt-deadline 600s --max-retry-attempts 2
  # Sends due push notifications (JR-32a). A missed tick is picked up by
  # the next, so no retries.
  log "scheduler push-tick -> ${api}/admin/push-tick"
  job push-tick --schedule "*/10 * * * *" --uri "${api}/admin/push-tick" \
    --oidc-service-account-email "$PUSH_SA" --oidc-token-audience "$API_PUSH_AUDIENCE" \
    --attempt-deadline 120s --max-retry-attempts 0
fi
