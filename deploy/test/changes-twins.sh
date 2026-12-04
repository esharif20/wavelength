#!/usr/bin/env bash
# deploy/changes.sh must redeploy every service that runs a rebuilt image:
# jobs-packer runs the api image and embedder-live the embedder's
# (2026-12-04: jobs-packer was never redeployed, so the company facts it
# fetches never existed live). Uses a throwaway git repo.
#   bash deploy/test/changes-twins.sh
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
git init -q .
git config user.email t@example.com && git config user.name t
mkdir -p deploy services/api services/embedder services/router
cp "$root/deploy/changes.sh" deploy/
for s in api embedder router; do echo "FROM scratch" > "services/$s/Dockerfile"; echo a > "services/$s/main.go"; done
git add -A && git commit -qm base
base="$(git rev-parse HEAD)"
check() { # want, changed files...
  want="$1"; shift
  for f in "$@"; do echo b >> "$f"; done
  git add -A && git commit -qm change
  got="$(bash deploy/changes.sh "$base" HEAD | sed -n 's/^services=//p')"
  base="$(git rev-parse HEAD)"
  [ "$got" = "$want" ] || { echo "changed $*: services '$got', want '$want'" >&2; exit 1; }
}
check "api jobs-packer" services/api/main.go
check "embedder embedder-live" services/embedder/main.go
check "router" services/router/main.go
echo "ok changes-twins"
