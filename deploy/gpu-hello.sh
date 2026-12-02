#!/usr/bin/env bash
# GH-3: confirm Cloud Run L4 quota and measure GPU cold start.
#   PROJECT_ID=... bash deploy/gpu-hello.sh deploy   # build + deploy (max 1 instance, scales to zero)
#   PROJECT_ID=... bash deploy/gpu-hello.sh probe    # time two requests
#   PROJECT_ID=... bash deploy/gpu-hello.sh delete
# For a cold number, run probe after at least 15 minutes without traffic:
# Cloud Run keeps an idle instance for up to about 15 minutes. The first
# request's time is the cold start (instance start + container start);
# the second is warm. instance_uptime_s in the first reply confirms a new
# instance (small value) rather than a reused one.
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh
g() { gcloud --project "$PROJECT_ID" --quiet "$@"; }

case "${1:-}" in
  deploy)
    bash deploy/build.sh gpu-hello
    g run deploy gpu-hello --region "$REGION" --image "${REGISTRY}/gpu-hello:${IMAGE_TAG}" \
      --no-allow-unauthenticated --gpu 1 --gpu-type nvidia-l4 --no-gpu-zonal-redundancy \
      --cpu 4 --memory 16Gi --no-cpu-throttling --min-instances 0 --max-instances 1 --port 8080
    ;;
  probe)
    u="$(url gpu-hello)"
    [ -n "$u" ] || { echo "gpu-hello is not deployed" >&2; exit 1; }
    tok="$(gcloud auth print-identity-token)"
    for i in 1 2; do
      curl -sS -o /tmp/gpu-hello.$$ -w "request ${i}: %{http_code} in %{time_total}s\n" -H "Authorization: Bearer ${tok}" "$u/"
      cat /tmp/gpu-hello.$$; echo
    done
    rm -f /tmp/gpu-hello.$$
    echo "date: $(date -u +%Y-%m-%dT%H:%M:%SZ) region: ${REGION}"
    ;;
  delete)
    g run services delete gpu-hello --region "$REGION"
    ;;
  *) echo "usage: $0 deploy|probe|delete" >&2; exit 2 ;;
esac
