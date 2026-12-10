#!/bin/sh
set -eu

# Runs scripts/test-controlling-failover-e2e.js in a private user and network
# namespace: its tc filter only touches the namespace's own loopback.

if [ "$(uname -s)" != "Linux" ]; then
  echo "The controlling failover test requires Linux user and network namespaces." >&2
  exit 2
fi

for required in unshare ip tc node go; do
  if ! command -v "$required" >/dev/null 2>&1; then
    echo "The controlling failover test requires '$required'." >&2
    exit 2
  fi
done

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"

# Chrome gathers no TURN relay candidate on a loopback-only network, so the
# namespace also gets a dummy interface with a private address: the browser
# then has a "real" network to allocate its relay from, as it does outside.
exec unshare --user --map-root-user --net --fork --kill-child=TERM /bin/sh -c '
  set -eu
  ip link set lo up
  ip link add dummy0 type dummy
  ip addr add 10.99.0.1/24 dev dummy0
  ip link set dummy0 up
  export FAILOVER_E2E_NETNS=1
  exec node scripts/test-controlling-failover-e2e.js
'
