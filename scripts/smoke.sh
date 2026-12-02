#!/bin/sh
set -eu

port="${SLOWMEET_SMOKE_PORT:-18080}"
config_dir="$(mktemp -d)"
server_pid=""
binary="${config_dir}/slowmeet-smoke"
log_file="${config_dir}/smoke.log"

cleanup() {
  if [ -n "$server_pid" ]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf -- "$config_dir"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# Build and run a real binary: `go run` does not forward signals to the child,
# so a killed smoke run could leave the server holding the port.
GOCACHE="${GOCACHE:-/tmp/slowmeet-gocache}" go build -o "$binary" .

HTTP_ADDR="127.0.0.1:${port}" \
CONFIG_FILE="${config_dir}/config.json" \
ADMIN_PASSWORD= \
"$binary" >"$log_file" 2>&1 &
server_pid=$!

ready=0
for _ in $(seq 1 50); do
  if curl -fsS "http://127.0.0.1:${port}/health" >/dev/null 2>&1; then
    ready=1
    break
  fi
  kill -0 "$server_pid" 2>/dev/null || { echo "SlowMeet exited early"; cat "$log_file"; exit 1; }
  sleep 0.2
done
if [ "$ready" -ne 1 ]; then
  echo "SlowMeet did not become healthy"
  cat "$log_file"
  exit 1
fi

curl -fsS "http://127.0.0.1:${port}/health" | grep -q '"status":"ok"'
curl -fsS "http://127.0.0.1:${port}/ready" | grep -q '"status":"ready"'
curl -fsS "http://127.0.0.1:${port}/config" | grep -q '"max_video_bitrate"'
curl -fsS "http://127.0.0.1:${port}/" | grep -q 'SlowMeet'
curl -fsS "http://127.0.0.1:${port}/admin.html" | grep -q 'id="network-title">Network health'
curl -fsS -I "http://127.0.0.1:${port}/admin" | grep -q '302'
echo "SlowMeet smoke test passed"
