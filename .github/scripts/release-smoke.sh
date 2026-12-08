#!/usr/bin/env bash
# Check a release binary: its version, the scanner (cgo), the lockfile commands
# and the embedded web UI. Run from the repository root.
#
# Usage: release-smoke.sh <binary> <version>
set -euo pipefail

bin=${1:?usage: release-smoke.sh <binary> <version>}
want=${2:?usage: release-smoke.sh <binary> <version>}
fixture=internal/lockfile/pnpm/testdata/workspace

fail() {
  echo "release-smoke: $*" >&2
  exit 1
}

got=$("$bin" version | tr -d '\r')
[ "$got" = "$want" ] || fail "version is $got, want $want"

out=$("$bin" scan "$fixture")
grep -q zod <<<"$out" || fail "scan did not find the zod import"

out=$("$bin" why react -dir "$fixture")
grep -q 'react@' <<<"$out" || fail "why did not find react"

log=$(mktemp)
"$bin" ui -no-open -dir "$fixture" >"$log" 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; cat "$log"; rm -f "$log"' EXIT

url=
for _ in $(seq 1 60); do
  url=$(grep -o 'http://127\.0\.0\.1:[0-9]*/#token=[0-9a-f]*' "$log" || true)
  [ -n "$url" ] && break
  sleep 0.5
done
[ -n "$url" ] || fail "the UI did not start"
base=${url%%/#token=*}
token=${url##*#token=}

page=$(curl -fsS "$base/")
grep -q '<div id="root">' <<<"$page" || fail "the web UI is not embedded"
script=$(grep -o 'src="[^"]*\.js"' <<<"$page" | head -n 1 | cut -d'"' -f2)
[ -n "$script" ] || fail "the page has no script"
script=${script#.}
curl -fsS -o /dev/null "$base/${script#/}" || fail "cannot load $script"

overview=$(curl -fsS -H "Authorization: Bearer $token" "$base/api/overview")
grep -q '"manager":"pnpm"' <<<"$overview" || fail "unexpected /api/overview"
code=$(curl -s -o /dev/null -w '%{http_code}' "$base/api/overview")
[ "$code" = 401 ] || fail "/api/overview without the token answered $code, want 401"

echo "release-smoke: ok"
