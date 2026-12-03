#!/usr/bin/env bash
# Check the deployed system.
#   PROJECT_ID=... bash deploy/smoke.sh          # GH-3: every deployed service answers /health
# (/health, not /healthz: Cloud Run's front end answers paths ending in z.)
#   PROJECT_ID=... bash deploy/smoke.sh --full   # GH-16: every service deployed and healthy,
#                                                #   push subscriptions point at them, hosting is live
# Public services answer GET /health. Private ones are judged from Cloud
# Run itself (Ready, the newest revision ready and serving 100%): CI's
# deployer may not invoke them, and every private /health was 403 from CI
# on 2026-12-03. SMOKE_PRIVATE_HTTP=1 also calls their /health with your
# gcloud identity token (needs roles/run.invoker; project Owners have it).
set -euo pipefail
cd "$(dirname "$0")/.."
source deploy/config.sh
full=false
[ "${1:-}" = "--full" ] && full=true

fail=0
ok() { printf '  ok    %s\n' "$*"; }
bad() { printf '  FAIL  %s\n' "$*"; fail=1; }
tok="$(gcloud auth print-identity-token 2>/dev/null || true)"

# ready <service>: Cloud Run reports it Ready, its newest revision is the
# ready one (a failed rollout leaves an older one serving), and that
# revision takes all traffic.
ready() {
  local why
  why="$(gcloud run services describe "$1" --project "$PROJECT_ID" --region "$REGION" --format json 2>/dev/null |
    python3 -c '
import json, sys
s = json.load(sys.stdin).get("status", {})
cond = {c.get("type"): c.get("status") for c in s.get("conditions", [])}
ready, created = s.get("latestReadyRevisionName"), s.get("latestCreatedRevisionName")
share = sum(t.get("percent", 0) for t in s.get("traffic", []) if t.get("latestRevision") or t.get("revisionName") == ready)
if cond.get("Ready") != "True": print("not Ready")
elif created != ready: print(f"newest revision {created} is not ready (serving {ready})")
elif share != 100: print(f"{ready} serves {share}%")
else: print("ok " + str(ready))
' 2>&1 || echo "describe failed")"
  if [[ "$why" == ok* ]]; then
    ok "$1 ${why#ok }"
  else
    bad "$1: ${why}"
  fi
}

healthz() { # service
  local u body code
  u="$(url "$1")"
  if [ -z "$u" ]; then
    $full && bad "$1: not deployed"
    return 1
  fi
  case " ${PUBLIC_SERVICES} " in
    *" $1 "*) ;;
    *) ready "$1"
       [ "${SMOKE_PRIVATE_HTTP:-}" = 1 ] || return 0 ;;
  esac
  # Only private services get the identity token: the public api treats a
  # bearer token as a Firebase ID token.
  local auth=()
  case " ${PUBLIC_SERVICES} " in *" $1 "*) ;; *) [ -n "$tok" ] && auth=(-H "Authorization: Bearer ${tok}") ;; esac
  # A cold GPU instance can take tens of seconds; CPU ones a few.
  body="$(curl -sS --max-time 180 -w '\n%{http_code} %{time_total}s' ${auth[@]+"${auth[@]}"} "$u/health" 2>&1 || true)"
  code="$(tail -n1 <<<"$body")"
  if [[ "$code" == 200* ]] && grep -q '"ok":[[:space:]]*true' <<<"$body"; then
    ok "$1 /health ${code#200 } ($u)"
  else
    bad "$1 /health: $(tr '\n' ' ' <<<"$body" | cut -c1-200)"
  fi
}

log "health"
seen=0
for s in ${CPU_SERVICES} briefing gpu-hello; do
  [ "$s" = gpu-hello ] && $full && continue
  healthz "$s" && seen=$((seen + 1)) || true
done
[ "$seen" -gt 0 ] || bad "no service is deployed in ${PROJECT_ID}/${REGION}"

if $full; then
  log "push subscriptions"
  check_sub() { # name expected-endpoint
    local got
    got="$(gcloud pubsub subscriptions describe "$1" --project "$PROJECT_ID" --format 'value(pushConfig.pushEndpoint)' 2>/dev/null || true)"
    [ -n "$2" ] && [ "$got" = "$2" ] && ok "$1 -> $got" || bad "$1 endpoint '${got}', want '$2'"
  }
  e="$(url embedder)"; r="$(url router)"; a="$(url api)"; i="$(url ingest)"
  check_sub embedder-push "${e:+${e}/push}"
  check_sub router-push "${r:+${r}/push}"
  check_sub api-matches "${a:+${a}/push/matches}"
  check_sub ingest-lab "${i:+${i}/push/lab-run}"
  t="$(url tailor)"
  check_sub api-job-vectors "${a:+${a}/push/job-vectors}"
  check_sub api-signals "${a:+${a}/push/signals}"
  check_sub tailor-push "${t:+${t}/push/tailor}"

  log "hosting"
  code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 30 "https://${HOSTING_SITE}.web.app/" || true)"
  [ "$code" = 200 ] && ok "https://${HOSTING_SITE}.web.app/ 200" || bad "hosting returned ${code}"
fi

[ "$fail" -eq 0 ] && log "smoke passed" || { log "smoke FAILED"; exit 1; }
