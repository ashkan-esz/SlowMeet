#!/bin/sh
set -eu

if [ "$(uname -s)" != "Linux" ]; then
  echo "The Go weak-network suite requires Linux user and network namespaces." >&2
  exit 2
fi

for required in unshare ip tc go; do
  if ! command -v "$required" >/dev/null 2>&1; then
    echo "The Go weak-network suite requires '$required'." >&2
    exit 2
  fi
done

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"

# Compile the tagged test binary before entering the disposable namespace:
# the toolchain never needs the soon-impaired network and the namespace
# lifetime stays short.
test_dir=$(mktemp -d)
cleanup() { rm -rf "$test_dir"; }
trap cleanup EXIT
go test -tags weaknet -race ./internal/media/ -c -o "$test_dir/weaknet.test"

# The qdisc is attached only to the loopback created inside this disposable
# network namespace; no physical or shared host interface is changed. The
# guard environment variable keeps the tagged tests from ever shaping a host
# interface when someone runs the binary directly.
inner='
  set -eu
  ip link set lo up
  export SLOWMEET_WEAKNET_NETNS=1
  exec "$1" -test.run "$2" -test.timeout 20m -test.v
'
run=${SLOWMEET_WEAKNET_RUN:-^TestWeakNet}

# SLOWMEET_WEAKNET_JOBS=N runs each selected test in a namespace of its own,
# up to N at once. Tests in one namespace share its shaped loopback, which is
# why a single namespace runs them one by one. Shaping results are CPU
# sensitive: keep N well under the core count.
jobs=${SLOWMEET_WEAKNET_JOBS:-1}
case $jobs in
  '' | *[!0-9]* | 0)
    echo "SLOWMEET_WEAKNET_JOBS must be a positive integer, got '$jobs'." >&2
    exit 2
    ;;
esac
# Listing runs no test and touches no network, so it happens out here. An
# empty list means the pattern matched nothing, which go test would report as
# a pass.
"$test_dir/weaknet.test" -test.list "$run" | grep '^Test' >"$test_dir/tests" || true
if [ ! -s "$test_dir/tests" ]; then
  echo "No test matches SLOWMEET_WEAKNET_RUN=$run." >&2
  exit 1
fi

if [ "$jobs" -eq 1 ]; then
  # No exec: the shell must survive so the EXIT trap removes $test_dir.
  # Output is teed to a file so that an all-skipped run can be detected.
  {
    unshare --user --map-root-user --net --fork --kill-child=TERM /bin/sh -c "$inner" sh "$test_dir/weaknet.test" "$run" 2>&1 || status=$?
    echo "${status:-0}" >"$test_dir/single.status"
  } | tee "$test_dir/single.log"
  status=$(cat "$test_dir/single.status")
  if [ "$status" -eq 0 ] && grep -q -- '--- SKIP' "$test_dir/single.log" && ! grep -q -- '--- PASS' "$test_dir/single.log"; then
    echo "FAIL: every test selected by SLOWMEET_WEAKNET_RUN=$run was skipped." >&2
    status=1
  fi
  exit "$status"
fi

mkdir "$test_dir/status"
export inner test_dir
# Each test writes its own exit code: the pipe into sed would hide it.
xargs -P "$jobs" -I '{}' /bin/sh -c '
  (
    unshare --user --map-root-user --net --fork --kill-child=TERM /bin/sh -c "$inner" sh "$test_dir/weaknet.test" "^$1\$" 2>&1
    echo "$?" >"$test_dir/status/$1"
  ) | tee "$test_dir/status/$1.log" | sed -u "s/^/[$1] /"
' sh '{}' <"$test_dir/tests"

failed=0
while read -r name; do
  code=$(cat "$test_dir/status/$name" 2>/dev/null || echo missing)
  if [ "$code" != 0 ]; then
    echo "FAIL $name (exit $code)" >&2
    failed=1
  elif grep -q -- '--- SKIP' "$test_dir/status/$name.log" && ! grep -q -- '--- PASS' "$test_dir/status/$name.log"; then
    echo "FAIL $name (every run was skipped)" >&2
    failed=1
  fi
done <"$test_dir/tests"
[ "$failed" -eq 0 ] && echo "PASS ($(wc -l <"$test_dir/tests") tests, $jobs at a time)"
exit "$failed"
