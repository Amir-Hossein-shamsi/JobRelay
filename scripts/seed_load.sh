#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
STORE_A_TOKEN="${STORE_A_TOKEN:-demo-store-a}"
STATUS_COUNT="${STATUS_COUNT:-40}"
EXTRA_ORDERS="${EXTRA_ORDERS:-200}"
OUT_FILE="${OUT_FILE:-tests/load/status_ids.json}"

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing $1" >&2; exit 1; }; }
need curl
need python3
need docker

echo "== seed extra synthetic sales rows =="
docker compose exec -T postgres psql -U jobrelay -d jobrelay -v extra="$EXTRA_ORDERS" <<'SQL'
INSERT INTO orders (id, store_id, status, ordered_at, paid_at, total_amount, currency)
SELECT
  'load-a-' || g,
  'store-a',
  'paid',
  TIMESTAMPTZ '2025-12-21 21:00:00+00' + ((g % 20) || ' minutes')::interval,
  TIMESTAMPTZ '2025-12-21 21:00:00+00' + ((g % 20) || ' minutes')::interval,
  1000 + g,
  'IRR'
FROM generate_series(1, :extra) AS g
ON CONFLICT (id) DO NOTHING;
SQL

echo "== create succeeded jobs for GET /v1/jobs/{id} =="
ids=()
for i in $(seq 1 "$STATUS_COUNT"); do
  body=$(curl -fsS -X POST "$BASE_URL/v1/jobs" \
    -H "Authorization: Bearer $STORE_A_TOKEN" \
    -H "Content-Type: application/json" \
    -H "Idempotency-Key: load-seed-$i-$(date +%s)" \
    -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-02"}')
  id=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["job_id"])' <<<"$body")
  ids+=("$id")
done

for id in "${ids[@]}"; do
  status=""
  for _ in $(seq 1 40); do
    status=$(curl -fsS "$BASE_URL/v1/jobs/$id" -H "Authorization: Bearer $STORE_A_TOKEN" \
      | python3 -c 'import json,sys; print(json.load(sys.stdin)["status"])')
    if [[ "$status" == "succeeded" ]]; then
      break
    fi
    if [[ "$status" == "failed" ]]; then
      echo "seed job $id failed" >&2
      exit 1
    fi
    sleep 0.5
  done
  if [[ "$status" != "succeeded" ]]; then
    echo "seed job $id did not succeed" >&2
    exit 1
  fi
done

python3 - "$OUT_FILE" "${ids[@]}" <<'PY'
import json,sys
path=sys.argv[1]
ids=sys.argv[2:]
with open(path,'w') as f:
    json.dump(ids,f)
print(f"wrote {len(ids)} status ids to {path}")
PY

echo "orders=$(docker compose exec -T postgres psql -U jobrelay -d jobrelay -tAc "SELECT COUNT(*) FROM orders")"
echo "jobs=$(docker compose exec -T postgres psql -U jobrelay -d jobrelay -tAc "SELECT COUNT(*) FROM jobs")"
