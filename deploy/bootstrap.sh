#!/usr/bin/env bash
# One-time project setup, run by a person with Owner on the project:
#   PROJECT_ID=my-project bash deploy/bootstrap.sh
# Safe to re-run: every step checks before it creates.
#
# Creates: APIs, Artifact Registry repo with cleanup policy, GCS bucket,
# Firestore (native, $REGION) with TTL policies, Pub/Sub topics, runtime
# service accounts and their roles, the sandbox HMAC secret, Workload
# Identity Federation for GitHub Actions, Firebase on the project with a
# web app, and a budget alert. Services, push subscriptions, rules and
# hosting are deployed afterwards by deploy/deploy.sh or GitHub Actions.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

g() { gcloud --project "$PROJECT_ID" --quiet "$@"; }
PROJECT_NUMBER="$(g projects describe "$PROJECT_ID" --format 'value(projectNumber)')"

log "enable APIs"
g services enable \
  run.googleapis.com artifactregistry.googleapis.com pubsub.googleapis.com \
  firestore.googleapis.com storage.googleapis.com secretmanager.googleapis.com \
  iam.googleapis.com iamcredentials.googleapis.com sts.googleapis.com \
  cloudresourcemanager.googleapis.com cloudbilling.googleapis.com billingbudgets.googleapis.com \
  firebase.googleapis.com firebasehosting.googleapis.com firebaserules.googleapis.com \
  identitytoolkit.googleapis.com aiplatform.googleapis.com cloudscheduler.googleapis.com \
  cloudbuild.googleapis.com fcm.googleapis.com

log "Artifact Registry ${AR_REPO}"
g artifacts repositories describe "$AR_REPO" --location "$REGION" >/dev/null 2>&1 ||
  g artifacts repositories create "$AR_REPO" --location "$REGION" --repository-format docker
# Free storage is 0.5 GiB and the briefing image alone is several GB, so
# old versions must go quickly.
g artifacts repositories set-cleanup-policies "$AR_REPO" --location "$REGION" \
  --policy deploy/ar-cleanup.json >/dev/null

log "bucket gs://${BUCKET}"
g storage buckets describe "gs://${BUCKET}" >/dev/null 2>&1 ||
  g storage buckets create "gs://${BUCKET}" --location "$REGION" \
    --uniform-bucket-level-access --public-access-prevention

log "Firestore (native mode, ${REGION})"
g firestore databases describe --database '(default)' >/dev/null 2>&1 ||
  g firestore databases create --location "$REGION" --type firestore-native
# TTL deletes within about 24 h after expires_at, so the 1 h sandbox
# expiry bounds lifetime from below, not exactly. expires_at must be a
# Firestore timestamp for TTL to apply.
for group in events deliveries briefing_visitors; do
  g firestore fields ttls update expires_at --collection-group "$group" --enable-ttl --async >/dev/null || true
done

log "Pub/Sub topics"
for t in events.raw events.embedded matches matches.dlq lab.runs tailor.requests tailor.dlq signals profile.fill profile.fill.dlq mail.events mail.events.dlq job.upserted job.upserted.dlq job.closed job.closed.dlq ingest.dlq; do
  g pubsub topics describe "$t" >/dev/null 2>&1 || g pubsub topics create "$t"
done

log "service accounts"
# Projects may create only a few service accounts per minute; on a 429
# wait out the quota window and retry.
for name in api ingest embedder router matcher briefing push deployer tailor latex scheduler; do
  for attempt in 1 2 3 4 5; do
    g iam service-accounts describe "$(sa "$name")" >/dev/null 2>&1 && break
    g iam service-accounts create "wl-${name}" --display-name "wavelength ${name}" >/dev/null 2>&1 && break
    [ "$attempt" = 5 ] && { echo "could not create wl-${name}" >&2; exit 1; }
    echo "  wl-${name}: create failed (likely the per-minute quota), retrying in 65 s" >&2
    sleep 65
  done
done

project_role() { g projects add-iam-policy-binding "$PROJECT_ID" --member "serviceAccount:$1" --role "$2" --condition None >/dev/null; }
# The bucket policy holds a conditional binding (tailor-reads), and gcloud
# then refuses unconditional additions unless told so explicitly.
bucket_role() { g storage buckets add-iam-policy-binding "gs://${BUCKET}" --member "serviceAccount:$1" --role "$2" --condition None >/dev/null; }
topic_pub() { g pubsub topics add-iam-policy-binding "$1" --member "serviceAccount:$2" --role roles/pubsub.publisher >/dev/null; }

