#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
K6_BIN="${K6_BIN:-k6}"
RESULT_DIR="${RESULT_DIR:-tests/load/results}"
mkdir -p "$RESULT_DIR"

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing $1" >&2; exit 1; }; }
need curl
need python3
need docker
if [[ ! -x "$K6_BIN" ]] && ! command -v "$K6_BIN" >/dev/null 2>&1; then
  echo "missing k6; set K6_BIN to the k6 binary" >&2
  exit 1
fi

echo "== raise open-job cap so backlog can be observed =="
MAX_OPEN_JOBS=100000 docker compose up -d --force-recreate api >/dev/null
for i in $(seq 1 40); do
  if curl -fsS "$BASE_URL/readyz" >/dev/null; then
    break
  fi
  sleep 1
done

bash scripts/seed_load.sh

sample_queue() {
  local out="$1"
  echo "ts,open_jobs,unpublished_outbox,oldest_unpublished_age_s,queued,running,retry_wait" >"$out"
  while true; do
    docker compose exec -T postgres psql -U jobrelay -d jobrelay -tAc "
      SELECT
        NOW() AT TIME ZONE 'utc',
        COUNT(*) FILTER (WHERE status IN ('queued','running','retry_wait')),
        (SELECT COUNT(*) FROM outbox WHERE published_at IS NULL),
        COALESCE((SELECT EXTRACT(EPOCH FROM (NOW() - MIN(available_at))) FROM outbox WHERE published_at IS NULL), 0),
        COUNT(*) FILTER (WHERE status='queued'),
        COUNT(*) FILTER (WHERE status='running'),
        COUNT(*) FILTER (WHERE status='retry_wait')
      FROM jobs;
    " | awk -F'|' '{for (i=1;i<=NF;i++) gsub(/^ +| +$/,"",$i); print $1","$2","$3","$4","$5","$6","$7}' >>"$out" || true
    sleep 5
  done
}

sample_queue "$RESULT_DIR/queue.csv" &
sampler_pid=$!
trap 'kill "$sampler_pid" >/dev/null 2>&1 || true' EXIT

echo "== k6 warmup + 100/200 RPS plateaus =="
set +e
"$K6_BIN" run \
  --summary-export "$RESULT_DIR/k6-summary.json" \
  -e BASE_URL="$BASE_URL" \
  -e STORE_A_TOKEN="${STORE_A_TOKEN:-demo-store-a}" \
  -e STATUS_IDS_FILE="$ROOT/tests/load/status_ids.json" \
  tests/load/jobs.js | tee "$RESULT_DIR/k6-stdout.txt"
k6_status=$?
set -e

kill "$sampler_pid" >/dev/null 2>&1 || true
trap - EXIT

echo "== drain after load stops =="
drain_start=$(date +%s)
open=1
for i in $(seq 1 900); do
  open=$(docker compose exec -T postgres psql -U jobrelay -d jobrelay -tAc "SELECT COUNT(*) FROM jobs WHERE status IN ('queued','running','retry_wait')")
  echo "drain_open_jobs=$open"
  if [[ "$open" == "0" ]]; then
    break
  fi
  sleep 1
done
drain_end=$(date +%s)
echo "drain_seconds=$((drain_end - drain_start))" | tee "$RESULT_DIR/drain.txt"
echo "drain_open_jobs=$open" | tee -a "$RESULT_DIR/drain.txt"

echo "== restore default open-job cap =="
docker compose up -d --force-recreate api >/dev/null

exit "$k6_status"
