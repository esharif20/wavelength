#!/usr/bin/env bash
# Full deploy from a laptop (GitHub Actions runs the same steps):
#   PROJECT_ID=... VITE_FIREBASE_API_KEY=... bash deploy/deploy.sh
# Run deploy/bootstrap.sh once first.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh
export PROJECT_ID REGION IMAGE_TAG="${IMAGE_TAG:-$(git rev-parse --short HEAD)}"

bash deploy/assets.sh
bash deploy/build.sh
bash deploy/services.sh
bash deploy/pubsub.sh
bash deploy/scheduler.sh
bash deploy/web.sh
bash deploy/smoke.sh --full