log "runtime roles"
# api writes the index snapshot and Firestore, and starts Lab runs.
project_role "$(sa api)" roles/datastore.user
bucket_role "$(sa api)" roles/storage.objectAdmin
topic_pub lab.runs "$(sa api)"
# ingest replays the snapshot onto events.raw and, for the Job Radar
# poll, keeps per-source state and job lifecycle in Firestore.
bucket_role "$(sa ingest)" roles/storage.objectViewer
topic_pub events.raw "$(sa ingest)"
# ingest publishes company signals and hiring_soon Events (JR-22).
topic_pub signals "$(sa ingest)"
# Ingest v2: the search index topics, failed sources to ingest.dlq (pulled
# back by POST /dlq/replay), and raw postings written to raw/ingest/ in the
# bucket for backfill.
for t in job.upserted job.closed ingest.dlq; do topic_pub "$t" "$(sa ingest)"; done
g pubsub subscriptions describe ingest.dlq-pull >/dev/null 2>&1 ||
  g pubsub subscriptions create ingest.dlq-pull --topic ingest.dlq --message-retention-duration 7d >/dev/null
g pubsub subscriptions add-iam-policy-binding ingest.dlq-pull --member "serviceAccount:$(sa ingest)" \
  --role roles/pubsub.subscriber >/dev/null
bucket_role "$(sa ingest)" roles/storage.objectCreator
project_role "$(sa ingest)" roles/datastore.user
# api publishes a shortlisted job for tailoring and a pasted job onto
# events.raw, and POST /check-now runs the ingest-tick Scheduler job.
topic_pub tailor.requests "$(sa api)"
topic_pub profile.fill "$(sa api)"
# JR-70: api publishes recruiting mail to mail.events and reads the mail
# rules cannot settle with Gemini on Vertex EU (own daily cap).
topic_pub mail.events "$(sa api)"
project_role "$(sa api)" roles/aiplatform.user
topic_pub events.raw "$(sa api)"
project_role "$(sa api)" roles/cloudscheduler.jobRunner
# api sends web push notifications through FCM (JR-32a).
project_role "$(sa api)" roles/firebasecloudmessaging.admin
# tailor reads the profile and job, writes tailorings, reads the user's
# private CV objects and archived jobs, and calls Gemini on Vertex AI (no
# API keys). Its bucket read is limited to those prefixes; the earlier
# whole-bucket grant is removed on re-runs.
project_role "$(sa tailor)" roles/datastore.user
project_role "$(sa tailor)" roles/aiplatform.user
g storage buckets remove-iam-policy-binding "gs://${BUCKET}" --member "serviceAccount:$(sa tailor)" \
  --role roles/storage.objectViewer --condition None >/dev/null 2>&1 || true
objs="projects/_/buckets/${BUCKET}/objects"
g storage buckets add-iam-policy-binding "gs://${BUCKET}" --member "serviceAccount:$(sa tailor)" \
  --role roles/storage.objectViewer \
  --condition "title=tailor-reads,expression=resource.name.startsWith('${objs}/private/') || resource.name.startsWith('${objs}/archive/jobs/')" >/dev/null
# api signs URLs for private objects with its own identity (signBlob).
g iam service-accounts add-iam-policy-binding "$(sa api)" --member "serviceAccount:$(sa api)" \
  --role roles/iam.serviceAccountTokenCreator >/dev/null
# latex compiles untrusted TeX: its identity gets no roles at all, and
# scheduler only signs the OIDC token for POST /tick (invoker on ingest,
# granted in deploy/scheduler.sh).
# embedder: events.raw -> events.embedded.
bucket_role "$(sa embedder)" roles/storage.objectViewer
topic_pub events.embedded "$(sa embedder)"
# router reads the index and publishes Matches.
bucket_role "$(sa router)" roles/storage.objectViewer
topic_pub matches "$(sa router)"
# matchers only read the index.
bucket_role "$(sa matcher)" roles/storage.objectViewer
# briefing reads deliveries and keeps the GPU-minute counter.
project_role "$(sa briefing)" roles/datastore.user
bucket_role "$(sa briefing)" roles/storage.objectViewer

