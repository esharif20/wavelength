#!/usr/bin/env bash
# Upload the read-only files services mount from the bucket (docker-compose
# bind-mounts the same directories): snapshot/ for ingest and embedder,
# concepts/ for api, lab/out/synthetic-subs.* for the api's Lab loader.
#   PROJECT_ID=... bash deploy/assets.sh
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh

sync() { # local-dir bucket-dir
  if [ -d "$1" ]; then
    log "sync $1 -> gs://${BUCKET}/$2"
    gcloud storage rsync --recursive --delete-unmatched-destination-objects \
      --exclude '^raw/' --project "$PROJECT_ID" "$1" "gs://${BUCKET}/$2"
  else
    echo "skip $1: not present" >&2
  fi
}
sync snapshot assets/snapshot
sync concepts assets/concepts
# lab/out is gitignored: it is generated locally by lab/synthetic.py.
sync lab/out assets/lab-out
