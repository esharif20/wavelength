#!/usr/bin/env bash
# deploy/pubsub.sh must leave a subscription listed in deploy/paused-subs.txt
# alone: on 2026-12-03 a CI run of pubsub.sh re-enabled embedder-push during
# an incident pause. Runs pubsub.sh against a stub gcloud that records calls.
#   bash deploy/test/pubsub-paused.sh
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gcloud" <<'STUB'
#!/usr/bin/env bash
echo "$*" >> "$GCLOUD_LOG"
case "$*" in
  *"projects describe"*) echo 123 ;;
  *"run services describe"*) echo "https://$4.example" ;;
esac
exit 0
STUB
chmod +x "$tmp/bin/gcloud"
run() { # paused-file-contents
  : > "$tmp/log"
  printf '%s' "$1" > "$tmp/paused"
  PATH="$tmp/bin:$PATH" GCLOUD_LOG="$tmp/log" PAUSED_SUBS="$tmp/paused" PROJECT_ID=p \
    bash "$root/deploy/pubsub.sh" 2>/dev/null
}
fail() { echo "FAIL: $*" >&2; exit 1; }
touches() { grep -E "subscriptions (update|create|add-iam-policy-binding|modify-push-config) $1( |$)" "$tmp/log" >/dev/null; }

run ""
touches embedder-push || fail "embedder-push not updated when nothing is paused"
# CI's deployer may not read or set subscription IAM (2026-12-03: every CI
# run failed here); the DLQ grant lives in bootstrap.sh.
grep -q "subscriptions add-iam-policy-binding" "$tmp/log" && fail "pubsub.sh changes subscription IAM"

run $'# incident 2026-12-03\nembedder-push\n'
touches embedder-push && fail "paused embedder-push was updated"
touches router-push || fail "router-push skipped though not paused"
touches api-matches || fail "api-matches skipped though not paused"
echo "PASS pubsub-paused"
