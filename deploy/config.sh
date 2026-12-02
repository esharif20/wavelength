# shellcheck shell=bash disable=SC2034  # sourced: variables are used by the scripts that source it
# Shared settings for every deploy script. Source it; do not run it.
# Everything is derived from PROJECT_ID and REGION so one variable moves
# the whole system to another project.
: "${PROJECT_ID:?set PROJECT_ID (the GCP project id)}"
REGION="${REGION:-europe-west1}"
# GitHub repo allowed to deploy through Workload Identity Federation.
GITHUB_REPO="${GITHUB_REPO:-esharif20/wavelength}"
BUDGET_GBP="${BUDGET_GBP:-5}"
# Firebase Hosting site; the public URL is https://${HOSTING_SITE}.web.app.
HOSTING_SITE="${HOSTING_SITE:-wavelength-es01}"

AR_REPO="wavelength"
REGISTRY="${REGION}-docker.pkg.dev/${PROJECT_ID}/${AR_REPO}"
BUCKET="${PROJECT_ID}-wavelength"
IMAGE_TAG="${IMAGE_TAG:-latest}"

# Matchers are three services, not one with three instances: Cloud Run
# load-balances instances anonymously, and rendezvous placement needs a
# stable address per worker.
MATCHERS_LIST="matcher-0 matcher-1 matcher-2"
CPU_SERVICES="embedder router api ingest tailor latex ${MATCHERS_LIST}"
# Browser-facing services. Everything else only accepts callers with
# roles/run.invoker (Pub/Sub push identity, api, router).
PUBLIC_SERVICES="api briefing"

# Runtime identities, one per service so each gets only what it touches.
sa() { echo "wl-$1@${PROJECT_ID}.iam.gserviceaccount.com"; }
PUSH_SA="$(sa push)"        # signs Pub/Sub push OIDC tokens
DEPLOYER_SA="$(sa deployer)" # GitHub Actions via WIF

WIF_POOL="github"
WIF_PROVIDER="github-actions"

# image <service>: the image built for a service (all matchers share one).
image() {
  local name="$1"
  case "$name" in matcher-*) name=matcher ;; esac
  echo "${REGISTRY}/${name}:${IMAGE_TAG}"
}

# url <service>: the deployed https URL, empty if not deployed.
url() {
  gcloud run services describe "$1" --project "$PROJECT_ID" --region "$REGION" \
    --format 'value(status.url)' 2>/dev/null || true
}

# latex compiles untrusted TeX in its own subnet with no way out; tailor
# reaches latex's internal ingress through the callers subnet
# (deploy/bootstrap.sh creates both).
VPC_NETWORK="wl-vpc"
SANDBOX_SUBNET="wl-sandbox"
CALLERS_SUBNET="wl-callers"
SANDBOX_TAG="wl-sandbox"

log() { printf '\033[1m==> %s\033[0m\n' "$*" >&2; }

# Audience of the Pub/Sub push token sent to the public api. Private
# services use their URL, which Cloud Run IAM checks; the api checks this
# value itself, so it need not know its own URL.
API_PUSH_AUDIENCE="wavelength-api-push"
