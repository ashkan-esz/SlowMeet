#!/bin/sh
set -eu

if [ "$(uname -s)" != "Linux" ]; then
  echo "The four-person mixed-quality room test requires Linux user and network namespaces." >&2
  exit 2
fi

for required in unshare ip tc node; do
  if ! command -v "$required" >/dev/null 2>&1; then
    echo "The four-person mixed-quality room test requires '$required'." >&2
    exit 2
  fi
done

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"

# The qdisc is attached only to the loopback created inside this disposable
# network namespace; no physical or shared host interface is changed.
inner='
  set -eu
  ip link set lo up
  unset MEDIA_E2E_FOUR_RECONNECT_GRACE
  export MEDIA_E2E_FOUR_NETNS=1
  # All four participants run on Chromium here unless the caller asks for
  # MEDIA_E2E_FOUR_ENGINES=mixed: the mixed-quality dimension is what this
  # runner exercises, and four Chromium browsers are lighter than two of
  # each. Host runs keep the mixed engines.
  export MEDIA_E2E_FOUR_ENGINES="${MEDIA_E2E_FOUR_ENGINES:-chromium}"
  # Firefox gathers only the address of its default route here ("use only
  # default local addresses", even with media.peerconnection.ice.
  # default_address_only off), and the namespace has none ("failed to find
  # default addresses"): no candidate at all. A default route over loopback
  # does not help (it is a local route, with no source address). A dummy
  # interface does: its address becomes the Firefox host candidate, and
  # traffic between it and 127.0.0.1 (the SFU) is local, so it still crosses
  # lo and its port classifiers.
  if [ "$MEDIA_E2E_FOUR_ENGINES" != chromium ]; then
    ip link add dummy0 type dummy
    ip addr add 10.77.0.1/24 dev dummy0
    ip link set dummy0 up
    ip route add default dev dummy0
  fi
  exec node scripts/test-four-person-e2e.js
'

# MEDIA_E2E_FOUR_JOBS=N splits the selection into N shards
# (MEDIA_E2E_FOUR_SHARD=i/N), each in a namespace of its own with its own
# server, room and loopback, all at once. Impairment scenarios are CPU
# sensitive: keep N well under the core count (four browsers per shard).
jobs=${MEDIA_E2E_FOUR_JOBS:-1}
case $jobs in
  '' | *[!0-9]* | 0)
    echo "MEDIA_E2E_FOUR_JOBS must be a positive integer, got '$jobs'." >&2
    exit 2
    ;;
esac
if [ "$jobs" -eq 1 ]; then
  exec unshare --user --map-root-user --net --fork --kill-child=TERM /bin/sh -c "$inner"
fi
if [ -n "${MEDIA_E2E_FOUR_SHARD:-}" ]; then
  echo "Set MEDIA_E2E_FOUR_JOBS or MEDIA_E2E_FOUR_SHARD, not both." >&2
  exit 2
fi

status_dir=$(mktemp -d)
trap 'rm -rf "$status_dir"' EXIT
shard=1
while [ "$shard" -le "$jobs" ]; do
  (
    set +e
    MEDIA_E2E_FOUR_SHARD="$shard/$jobs" \
      unshare --user --map-root-user --net --fork --kill-child=TERM /bin/sh -c "$inner" 2>&1
    echo "$?" >"$status_dir/$shard"
  ) | sed -u "s/^/[shard $shard\/$jobs] /" &
  shard=$((shard + 1))
done
wait

failed=0
shard=1
while [ "$shard" -le "$jobs" ]; do
  code=$(cat "$status_dir/$shard" 2>/dev/null || echo missing)
  if [ "$code" != 0 ]; then
    echo "shard $shard/$jobs failed (exit $code)" >&2
    failed=1
  fi
  shard=$((shard + 1))
done
exit "$failed"
