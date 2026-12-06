#!/usr/bin/env bash
# gcs_mount prints one flag per line; those are split on purpose.
# shellcheck disable=SC2046
# Deploy services to Cloud Run.
#   PROJECT_ID=... [IMAGE_TAG=...] bash deploy/services.sh [service ...]
# With no arguments, deploys every service whose image exists, in
# dependency order (matchers before the router that addresses them,
# embedder and router before the api that calls them). Every service
# scales to zero.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

g() { gcloud --project "$PROJECT_ID" --quiet "$@"; }
# Gemini settings shared by tailor and the api (JR-70 mail): one model,
# EU only, one monthly ceiling in micro-USD across both.
GEMINI_ENV="|VERTEX_LOCATION=eu|GEMINI_MODEL=gemini-3.1-flash-lite|GEMINI_MONTHLY_MICRO_USD=5000000"
ORDER="${MATCHERS_LIST} router embedder embedder-live ingest latex tailor api jobs-packer briefing"

has_image() { g artifacts docker images describe "$(image "$1")" >/dev/null 2>&1; }

host() { local u; u="$(url "$1")"; echo "${u#https://}"; }

# Interactive callers use embedder-live when it is deployed.
live_embedder() { local u; u="$(url embedder-live)"; echo "${u:-$(url embedder)}"; }

# Bucket subdirectories mounted at the paths docker-compose uses, so the
# services read the same files with no cloud-specific code.
gcs_mount() { # name dir mount-path
  echo "--add-volume=name=$1,type=cloud-storage,bucket=${BUCKET},readonly=true,mount-options=only-dir=$2"
  echo "--add-volume-mount=volume=$1,mount-path=$3"
}

invoker() { # service member
  g run services add-iam-policy-binding "$1" --region "$REGION" \
    --member "serviceAccount:$2" --role roles/run.invoker >/dev/null
}

deploy() {
  local svc="$1"; shift
  local auth=--no-allow-unauthenticated
  case " ${PUBLIC_SERVICES} " in *" ${svc} "*) auth=--allow-unauthenticated ;; esac
  local id="$svc"
  case "$svc" in matcher-*) id=matcher ;; embedder-live) id=embedder ;; jobs-packer) id=api ;; esac
  log "deploy ${svc} ($(image "$svc"))"
  g run deploy "$svc" --region "$REGION" --image "$(image "$svc")" \
    --service-account "$(sa "$id")" "$auth" --min-instances 0 --execution-environment gen2 \
    --clear-volumes --clear-volume-mounts \
    --set-env-vars "^|^GOOGLE_CLOUD_PROJECT=${PROJECT_ID}|GCS_BUCKET=${BUCKET}${ENV_EXTRA}" \
    "$@" >/dev/null
  echo "  $(url "$svc")" >&2
}

