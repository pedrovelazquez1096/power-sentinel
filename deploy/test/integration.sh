#!/usr/bin/env bash
# End-to-end test of the whole outage sequence against the real images:
# heartbeats -> backend state machine -> UPS files -> NUT (upsc).
# Usage (from anywhere): bash deploy/test/integration.sh
# Needs docker (compose v2.24+), curl and free loopback port 18080; nothing is
# published on the LAN. Never run it on a host where the real stack is running.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."

ENV_FILE=deploy/.env
CREATED_ENV=0
BEAT_PID=""
FAILED=0

compose() {
  docker compose -p power-sentinel-test -f deploy/docker-compose.yml -f deploy/test/docker-compose.test.yml "$@"
}

log() { printf '[%s] %s\n' "$(date +%H:%M:%S)" "$*"; }

# ups <name>: the UPS status as reported by upsc, or its error text.
# upsc always prints "Init SSL without certificate database" on stderr; drop it.
ups() {
  compose exec -T nut upsc "$1@localhost" ups.status 2>&1 | grep -v 'Init SSL' | tr -d '\r' || true
}

beat() {
  curl -fsS -m 2 -X POST localhost:18080/api/heartbeat \
    -H 'Content-Type: application/json' -d '{"device_id":"TEST"}' >/dev/null 2>&1 || true
}

start_beats() {
  stop_beats
  ( while true; do beat; sleep 1; done ) &
  BEAT_PID=$!
  log "heartbeats started (pid $BEAT_PID)"
}

stop_beats() {
  if [ -n "$BEAT_PID" ]; then
    kill "$BEAT_PID" 2>/dev/null || true
    wait "$BEAT_PID" 2>/dev/null || true
    BEAT_PID=""
    log "heartbeats stopped"
  fi
}

fail() {
  FAILED=1
  log "FAIL: $*"
  stop_beats
  echo "----- backend logs (last 50) -----"
  compose logs --no-color --tail 50 backend || true
  echo "----- nut logs (last 50) -----"
  compose logs --no-color --tail 50 nut || true
  exit 1
}

cleanup() {
  local rc=$?
  stop_beats
  if [ "$rc" -ne 0 ] && [ "$FAILED" -eq 0 ]; then
    log "aborted (exit $rc)"
  fi
  log "tearing down"
  compose down -v --remove-orphans >/dev/null 2>&1 || true
  if [ "$CREATED_ENV" -eq 1 ]; then
    rm -f "$ENV_FILE"
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# wait_for <ups> <expected> <timeout_s>: poll every 1 s until the status equals <expected>.
wait_for() {
  local name=$1 expected=$2 timeout=$3 value="" deadline
  deadline=$(( $(date +%s) + timeout ))
  while :; do
    value=$(ups "$name")
    if [ "$value" = "$expected" ]; then
      log "ok: $name = '$value'"
      return 0
    fi
    if [ "$(date +%s)" -ge "$deadline" ]; then
      fail "$name: expected '$expected' within ${timeout}s, last value '$value'"
    fi
    sleep 1
  done
}

# expect_now <ups> <expected>: single check, no waiting.
expect_now() {
  local value
  value=$(ups "$1")
  [ "$value" = "$2" ] || fail "$1: expected '$2', got '$value'"
  log "ok: $1 = '$value'"
}

# wait_for_error <ups> <timeout_s>: poll until upsc reports the driver as gone.
wait_for_error() {
  local name=$1 timeout=$2 value="" deadline
  deadline=$(( $(date +%s) + timeout ))
  while :; do
    value=$(ups "$name")
    case "$value" in
      *"Data stale"* | *"Driver not connected"*)
        log "ok: $name -> '$value'"
        return 0 ;;
    esac
    if [ "$(date +%s)" -ge "$deadline" ]; then
      fail "$name: expected 'Data stale' or 'Driver not connected' within ${timeout}s, last value '$value'"
    fi
    sleep 1
  done
}

# wait_http <url> <substring> <timeout_s>: poll until the body contains <substring>.
wait_http() {
  local url=$1 want=$2 timeout=$3 body="" deadline
  deadline=$(( $(date +%s) + timeout ))
  while :; do
    body=$(curl -fsS -m 2 "$url" 2>&1 || true)
    case "$body" in
      *"$want"*)
        log "ok: $url contains '$want'"
        return 0 ;;
    esac
    if [ "$(date +%s)" -ge "$deadline" ]; then
      fail "$url: expected '$want' within ${timeout}s, last body '$body'"
    fi
    sleep 1
  done
}

if [ ! -e "$ENV_FILE" ]; then
  : > "$ENV_FILE"
  CREATED_ENV=1
  log "created empty $ENV_FILE (removed at exit)"
fi

log "cleaning up any previous power-sentinel-test stack"
compose down -v --remove-orphans >/dev/null 2>&1 || true

log "STEP 1: build and start the stack; heartbeats -> OL"
compose up -d --build
wait_http http://localhost:18080/healthz ok 60
start_beats
wait_for compute OL 60
wait_for storage OL 10
wait_http http://localhost:18080/api/status '"state":"ONLINE"' 15

log "STEP 2: stop heartbeats -> outage, both UPSes OB"
stop_beats
wait_for compute OB 15
wait_for storage OB 5

log "STEP 3: shutdown timer -> compute 'OB LB', storage still OB (fake-proxmox up)"
wait_for compute "OB LB" 20
expect_now storage OB

log "STEP 4: stop fake-proxmox -> storage 'OB LB'"
# -t 1: python as PID 1 ignores SIGTERM; don't wait the default 10 s for SIGKILL.
compose stop -t 1 fake-proxmox
wait_for storage "OB LB" 30

log "STEP 5: heartbeats resume -> both OL"
start_beats
wait_for compute OL 10
wait_for storage OL 10

log "STEP 6: backend stopped -> stale UPS files -> driver stopped; restart -> OL"
compose stop backend
wait_for_error compute 30
compose start backend
wait_for compute OL 30

log "STEP 7: status ONLINE and outage email logged"
wait_http http://localhost:18080/api/status '"state":"ONLINE"' 15
# Capture first: `logs | grep -q` would SIGPIPE `logs` and trip pipefail.
backend_logs=$(compose logs --no-color backend 2>&1 || true)
if ! grep -q 'Power outage detected' <<<"$backend_logs"; then
  fail "backend logs do not contain 'Power outage detected'"
fi
log "ok: backend logs contain 'Power outage detected'"

stop_beats
echo "INTEGRATION OK"