log "Pub/Sub service agent: sign push OIDC tokens, forward to the DLQ"
PUBSUB_AGENT="service-${PROJECT_NUMBER}@gcp-sa-pubsub.iam.gserviceaccount.com"
# The agent is created lazily on first use; create it now so it can be granted roles.
g beta services identity create --service pubsub.googleapis.com >/dev/null
g iam service-accounts add-iam-policy-binding "$PUSH_SA" \
  --member "serviceAccount:${PUBSUB_AGENT}" --role roles/iam.serviceAccountTokenCreator >/dev/null
topic_pub matches.dlq "$PUBSUB_AGENT"
topic_pub tailor.dlq "$PUBSUB_AGENT"
topic_pub profile.fill.dlq "$PUBSUB_AGENT"
topic_pub mail.events.dlq "$PUBSUB_AGENT"
# Acking the source subscription when forwarding to a DLQ. Granted on the
# project, not per subscription: bootstrap runs before deploy/pubsub.sh
# creates the subscriptions, and CI's deployer cannot change their IAM.
project_role "$PUBSUB_AGENT" roles/pubsub.subscriber

log "sandbox HMAC secret"
if ! g secrets describe SANDBOX_HMAC_KEY >/dev/null 2>&1; then
  openssl rand -hex 32 | tr -d '\n' | g secrets create SANDBOX_HMAC_KEY --replication-policy automatic --data-file -
fi
g secrets add-iam-policy-binding SANDBOX_HMAC_KEY --member "serviceAccount:$(sa api)" \
  --role roles/secretmanager.secretAccessor >/dev/null
# The Companies House key (JR-22 signals) is added by hand when there is
# one: printf %s "$KEY" | gcloud secrets create COMPANIES_HOUSE_API_KEY --data-file -
if g secrets describe COMPANIES_HOUSE_API_KEY >/dev/null 2>&1; then
  g secrets add-iam-policy-binding COMPANIES_HOUSE_API_KEY --member "serviceAccount:$(sa ingest)" \
    --role roles/secretmanager.secretAccessor >/dev/null
fi
# The Cerebras key (Cover v2 fast rewrites) is added by hand when there is
# one: printf %s "$KEY" | gcloud secrets create CEREBRAS_API_KEY --data-file -
if g secrets describe CEREBRAS_API_KEY >/dev/null 2>&1; then
  g secrets add-iam-policy-binding CEREBRAS_API_KEY --member "serviceAccount:$(sa tailor)" \
    --role roles/secretmanager.secretAccessor >/dev/null
fi

# Connections option B: refresh tokens for the owner's Google calendar and
# Docs template are sealed with this key; only the api may use it. Old key
# versions keep decrypting after a rotation.
log "oauth token key (Cloud KMS)"
g services enable cloudkms.googleapis.com calendar-json.googleapis.com drive.googleapis.com picker.googleapis.com
g kms keyrings describe wavelength --location "$REGION" >/dev/null 2>&1 ||
  g kms keyrings create wavelength --location "$REGION"
g kms keys describe oauth-tokens --keyring wavelength --location "$REGION" >/dev/null 2>&1 ||
  g kms keys create oauth-tokens --keyring wavelength --location "$REGION" --purpose encryption \
    --rotation-period 90d --next-rotation-time "$(date -u -v+90d +%Y-%m-%dT00:00:00Z 2>/dev/null || date -u -d '+90 days' +%Y-%m-%dT00:00:00Z)"
g kms keys add-iam-policy-binding oauth-tokens --keyring wavelength --location "$REGION" \
  --member "serviceAccount:$(sa api)" --role roles/cloudkms.cryptoKeyEncrypterDecrypter >/dev/null
# The web OAuth client is added by hand (owner step, see the end of this
# script): printf %s "$ID" | gcloud secrets create GOOGLE_OAUTH_CLIENT_ID --data-file -
for s in GOOGLE_OAUTH_CLIENT_ID GOOGLE_OAUTH_CLIENT_SECRET; do
  if g secrets describe "$s" >/dev/null 2>&1; then
    g secrets add-iam-policy-binding "$s" --member "serviceAccount:$(sa api)" \
      --role roles/secretmanager.secretAccessor >/dev/null
  fi
done

log "deployer roles (GitHub Actions)"
for role in roles/run.admin roles/pubsub.editor roles/firebasehosting.admin roles/firebaserules.admin \
  roles/datastore.indexAdmin roles/serviceusage.serviceUsageConsumer roles/firebase.viewer; do
  project_role "$DEPLOYER_SA" "$role"
