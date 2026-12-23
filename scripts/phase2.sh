#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
STORE_A_TOKEN="${STORE_A_TOKEN:-demo-store-a}"
STORE_B_TOKEN="${STORE_B_TOKEN:-demo-store-b}"

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing $1" >&2; exit 1; }; }
need curl
need python3
need docker

submit() {
  local key="$1"
  curl -fsS -X POST "$BASE_URL/v1/jobs" \
    -H "Authorization: Bearer $STORE_A_TOKEN" \
    -H "Content-Type: application/json" \
    -H "Idempotency-Key: $key" \
    -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-02"}'
}

job_id_of() { python3 -c 'import json,sys; print(json.load(sys.stdin)["job_id"])'; }
status_of() {
  curl -fsS "$BASE_URL/v1/jobs/$1" -H "Authorization: Bearer $STORE_A_TOKEN" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["status"])'
}

wait_status() {
  local id="$1" want="$2" n="${3:-40}"
  local status=""
  for _ in $(seq 1 "$n"); do
    status=$(status_of "$id")
    if [[ "$status" == "$want" ]]; then
      echo "$status"
      return 0
    fi
    if [[ "$status" == "failed" && "$want" != "failed" ]]; then
      echo "job $id failed while waiting for $want" >&2
      return 1
    fi
    sleep 1
  done
  echo "job $id status=$status, want $want" >&2
  return 1
}

echo "== concurrent duplicate submission =="
key="phase2-concurrent-$(date +%s)"
tmpdir=$(mktemp -d)
for i in 1 2 3 4 5 6; do
  submit "$key" >"$tmpdir/$i.json" &
done
wait
python3 - "$tmpdir" <<'PY'
import json,sys,glob
ids=set()
for path in glob.glob(sys.argv[1]+"/*.json"):
    ids.add(json.load(open(path))["job_id"])
if len(ids)!=1:
    raise SystemExit(f"expected one job id, got {ids}")
print(next(iter(ids)))
PY
concurrent_id=$(python3 -c 'import json; print(json.load(open("'"$tmpdir"'/1.json"))["job_id"])')
wait_status "$concurrent_id" succeeded >/dev/null

echo "== cross-store isolation =="
code=$(curl -sS -o /tmp/phase2-other.json -w "%{http_code}" "$BASE_URL/v1/jobs/$concurrent_id" -H "Authorization: Bearer $STORE_B_TOKEN")
if [[ "$code" != "404" ]]; then
  echo "expected 404, got $code" >&2
  exit 1
fi

echo "== broker outage keeps accepted job =="
docker compose stop rabbitmq >/dev/null
outage_body=$(submit "phase2-outage-$(date +%s)")
outage_id=$(job_id_of <<<"$outage_body")
sleep 2
status=$(status_of "$outage_id")
if [[ "$status" != "queued" && "$status" != "running" && "$status" != "retry_wait" ]]; then
  echo "unexpected status during outage: $status" >&2
  exit 1
fi
docker compose start rabbitmq >/dev/null
for i in $(seq 1 40); do
  if docker compose exec -T rabbitmq rabbitmq-diagnostics -q ping >/dev/null 2>&1; then
    break
  fi
  sleep 1
done
wait_status "$outage_id" succeeded 60 >/dev/null

echo "== kill worker before commit, recover after lease expiry =="
LEASE_SECONDS=5 WORKER_HOLD_POINT=before_commit WORKER_HOLD_SECONDS=20 docker compose up -d --force-recreate worker >/dev/null
sleep 2
hold_body=$(submit "phase2-hold-before-$(date +%s)")
hold_id=$(job_id_of <<<"$hold_body")
for i in $(seq 1 30); do
  if [[ "$(status_of "$hold_id")" == "running" ]]; then
    break
  fi
  sleep 1
done
docker compose kill worker >/dev/null
LEASE_SECONDS=5 docker compose up -d --force-recreate worker >/dev/null
wait_status "$hold_id" succeeded 40 >/dev/null

echo "== kill worker after commit before ACK does not duplicate result =="
LEASE_SECONDS=8 WORKER_HOLD_POINT=after_commit WORKER_HOLD_SECONDS=15 docker compose up -d --force-recreate worker >/dev/null
sleep 2
ack_body=$(submit "phase2-hold-after-$(date +%s)")
ack_id=$(job_id_of <<<"$ack_body")
wait_status "$ack_id" succeeded 30 >/dev/null
docker compose kill worker >/dev/null
docker compose up -d --force-recreate worker >/dev/null
sleep 3
results=$(docker compose exec -T postgres psql -U jobrelay -d jobrelay -tAc "SELECT COUNT(*) FROM job_results WHERE job_id='$ack_id'")
if [[ "$results" != "1" ]]; then
  echo "result count=$results, want 1" >&2
  exit 1
fi

echo "== permanent failure =="
MAX_CSV_ROWS=1 docker compose up -d --force-recreate worker >/dev/null
sleep 2
perm_body=$(submit "phase2-perm-$(date +%s)")
perm_id=$(job_id_of <<<"$perm_body")
wait_status "$perm_id" failed 30 >/dev/null

echo "== retry cap =="
WORKER_FORCE_TRANSIENT=1 MAX_ATTEMPTS=3 RETRY_BASE_MS=50 docker compose up -d --force-recreate worker >/dev/null
sleep 2
retry_body=$(submit "phase2-retry-$(date +%s)")
retry_id=$(job_id_of <<<"$retry_body")
wait_status "$retry_id" failed 40 >/dev/null
attempts=$(docker compose exec -T postgres psql -U jobrelay -d jobrelay -tAc "SELECT COUNT(*) FROM job_attempts WHERE job_id='$retry_id'")
if [[ "$attempts" -lt 3 ]]; then
  echo "attempts=$attempts, want at least 3" >&2
  exit 1
fi

echo "== restore default worker and show job trail =="
docker compose up -d --force-recreate worker >/dev/null
echo "concurrent_job=$concurrent_id"
echo "outage_job=$outage_id"
echo "recovered_job=$hold_id"
echo "ack_job=$ack_id"
echo "permanent_job=$perm_id"
echo "retry_job=$retry_id"
docker compose logs relay --no-color | grep -E "$outage_id|$hold_id|$retry_id" | tail -n 20 || true
docker compose logs worker --no-color | grep -E "$hold_id|$ack_id|$retry_id|leases_recovered|job_retry_scheduled" | tail -n 30 || true
docker compose exec -T postgres psql -U jobrelay -d jobrelay -c "SELECT id, status, attempt_no, last_error_code FROM jobs WHERE id IN ('$concurrent_id','$outage_id','$hold_id','$ack_id','$perm_id','$retry_id') ORDER BY created_at;"

echo "PHASE2 PASS"
