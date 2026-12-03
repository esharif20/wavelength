#!/usr/bin/env bash
# Create or update the push subscriptions, matching
# deploy/local/pubsub-init.sh but with OIDC-authenticated push.
#   PROJECT_ID=... bash deploy/pubsub.sh
# Run after deploy/services.sh: endpoints are the deployed service URLs.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

g() { gcloud --project "$PROJECT_ID" --quiet "$@"; }
PROJECT_NUMBER="$(g projects describe "$PROJECT_ID" --format 'value(projectNumber)')"
PUBSUB_AGENT="service-${PROJECT_NUMBER}@gcp-sa-pubsub.iam.gserviceaccount.com"

# A subscription named in deploy/paused-subs.txt (one per line, # comments)
# is left exactly as it is, so an incident pause (push endpoint cleared)
# survives CI deploys. On 2026-12-03 a CI run re-enabled embedder-push
# mid-incident. Remove the line to resume; the next run restores the push.
PAUSED_SUBS="${PAUSED_SUBS:-deploy/paused-subs.txt}"
paused() { [ -f "$PAUSED_SUBS" ] && sed 's/#.*//' "$PAUSED_SUBS" | tr -s ' \t' '\n' | grep -qxF "$1"; }

push() { # name topic service path audience [dlq] [ack-deadline-s]
  local name="$1" topic="$2" svc="$3" path="$4" aud="$5" dlq="${6:-}" ack="${7:-60}" base
  if paused "$name"; then
    log "subscription ${name}: paused (${PAUSED_SUBS}), left as is"
    return 0
  fi
  base="$(url "$svc")"
  if [ -z "$base" ]; then
    echo "skip ${name}: ${svc} is not deployed" >&2
    return
  fi
  local args=(--push-endpoint "${base}${path}" --push-auth-service-account "$PUSH_SA"
    --push-auth-token-audience "$aud" --ack-deadline "$ack" --min-retry-delay "${MIN_RETRY:-1s}" --max-retry-delay "${MAX_RETRY:-30s}")
  [ -n "$dlq" ] && args+=(--dead-letter-topic "$dlq" --max-delivery-attempts 5)
  log "subscription ${name}: ${topic} -> ${base}${path}"
  if g pubsub subscriptions describe "$name" >/dev/null 2>&1; then
    g pubsub subscriptions update "$name" "${args[@]}" >/dev/null
  else
    g pubsub subscriptions create "$name" --topic "$topic" "${args[@]}" >/dev/null
  fi
  # Private services: Cloud Run IAM checks the token, audience = URL.
  case " ${PUBLIC_SERVICES} " in
    *" ${svc} "*) ;;
    *) g run services add-iam-policy-binding "$svc" --region "$REGION" \
         --member "serviceAccount:${PUSH_SA}" --role roles/run.invoker >/dev/null ;;
  esac
  # Forwarding to the DLQ needs the Pub/Sub agent to ack the source.
  [ -n "$dlq" ] && g pubsub subscriptions add-iam-policy-binding "$name" \
    --member "serviceAccount:${PUBSUB_AGENT}" --role roles/pubsub.subscriber >/dev/null
  return 0
}

push embedder-push events.raw embedder /push "$(url embedder)"
push router-push events.embedded router /push "$(url router)"
push api-matches matches api /push/matches "$API_PUSH_AUDIENCE" matches.dlq
# Every job Event's vector, archived by the api for search, activity and
# market (the matchers drop filtered jobs without a record).
push api-job-vectors events.embedded api /push/job-vectors "$API_PUSH_AUDIENCE"
# Company signals; the api delivers hiring_soon to each company's watchers.
push api-signals signals api /push/signals "$API_PUSH_AUDIENCE"
# JR-41: the inbox fill after a CV upload runs as its own push request (the
# api's CPU is throttled after a reply, so a goroutine would crawl). It
# reads up to 30 archive days, so allow 300 s. After 5 attempts a message
# goes to profile.fill.dlq: on 2026-12-03 it retried without end while the
# api was OOM-looping.
push api-fill profile.fill api /push/fill "$API_PUSH_AUDIENCE" profile.fill.dlq 300
# JR-70 recruiting mail. A message carries the mail text, so it is kept
# no longer than needed: the subscription retains unacked messages 1 day
# and the DLQ pull 1 day (Pub/Sub's minimum is 10 minutes).
push api-mail mail.events api /push/mail "$API_PUSH_AUDIENCE" mail.events.dlq 120
# No "|| true": if this fails the deploy stops, rather than leave mail text
# under the 7-day default.
paused api-mail || g pubsub subscriptions update api-mail --message-retention-duration 1d >/dev/null
g pubsub subscriptions describe mail.events-dlq-pull >/dev/null 2>&1 ||
  g pubsub subscriptions create mail.events-dlq-pull --topic mail.events.dlq --message-retention-duration 1d >/dev/null
# A Lab run's push returns only after the replay is published, which takes
# count / rate_per_s seconds, so it needs the longest ack deadline (600 s).
push ingest-lab lab.runs ingest /push/lab-run "$(url ingest)" "" 600
# A tailoring makes several Gemini calls per bullet, so give it 300 s.
# tailor holds a 300 s lease per run and answers 503 to a duplicate, so
# retries back off from 30 s: quick ones would use up the 5 attempts and
# send a live run to the DLQ.
MIN_RETRY=30s MAX_RETRY=600s push tailor-push tailor.requests tailor /push/tailor "$(url tailor)" tailor.dlq 300

for dlq in matches tailor profile.fill; do
  g pubsub subscriptions describe "${dlq}-dlq-pull" >/dev/null 2>&1 ||
    g pubsub subscriptions create "${dlq}-dlq-pull" --topic "${dlq}.dlq" --message-retention-duration 7d >/dev/null
done