done
g artifacts repositories add-iam-policy-binding "$AR_REPO" --location "$REGION" \
  --member "serviceAccount:${DEPLOYER_SA}" --role roles/artifactregistry.writer >/dev/null
bucket_role "$DEPLOYER_SA" roles/storage.objectAdmin
# services.sh asks whether the Cerebras key exists before wiring it into the
# tailor; without metadata access CI's check always failed, so every deploy
# silently left the tailor on Gemini. Viewer reads metadata, never the value.
if g secrets describe CEREBRAS_API_KEY >/dev/null 2>&1; then
  g secrets add-iam-policy-binding CEREBRAS_API_KEY --member "serviceAccount:${DEPLOYER_SA}" \
    --role roles/secretmanager.viewer >/dev/null
fi
# Deploying a service as a runtime identity needs actAs on that identity.
for name in api ingest embedder router matcher briefing push tailor latex scheduler; do
  g iam service-accounts add-iam-policy-binding "$(sa "$name")" \
    --member "serviceAccount:${DEPLOYER_SA}" --role roles/iam.serviceAccountUser >/dev/null
done

log "Workload Identity Federation for ${GITHUB_REPO}"
g iam workload-identity-pools describe "$WIF_POOL" --location global >/dev/null 2>&1 ||
  g iam workload-identity-pools create "$WIF_POOL" --location global --display-name "GitHub Actions"
# Only workflows running on main of this repo can mint tokens: pull
# requests and other branches are refused before any IAM check.
WIF_CONDITION="assertion.repository == '${GITHUB_REPO}' && assertion.ref == 'refs/heads/main'"
WIF_MAPPING='google.subject=assertion.sub,attribute.repository=assertion.repository,attribute.ref=assertion.ref'
if g iam workload-identity-pools providers describe "$WIF_PROVIDER" --location global \
  --workload-identity-pool "$WIF_POOL" >/dev/null 2>&1; then
  g iam workload-identity-pools providers update-oidc "$WIF_PROVIDER" --location global \
    --workload-identity-pool "$WIF_POOL" --attribute-mapping "$WIF_MAPPING" --attribute-condition "$WIF_CONDITION" >/dev/null
else
  g iam workload-identity-pools providers create-oidc "$WIF_PROVIDER" --location global \
    --workload-identity-pool "$WIF_POOL" --issuer-uri https://token.actions.githubusercontent.com \
    --attribute-mapping "$WIF_MAPPING" --attribute-condition "$WIF_CONDITION"
fi
g iam service-accounts add-iam-policy-binding "$DEPLOYER_SA" --role roles/iam.workloadIdentityUser \
  --member "principalSet://iam.googleapis.com/projects/${PROJECT_NUMBER}/locations/global/workloadIdentityPools/${WIF_POOL}/attribute.repository/${GITHUB_REPO}" >/dev/null

log "Firebase"
firebase projects:list --json 2>/dev/null | grep -q "\"projectId\": \"${PROJECT_ID}\"" ||
  firebase projects:addfirebase "$PROJECT_ID"
web_app_id() {
  firebase apps:list WEB --project "$PROJECT_ID" --json | python3 -c \
    'import json,sys; a=[x for x in json.load(sys.stdin).get("result",[]) if x.get("displayName")=="wavelength-web"]; print(a[0]["appId"] if a else "")'
}
APP_ID="$(web_app_id)"
if [ -z "$APP_ID" ]; then
  firebase apps:create WEB wavelength-web --project "$PROJECT_ID" >/dev/null
  APP_ID="$(web_app_id)"
fi
log "hosting site ${HOSTING_SITE}"
firebase hosting:sites:list --project "$PROJECT_ID" --json | grep -q "/sites/${HOSTING_SITE}\"" ||
  firebase hosting:sites:create "$HOSTING_SITE" --project "$PROJECT_ID" >/dev/null

log "Firebase Auth authorized domains += ${HOSTING_SITE}.web.app, ${HOSTING_SITE}.firebaseapp.com"
IDT="https://identitytoolkit.googleapis.com/admin/v2/projects/${PROJECT_ID}/config"
TOKEN="$(gcloud auth print-access-token)"
domains="$(curl -fsS -H "Authorization: Bearer ${TOKEN}" -H "x-goog-user-project: ${PROJECT_ID}" "$IDT" |
  python3 -c 'import json,sys; d=json.load(sys.stdin).get("authorizedDomains",[]); add=sys.argv[1:]; print(json.dumps({"authorizedDomains": d+[x for x in add if x not in d]}))' \
    "${HOSTING_SITE}.web.app" "${HOSTING_SITE}.firebaseapp.com")"
