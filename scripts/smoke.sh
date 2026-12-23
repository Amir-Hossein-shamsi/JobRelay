#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
STORE_A_TOKEN="${STORE_A_TOKEN:-demo-store-a}"
STORE_B_TOKEN="${STORE_B_TOKEN:-demo-store-b}"
IDEM_KEY="${IDEM_KEY:-smoke-sales-$(date +%s)}"

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "missing required command: $1" >&2
    exit 1
  }
}

need curl
need python3

echo "== wait for API readiness =="
for i in $(seq 1 60); do
  if curl -fsS "$BASE_URL/readyz" >/dev/null; then
    break
  fi
  if [[ "$i" -eq 60 ]]; then
    echo "API did not become ready" >&2
    exit 1
  fi
  sleep 2
done
curl -fsS "$BASE_URL/healthz"
echo

echo "== unauthenticated submit is rejected =="
unauth_code=$(curl -sS -o /tmp/jobrelay-unauth.json -w "%{http_code}" \
  -X POST "$BASE_URL/v1/jobs" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-02"}')
if [[ "$unauth_code" != "401" ]]; then
  echo "expected 401, got $unauth_code" >&2
  cat /tmp/jobrelay-unauth.json >&2
  exit 1
fi

echo "== submit sales_report for store-a =="
submit_body=$(curl -fsS -X POST "$BASE_URL/v1/jobs" \
  -H "Authorization: Bearer $STORE_A_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-02"}')
echo "$submit_body"
job_id=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["job_id"])' <<<"$submit_body")

echo "== replay same key returns the same job_id =="
replay_body=$(curl -fsS -X POST "$BASE_URL/v1/jobs" \
  -H "Authorization: Bearer $STORE_A_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-02"}')
replay_id=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["job_id"])' <<<"$replay_body")
if [[ "$replay_id" != "$job_id" ]]; then
  echo "idempotent replay changed job_id: $replay_id != $job_id" >&2
  exit 1
fi

echo "== same key with different input is rejected =="
conflict_code=$(curl -sS -o /tmp/jobrelay-conflict.json -w "%{http_code}" \
  -X POST "$BASE_URL/v1/jobs" \
  -H "Authorization: Bearer $STORE_A_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-03"}')
if [[ "$conflict_code" != "409" ]]; then
  echo "expected 409, got $conflict_code" >&2
  cat /tmp/jobrelay-conflict.json >&2
  exit 1
fi

echo "== poll until succeeded =="
status=""
for i in $(seq 1 40); do
  status_body=$(curl -fsS "$BASE_URL/v1/jobs/$job_id" -H "Authorization: Bearer $STORE_A_TOKEN")
  status=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["status"])' <<<"$status_body")
  echo "status=$status"
  if [[ "$status" == "succeeded" ]]; then
    break
  fi
  if [[ "$status" == "failed" ]]; then
    echo "$status_body" >&2
    exit 1
  fi
  sleep 1
done
if [[ "$status" != "succeeded" ]]; then
  echo "job did not succeed" >&2
  exit 1
fi

echo "== download CSV and check fixture total =="
csv=$(curl -fsS "$BASE_URL/v1/jobs/$job_id/result" -H "Authorization: Bearer $STORE_A_TOKEN")
echo "$csv"
total=$(printf '%s\n' "$csv" | python3 -c 'import csv,sys; rows=list(csv.DictReader(sys.stdin)); print(sum(int(r["total_amount"]) for r in rows))')
if [[ "$total" != "2915000" ]]; then
  echo "sales total = $total, want 2915000" >&2
  exit 1
fi
if grep -q "اطلس-14041001-501" <<<"$csv"; then
  echo "store-b order leaked into store-a CSV" >&2
  exit 1
fi
if grep -q "نیکا-14041001-104" <<<"$csv"; then
  echo "unpaid order leaked into sales CSV" >&2
  exit 1
fi
if ! grep -q "نیکا-14041001-101" <<<"$csv"; then
  echo "expected نیکا هوم order نیکا-14041001-101 in the sales CSV" >&2
  exit 1
fi

echo "== other store cannot read status or CSV =="
other_status=$(curl -sS -o /tmp/jobrelay-other-status.json -w "%{http_code}" \
  "$BASE_URL/v1/jobs/$job_id" -H "Authorization: Bearer $STORE_B_TOKEN")
other_result=$(curl -sS -o /tmp/jobrelay-other-result.json -w "%{http_code}" \
  "$BASE_URL/v1/jobs/$job_id/result" -H "Authorization: Bearer $STORE_B_TOKEN")
if [[ "$other_status" != "404" || "$other_result" != "404" ]]; then
  echo "cross-store access: status=$other_status result=$other_result" >&2
  exit 1
fi

echo "== prove RabbitMQ path from process logs =="
if command -v docker >/dev/null 2>&1; then
  relay_logs=$(docker compose logs relay --no-color)
  worker_logs=$(docker compose logs worker --no-color)
  if ! grep -q "outbox_published" <<<"$relay_logs"; then
    echo "relay did not log outbox_published" >&2
    echo "$relay_logs" >&2
    exit 1
  fi
  if ! grep -q "job_finished" <<<"$worker_logs"; then
    echo "worker did not log job_finished" >&2
    echo "$worker_logs" >&2
    exit 1
  fi
  if ! grep -q "$job_id" <<<"$relay_logs" || ! grep -q "$job_id" <<<"$worker_logs"; then
    echo "job_id $job_id missing from relay or worker logs" >&2
    exit 1
  fi
fi

echo "SMOKE PASS job_id=$job_id sales_total=$total"
