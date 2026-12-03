#!/usr/bin/env bash
# deploy/smoke.sh must pass for a healthy deploy when run by CI's deployer,
# which may not invoke private services (2026-12-03: every private /health
# was 403 and smoke failed). Private services are judged from
# `gcloud run services describe`; public ones still answer /health.
# Runs smoke.sh against a stub gcloud and curl.
#   bash deploy/test/smoke-private.sh
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gcloud" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  *"auth print-identity-token"*) echo tok ;;
  *"run services describe"*"value(status.url)"*) echo "https://$4.example" ;;
  *"run services describe"*"json"*)
    created=r2; [ "$4" = "${STALE:-}" ] && created=r3
    printf '{"status":{"latestCreatedRevisionName":"%s","latestReadyRevisionName":"r2","conditions":[{"type":"Ready","status":"True"}],"traffic":[{"revisionName":"r2","percent":100,"latestRevision":true}]}}\n' "$created" ;;
esac
exit 0
STUB
cat > "$tmp/bin/curl" <<'STUB'
#!/usr/bin/env bash
# Private services refuse the caller, as they did in CI.
for a in "$@"; do case "$a" in https://*) u="$a" ;; esac; done
case "$u" in
  https://api.example/*|https://briefing.example/*) printf '{"ok":true}\n200 0.1s\n' ;;
  *) printf '<h1>403 Forbidden</h1>\n403 0.1s\n' ;;
esac
STUB
chmod +x "$tmp/bin/gcloud" "$tmp/bin/curl"
smoke() { PATH="$tmp/bin:$PATH" PROJECT_ID=p STALE="${1:-}" bash "$root/deploy/smoke.sh" > "$tmp/out" 2>&1; }
fail() { echo "FAIL: $*" >&2; cat "$tmp/out" >&2; exit 1; }

smoke || fail "healthy deploy failed smoke"
grep -q "ok    embedder" "$tmp/out" || fail "embedder not checked"
grep -q "ok    api /health" "$tmp/out" || fail "api not checked over HTTP"

# A new embedder revision that never became ready must fail.
smoke embedder && fail "a revision that is not ready passed"
grep -q "FAIL  embedder" "$tmp/out" || fail "embedder failure not named"
echo "PASS smoke-private"
