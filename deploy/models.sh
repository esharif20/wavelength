#!/usr/bin/env bash
# Upload the briefing model's Hugging Face cache to the bucket, which
# services.sh mounts read-only at /models (HF_HOME) on the briefing
# service, so a cold start reads weights from GCS instead of downloading
# ~3 GB from Hugging Face or baking them into the image.
#   PROJECT_ID=... [MODEL=Qwen/Qwen2.5-1.5B-Instruct] bash deploy/models.sh
# Needs the model in the local cache (~/.cache/huggingface or $HF_HOME):
#   uvx --from huggingface_hub hf download "$MODEL"
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh
MODEL="${MODEL:-Qwen/Qwen2.5-1.5B-Instruct}"

repo="models--${MODEL//\//--}"
src="${HF_HOME:-$HOME/.cache/huggingface}/hub/${repo}"
[ -f "${src}/refs/main" ] || { echo "no local cache at ${src}; download it first (see header)" >&2; exit 1; }
rev="$(cat "${src}/refs/main")"

# The cache stores files as symlinks into blobs/, and GCS has no symlinks.
# Upload refs/main and the snapshot with links resolved: that is all an
# offline load reads.
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
mkdir -p "${stage}/hub/${repo}/refs" "${stage}/hub/${repo}/snapshots"
cp "${src}/refs/main" "${stage}/hub/${repo}/refs/main"
cp -RL "${src}/snapshots/${rev}" "${stage}/hub/${repo}/snapshots/${rev}"
log "upload ${MODEL}@${rev:0:12} ($(du -sh "$stage" | cut -f1)) -> gs://${BUCKET}/models/"
gcloud storage rsync --recursive --project "$PROJECT_ID" "${stage}/hub" "gs://${BUCKET}/models/hub"
