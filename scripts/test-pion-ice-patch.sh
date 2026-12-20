#!/usr/bin/env bash
set -Eeuo pipefail

# Runs upstream pion/ice's own test suite against the patched copy in
# third_party/pion-ice (see third_party/README.md), together with the patch's
# guard tests (legacy_pair_test.go, nomination_follow_test.go,
# nomination_follow_wire_test.go, controlling_failover_test.go,
# remote_candidate_budget_test.go, duplicate_local_address_test.go,
# backup_keepalive_test.go, controlling_nomination_test.go,
# raw_udp_linux_test.go, raw_udp_batch_linux_test.go). The
# patched copy is vendored without upstream's tests, so they are taken from
# the Go module cache for the same upstream version and run in a temporary
# copy; nothing in the repo changes.
#
# Needs the upstream module in the cache:
#   go mod download github.com/pion/ice/v4@<version from third_party/README.md>
# Set PION_ICE_TEST_RACE=0 to skip the race detector (the suite takes about
# two minutes with it).

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PATCHED_DIR="$ROOT_DIR/third_party/pion-ice"
GO="${GO:-go}"

VERSION="$(sed -n 's/^## `pion-ice\/` — github.com\/pion\/ice\/v4 \(v[0-9][^,]*\),.*/\1/p' "$ROOT_DIR/third_party/README.md")"
if [[ -z "$VERSION" ]]; then
	echo "cannot read the upstream pion/ice version from third_party/README.md" >&2
	exit 1
fi

UPSTREAM_DIR="$("$GO" env GOMODCACHE)/github.com/pion/ice/v4@$VERSION"
if [[ ! -d "$UPSTREAM_DIR" ]]; then
	echo "upstream pion/ice $VERSION is not in the module cache; run:" >&2
	echo "  $GO mod download github.com/pion/ice/v4@$VERSION" >&2
	exit 1
fi

TEMP_DIR="$(mktemp -d)"
trap 'chmod -R u+w "$TEMP_DIR" && rm -rf "$TEMP_DIR"' EXIT

cp -R "$PATCHED_DIR/." "$TEMP_DIR/"
(
	cd "$UPSTREAM_DIR"
	find . \( -name '*_test.go' -o -type d -name testdata \) -prune -print
) | while read -r path; do
	mkdir -p "$TEMP_DIR/$(dirname "$path")"
	cp -R "$UPSTREAM_DIR/$path" "$TEMP_DIR/$path"
done
# Upstream's go.sum lists the test-only dependencies.
cp "$UPSTREAM_DIR/go.sum" "$TEMP_DIR/go.sum"
chmod -R u+w "$TEMP_DIR"

race=(-race)
if [[ "${PION_ICE_TEST_RACE:-1}" == "0" ]]; then
	race=()
fi

echo "pion/ice $VERSION upstream suite + SlowMeet patch guards"
cd "$TEMP_DIR"
# Extra arguments replace the default package list, e.g. -run Restart . or
# -count=10 -run TestName .
if [[ $# -eq 0 ]]; then
	# TestBindingRequestHandler is flaky upstream (v4.4.7 fails it about 3 runs
	# in 20 with -race, patch or not): its peer's checks can re-create a valid
	# pair before it asserts that Write fails.
	set -- -skip '^TestBindingRequestHandler$' ./...
fi
GOFLAGS=-mod=mod GOPROXY="${GOPROXY:-off}" "$GO" test "${race[@]}" -count=1 "$@"
