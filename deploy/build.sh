#!/usr/bin/env bash
# Build and push service images to Artifact Registry.
#   PROJECT_ID=... [IMAGE_TAG=<git sha>] bash deploy/build.sh [service ...]
# With no arguments, builds every service that has a Dockerfile. Images
# are linux/amd64 (Cloud Run) and tagged both IMAGE_TAG and latest.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

# Build context per image. Go services build from the repo root because
# they need gen/go, briefing because it copies concepts/, and tailor
# because it copies radars/skills/tech.json; the embedder and latex build
# from their own directories.
context() {
  case "$1" in
    router | matcher | api | ingest | briefing | tailor) echo . ;;
    embedder | latex) echo "services/$1" ;;
    gpu-hello) echo deploy/gpu-hello ;;
    *) echo "unknown image $1" >&2; return 1 ;;
  esac
}
dockerfile() {
  case "$1" in
    gpu-hello) echo deploy/gpu-hello/Dockerfile ;;
    *) echo "services/$1/Dockerfile" ;;
  esac
}

images=("$@")
if [ ${#images[@]} -eq 0 ]; then
  for s in router matcher api ingest embedder briefing tailor latex; do
    [ -f "services/$s/Dockerfile" ] && images+=("$s")
  done
fi

gcloud auth configure-docker "${REGION}-docker.pkg.dev" --quiet >/dev/null
for s in ${images[@]+"${images[@]}"}; do
  df="$(dockerfile "$s")"
  if [ ! -f "$df" ]; then
    echo "skip $s: no $df" >&2
    continue
  fi
  log "build $s"
  cache=()
  # In GitHub Actions, reuse layers between runs (per-image scope).
  [ -n "${GITHUB_ACTIONS:-}" ] && cache=(--cache-from "type=gha,scope=$s" --cache-to "type=gha,mode=max,scope=$s")
  docker buildx build --platform linux/amd64 --provenance=false -f "$df" ${cache[@]+"${cache[@]}"} \
    -t "${REGISTRY}/${s}:${IMAGE_TAG}" -t "${REGISTRY}/${s}:latest" --push "$(context "$s")"
done
