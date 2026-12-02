#!/usr/bin/env bash
# Checks for scripts/netem.sh with a fake tc on PATH, so no qdisc is changed.
set -u

root="$(cd "$(dirname "$0")/.." && pwd)"
script="$root/scripts/netem.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
failures=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }

cat >"$tmp/bin/tc" <<EOF
#!/bin/sh
echo "tc \$*" >>"$tmp/tc.log"
exit 0
EOF
chmod +x "$tmp/bin/tc"

run_netem() {
  : >"$tmp/tc.log"
  PATH="$tmp/bin:$PATH" sh "$script" "$@" >"$tmp/out" 2>&1
}

# Without --duration the shaping is removed as soon as the script exits, so
# nothing could test under it: the run must be refused before touching tc.
run_netem --interface lo --scenario 500kbit
rc=$?
if [ "$rc" -ne 0 ] && ! grep -q 'qdisc replace' "$tmp/tc.log" && grep -q -- '--duration' "$tmp/out"; then
  pass "fixed scenario without --duration is refused before shaping"
else
  fail "fixed scenario without --duration is refused before shaping (rc=$rc)"
fi

# A fixed scenario with a hold time applies the profile and removes it on exit.
run_netem --interface lo --scenario 500kbit --duration 1
rc=$?
if [ "$rc" -eq 0 ] && grep -q 'netem rate 500kbit' "$tmp/tc.log" && grep -q 'qdisc del' "$tmp/tc.log"; then
  pass "fixed scenario with --duration applies and then removes the profile"
else
  fail "fixed scenario with --duration applies and then removes the profile (rc=$rc)"
fi

# The changing scenario still requires a duration.
run_netem --interface lo --scenario changing
rc=$?
if [ "$rc" -ne 0 ] && ! grep -q 'qdisc replace' "$tmp/tc.log"; then
  pass "changing scenario without --duration is refused"
else
  fail "changing scenario without --duration is refused (rc=$rc)"
fi

echo
if [ "$failures" -eq 0 ]; then
  echo "all netem checks passed"
else
  echo "$failures netem check(s) failed"
  exit 1
fi