curl -fsS -X PATCH -H "Authorization: Bearer ${TOKEN}" -H "x-goog-user-project: ${PROJECT_ID}" \
  -H 'Content-Type: application/json' "${IDT}?updateMask=authorizedDomains" -d "$domains" >/dev/null

FIREBASE_API_KEY="$(firebase apps:sdkconfig WEB "$APP_ID" --project "$PROJECT_ID" --json | python3 -c \
  'import json,sys; print(json.load(sys.stdin)["result"]["sdkConfig"]["apiKey"])')"

log "budget ${BUDGET_GBP} GBP (alerts at 50/90/100% actual and 100% forecast)"
BILLING="$(g billing projects describe "$PROJECT_ID" --format 'value(billingAccountName)' | sed 's|billingAccounts/||')"
if [ -z "$BILLING" ]; then
  echo "billing is not enabled on ${PROJECT_ID}; skipping budget" >&2
elif ! gcloud billing budgets list --billing-account "$BILLING" --format 'value(displayName)' |
  grep -qx "wavelength ${BUDGET_GBP} GBP"; then
  # Budgets alert, they do not cap spend. The currency must match the
  # billing account's.
  gcloud billing budgets create --billing-account "$BILLING" --display-name "wavelength ${BUDGET_GBP} GBP" \
    --budget-amount "${BUDGET_GBP}GBP" --filter-projects "projects/${PROJECT_ID}" \
    --threshold-rule percent=0.5 --threshold-rule percent=0.9 --threshold-rule percent=1.0 \
    --threshold-rule percent=1.0,basis=forecasted-spend
fi

cat <<EOF

Bootstrap done. Remaining manual steps:
1. Firebase console > Authentication > Sign-in method: enable Google.
   ${HOSTING_SITE}.web.app is an authorized domain (added above). PR
   preview channel domains are not; add one to test sign-in on a preview.
2. After your first sign-in, allowlist yourself: Firestore
   users/{uid}.allowlisted = true.
3. GitHub repo variables (not secrets; none of these grant access alone):
   gh variable set GCP_PROJECT_ID --body '${PROJECT_ID}'
   gh variable set GCP_REGION --body '${REGION}'
   gh variable set GCP_WIF_PROVIDER --body 'projects/${PROJECT_NUMBER}/locations/global/workloadIdentityPools/${WIF_POOL}/providers/${WIF_PROVIDER}'
   gh variable set GCP_DEPLOYER_SA --body '${DEPLOYER_SA}'
   gh variable set VITE_FIREBASE_API_KEY --body '${FIREBASE_API_KEY}'
4. First deploy: PROJECT_ID=${PROJECT_ID} bash deploy/deploy.sh
5. Connections (Google calendar and Docs template), in the Cloud console
   for ${PROJECT_ID}, Google Auth Platform:
   a. Branding: app name Wavelength, your support email, authorized
      domain web.app.
   b. Data access > Add or remove scopes: openid, .../auth/userinfo.email,
      .../auth/calendar.app.created and .../auth/drive.file. Save.
   c. Audience > Publish app (In production). Do not submit for
      verification: users see "Google hasn't verified this app" (Advanced >
      Continue), and refresh tokens no longer expire after 7 days.
   d. Clients > "Web client (auto created by Google Service)":
      Authorized JavaScript origins: https://${HOSTING_SITE}.web.app and
      https://${HOSTING_SITE}.firebaseapp.com. No redirect URI is needed.
      Copy its client id and secret into Secret Manager:
      printf %s "\$ID" | gcloud secrets create GOOGLE_OAUTH_CLIENT_ID --project ${PROJECT_ID} --data-file -
      printf %s "\$SECRET" | gcloud secrets create GOOGLE_OAUTH_CLIENT_SECRET --project ${PROJECT_ID} --data-file -
   e. APIs and services > Credentials > the Browser key (Firebase's web
      api key): if it is restricted to a list of APIs, add Google Picker API.
   Then re-run this script (it grants the api the two secrets) and deploy.
EOF