# ENV_EXTRA is "|K=V|K=V": values hold commas (MATCHERS, ALLOWED_ORIGINS)
# and @ (service account emails), so the env list uses gcloud's ^|^
# delimiter.
deploy_service() {
  local svc="$1" m="" w
  ENV_EXTRA=""
  case "$svc" in
    matcher-*)
      # gRPC needs HTTP/2 end to end; one instance so the in-memory index
      # cannot fork between instances of the same worker.
      ENV_EXTRA="|WORKER_ID=${svc}"
      deploy "$svc" --port 9000 --use-http2 --cpu 1 --memory 512Mi --max-instances 1 --concurrency 80 --cpu-boost
      ;;
    router)
      for w in $MATCHERS_LIST; do m+="${m:+,}${w}=$(host "$w"):443"; done
      ENV_EXTRA="|MATCHERS=${m}"
      deploy router --port 8002 --cpu 1 --memory 512Mi --max-instances 2 --concurrency 40 --cpu-boost
      for w in $MATCHERS_LIST; do invoker "$w" "$(sa router)"; done
      ;;
    embedder)
      ENV_EXTRA="|EMBEDDED_TOPIC=events.embedded|SNAPSHOT_DIR=/snapshot"
      # max 6 (was 2): each ingest tick pushed thousands of events at a scaled-to-zero pair and 429ed
      # most of them into Pub/Sub backoff (ingest to embedder p50 106-489 s, 2026-12-04). Same work, no idle cost.
      deploy embedder --port 8001 --cpu 1 --memory 2Gi --max-instances 6 --concurrency 4 --cpu-boost \
        $(gcs_mount snapshot assets/snapshot /snapshot)
      ;;
    embedder-live)
      # The same image for interactive embeds only (sandbox, profile, paste,
      # tailor). Pub/Sub's job bursts go to embedder and kept it busy
      # enough that the api's sandbox embed got 429 for 25 min.
      # max 3 (was 1): cover axes re-measure while writing and 429ed the owner (2026-12-04).
      ENV_EXTRA="|EMBEDDED_TOPIC=events.embedded|SNAPSHOT_DIR=/snapshot"
      deploy embedder-live --port 8001 --cpu 1 --memory 2Gi --max-instances 3 --concurrency 4 --cpu-boost \
        $(gcs_mount snapshot assets/snapshot /snapshot)
      invoker embedder-live "$(sa api)"
      invoker embedder-live "$(sa tailor)"
      ;;
    ingest)
      # /tick polls job boards for up to TICK_BUDGET and the daily Workable
      # feed download can run past it, so the request timeout is 15 min.
      ENV_EXTRA="|EVENTS_TOPIC=events.raw|SIGNALS_TOPIC=signals|SNAPSHOT_EVENTS=/snapshot/events.jsonl|TICK_BUDGET=4m"
      # Search index contract (job.upserted, job.closed): set only once
      # bootstrap.sh has made the topics, since a failed publish fails the poll.
      g pubsub topics describe job.upserted >/dev/null 2>&1 && g pubsub topics describe job.closed >/dev/null 2>&1 &&
        ENV_EXTRA+="|JOB_UPSERTED_TOPIC=job.upserted|JOB_CLOSED_TOPIC=job.closed"
      g pubsub subscriptions describe ingest.dlq-pull >/dev/null 2>&1 &&
        ENV_EXTRA+="|INGEST_DLQ_TOPIC=ingest.dlq|INGEST_DLQ_SUBSCRIPTION=ingest.dlq-pull|RAW_BUCKET=${BUCKET}"
      # Two instances so a Lab replay is not queued behind a tick, which
      # pins one instance's CPU; a Firestore lease keeps one tick at a time.
      # Companies House filings are read only once its key is a secret.
      ch=()
      g secrets describe COMPANIES_HOUSE_API_KEY >/dev/null 2>&1 &&
        ch=(--set-secrets COMPANIES_HOUSE_API_KEY=COMPANIES_HOUSE_API_KEY:latest)
      # 1Gi (was 512Mi): the Workable feed spools 148 MB gzip, then parses with a 333 MB peak (2026-12-04).
      deploy ingest --port 8003 --cpu 1 --memory 1Gi --max-instances 2 --concurrency 10 --timeout 900 \
        $(gcs_mount snapshot assets/snapshot /snapshot) ${ch[@]+"${ch[@]}"}
      ;;
    latex)
      # Compiles untrusted TeX. It is private by IAM, not by network: no
      # allUsers invoker, only the tailor and api identities may call it
      # (with OIDC tokens), and its own identity has no roles. A VPC
      # connector or Direct VPC egress would cost money while idle.
      # One request per instance so one compile cannot read another's files.
      deploy latex --port 8006 --cpu 1 --memory 1Gi --max-instances 2 --concurrency 1 --timeout 30
      invoker latex "$(sa tailor)"
      invoker latex "$(sa api)"
      ;;
    tailor)
      # Gemini 3.x is not served in europe-west1 or west4; the "eu"
      # multi-region keeps CV text processed in the EU. Never "global".
      ENV_EXTRA="${GEMINI_ENV}|GEMINI_DAILY_CALLS=40|COVER_DAILY_CALLS=40"
      ENV_EXTRA+="|EMBEDDER_URL=$(live_embedder)|LATEX_URL=$(url latex)"
      # Cover v2 live rewrites go to Cerebras only once its key is a secret
      # (owner-approved; redacted CV text). The model is config, so a swap
      # is a redeploy; the caps keep it inside the free credit.
      # One --set-secrets flag: a repeated flag replaces the earlier one, so the secrets are joined into one list.
      tailor_secrets=""
      if g secrets describe CEREBRAS_API_KEY >/dev/null 2>&1; then
        # Money binds, not rate (450/min): USD 3.00 a month (~£2.40; owner raised it from USD 1 on
        # 2026-12-04 19:10Z), a user's day 11.5% of it (~USD 0.35); 60/min and 5/s as ceilings.
        ENV_EXTRA+="|CEREBRAS_MODEL=qwen-3.8-27b|CEREBRAS_RPM=60|CEREBRAS_PER_SECOND=5|FAST_DAILY_CALLS=2000"
        ENV_EXTRA+="|FAST_MONTHLY_MICRO_USD=3000000|FAST_USER_DAILY_SHARE=0.115"
        # Tailor v2 live rows (steer and shorten) on Cerebras: owner said yes on 2026-12-04 about 22:30Z.
        ENV_EXTRA+="|TAILOR_FAST=1"
        tailor_secrets="CEREBRAS_API_KEY=CEREBRAS_API_KEY:latest"
      else
        # Said out loud: a deployer that cannot see the secret's metadata
        # (bootstrap.sh grants it) left the tailor on Gemini without a word.
        log "tailor: CEREBRAS_API_KEY not visible to this deployer; live rewrites stay on Gemini"
      fi
      # Cover parity (owner OK 2026-12-06): Gemini Decisions for the rail, keyword relevance and realisation. The key is
      # the secret wl-ai-studio-key, read by the tailor service account; without it those calls use bge and Cerebras.
      # USD 0.50 a month; a user's day 11.5% of it; priced at an assumed USD 0.30 per million tokens until known.
      if g secrets describe wl-ai-studio-key >/dev/null 2>&1; then
        ENV_EXTRA+="|DECISIONS_MONTHLY_MICRO_USD=500000|DECISIONS_USER_DAILY_SHARE=0.115"
        tailor_secrets+="${tailor_secrets:+,}AI_STUDIO_KEY=wl-ai-studio-key:latest"
      else
        log "tailor: wl-ai-studio-key not visible to this deployer; rail, relevance and realisation use bge and Cerebras"
      fi
      deploy tailor --port 8005 --cpu 1 --memory 1Gi --max-instances 2 --concurrency 4 --timeout 300 \
        ${tailor_secrets:+--set-secrets "$tailor_secrets"}
      invoker tailor "$(sa api)"
      invoker embedder "$(sa tailor)"
      ;;
    api)
      for w in $MATCHERS_LIST; do m+="${m:+,}${w}=$(host "$w"):443"; done
      # PUSH_SA and PUSH_AUDIENCE let the api verify Pub/Sub push tokens
      # itself: it is public, so Cloud Run IAM cannot protect /push/matches.
      ENV_EXTRA="|AUTH_MODE=firebase|EMBEDDER_URL=$(live_embedder)|ROUTER_URL=$(url router)|TAILOR_URL=$(url tailor)|LATEX_URL=$(url latex)|MATCHERS=${m}"
      ENV_EXTRA+="|EVENTS_TOPIC=events.raw|TAILOR_TOPIC=tailor.requests|FILL_TOPIC=profile.fill"
      ENV_EXTRA+="|PUSH_SA=${PUSH_SA}|PUSH_AUDIENCE=${API_PUSH_AUDIENCE}"
      # JR-70 mail: the same Gemini model, EU location and monthly ceiling
      # as tailor (one usage/gemini_month doc), plus mail's own daily cap.
      ENV_EXTRA+="${GEMINI_ENV}|MAIL_DAILY_CALLS=20|MAIL_TOPIC=mail.events"
      # Keyless Gmail scripts pair by an approved code; this optional
      # allowlist of script auds (OAuth client ids) narrows who may ask.
      # Empty: any copy may ask to pair.
      ENV_EXTRA+="|MAIL_SCRIPT_CLIENT_IDS=${MAIL_SCRIPT_CLIENT_IDS:-}"
      # Connections option B (Google calendar + Docs template): on once the
      # owner has stored the web OAuth client as two secrets and bootstrap
      # made the KMS key (deploy/bootstrap.sh prints the steps).
      secrets="SANDBOX_HMAC_KEY=SANDBOX_HMAC_KEY:latest"
      if g secrets describe GOOGLE_OAUTH_CLIENT_ID >/dev/null 2>&1 && g secrets describe GOOGLE_OAUTH_CLIENT_SECRET >/dev/null 2>&1; then
        secrets+=",GOOGLE_OAUTH_CLIENT_ID=GOOGLE_OAUTH_CLIENT_ID:latest,GOOGLE_OAUTH_CLIENT_SECRET=GOOGLE_OAUTH_CLIENT_SECRET:latest"
        ENV_EXTRA+="|OAUTH_KMS_KEY=projects/${PROJECT_ID}/locations/${REGION}/keyRings/wavelength/cryptoKeys/oauth-tokens"
      fi
      # Coverage: POST /discover asks ingest to find a company's public board
      # (ingest POST /discover/names); the api is ingest's invoker below.
      ENV_EXTRA+="|INGEST_URL=$(url ingest)"
      # POST /check-now runs the ingest-tick Scheduler job (deploy/scheduler.sh).
      ENV_EXTRA+="|CHECK_NOW_JOB=projects/${PROJECT_ID}/locations/${REGION}/jobs/ingest-tick"
      ENV_EXTRA+="|ALLOWED_ORIGINS=https://${HOSTING_SITE}.web.app,https://${HOSTING_SITE}.firebaseapp.com"
      # Push notifications link back to the web app (JR-32a).
      ENV_EXTRA+="|APP_URL=https://${HOSTING_SITE}.web.app"
      # 2 CPU / 2Gi: the owner's page loads run several archive reads at
      # once, and 1Gi was OOM-killed on 2026-12-03 (Archive.Recent now
      # shares one scan, but the headroom stays).
      # One instance: the api's in-process lock is the index writer lock
      # (GH-9 review); a second instance could write a conflicting version.
      # The cover note route streams for up to a few minutes (JR-24).
      deploy api --port 8000 --cpu 2 --memory 2Gi --max-instances 1 --concurrency 40 --cpu-boost --timeout 300 \
        --set-secrets "$secrets" \
        $(gcs_mount concepts assets/concepts /concepts) \
        $(gcs_mount labout assets/lab-out /lab-out)
      for w in embedder router ingest $MATCHERS_LIST; do invoker "$w" "$(sa api)"; done
      ;;
    jobs-packer)
      # The api image with ROLE=packer: only POST /admin/pack-jobs. Packing
      # 30 days of job vectors on the api's single instance starved owner
      # requests (429 "no available instance"), so it runs here, private,
      # one request at a time. Same identity as the api (bucket access).
      # AUTH_MODE: main checks it before the packer branch; the packer serves no user routes.
      # EMBEDDER_URL: the batch embedder, for job titles (search v4), so the
      # backfill never slows search or cover notes on embedder-live.
      ENV_EXTRA="|ROLE=packer|AUTH_MODE=firebase|EMBEDDER_URL=$(url embedder)"
      deploy jobs-packer --port 8000 --cpu 1 --memory 1Gi --max-instances 1 --concurrency 1 --timeout 300
      ;;
    briefing)
      # L4 needs at least 4 vCPU / 16 GiB and instance-based billing
      # (no CPU throttling). max 1 instance caps spend; the GPU-minute
      # guard in the service caps it further.
      # Weights come from the bucket (deploy/models.sh) mounted read-only
      # as the Hugging Face cache; offline mode keeps the hub client from
      # trying to write to it or reach huggingface.co.
      ENV_EXTRA="|AUTH_MODE=firebase|HF_HOME=/models|HF_HUB_OFFLINE=1"
      deploy briefing --port 8004 --gpu 1 --gpu-type nvidia-l4 --no-gpu-zonal-redundancy \
        --cpu 4 --memory 16Gi --no-cpu-throttling --cpu-boost --max-instances 1 --concurrency 8 --timeout 3600 \
        $(gcs_mount models models /models)
      ;;
    *) echo "unknown service ${svc}" >&2; return 1 ;;
  esac
}

services=("$@")
[ ${#services[@]} -eq 0 ] && read -r -a services <<<"$ORDER"
for s in $ORDER; do
  for want in "${services[@]}"; do
    [ "$s" = "$want" ] || continue
    if has_image "$s"; then
      deploy_service "$s"
    else
      echo "skip ${s}: no image $(image "$s")" >&2
    fi
  done
done
