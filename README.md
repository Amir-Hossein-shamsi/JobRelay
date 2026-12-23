# JobRelay

JobRelay is a small reporting service for shops that already keep orders in PostgreSQL. A store asks for a CSV of sales or orders over a Jalali date range. The API accepts the request immediately, a worker builds the file, and only that store can download it.

The demo ships two local shops:

- **Nika Home** (`store-a`): Tehran home goods
- **Atlas Tools** (`store-b`): hardware

## Why this exists

A sales export looks simple until the file is large, the date window is wrong, or two shops share one database. JobRelay keeps that work off the request path:

1. The store sends a bounded report request.
2. The API stores the job and an outbox row in one PostgreSQL transaction.
3. A relay publishes the job to RabbitMQ.
4. A worker builds the CSV and writes the result.
5. The same store polls status and downloads the file.

That split matters when a report takes longer than an HTTP timeout, when a worker dies mid-job, or when a client retries the same click. The job id stays stable, the other store cannot read it, and a duplicate delivery does not create a second result.

Use JobRelay when you need:

- asynchronous CSV reports instead of a long blocking query
- store isolation from a bearer token, not from a form field
- Jalali business dates in `Asia/Tehran`
- a local stack you can run, break, and inspect

It is a local demo and portfolio system, not a hosted multi-tenant product.

## Stack

| Layer | Choice | Role |
|---|---|---|
| API, relay, worker | Go 1.26, Chi, pgx | HTTP, outbox publish, report execution |
| Database | PostgreSQL 16 | Orders, jobs, attempts, results, outbox |
| Queue | RabbitMQ 3.13 | Hands accepted jobs to workers |
| Web desk | Next.js 15, TypeScript | Manual request, status, download |
| Local runtime | Docker Compose | Postgres, RabbitMQ, migrate, seed, API, relay, worker |
| API docs | OpenAPI 3 + Swagger UI | Try the HTTP contract |
| Load check | k6 | Measure API rate separately from report completion |

The web desk talks only to the API. Date validation, store identity, and job lifecycle stay on the backend.

## Screenshots

The desk after a Nika Home week report. The form stays on the left. The selected job shows Queued, Running, Ready, then **Download CSV**.

![JobRelay report desk for Nika Home](docs/screenshots/desk-nika-home.png)

A finished sales CSV for Nika Home on `1404-10-01`. Pending order `NH-241001-104` is absent. Atlas Tools orders never appear.

![Nika Home sales CSV](docs/screenshots/sales-csv.png)

Swagger UI for the same API the desk uses.

![JobRelay Swagger UI](docs/screenshots/swagger.png)

## Demo data

Seed covers Jalali week `1404-10-01` through `1404-10-07`. Amounts are IRR.

Nika Home on `1404-10-01`:

| Order | Status | Amount |
|---|---|---|
| `NH-241001-101` | paid | 1,890,000 |
| `NH-241001-102` | paid | 640,000 |
| `NH-241001-103` | paid | 385,000 |
| `NH-241001-104` | pending | 2,150,000 |

A `sales_report` for `[1404-10-01, 1404-10-02)` therefore totals **2,915,000** IRR. A week sales report for `[1404-10-01, 1404-10-08)` includes the later Nika Home paid orders as well.

Atlas Tools has its own paid orders on the same days, including `AT-241001-501` for 4,750,000 IRR. Those rows stay out of Nika Home files.

## Local demo credentials

These values are for the isolated Compose stack only.

| Shop | Store id | Bearer token |
|---|---|---|
| Nika Home | `store-a` | `demo-store-a` |
| Atlas Tools | `store-b` | `demo-store-b` |

Limits used by the default Compose stack:

| Limit | Value |
|---|---|
| Request body | 4096 bytes |
| Date span | 93 days |
| CSV rows | 10000 |
| CSV size | 1048576 bytes |
| Job timeout | 15 seconds |
| Worker lease | 30 seconds |
| Open jobs | 100 |
| Max attempts | 3 |
| Retry base | 1000 ms |

API dates are Jalali strings such as `1404-10-01`. The interval is `[start, end)` in `Asia/Tehran`, then converted to UTC.

## Start the stack

If this shell sends traffic through `127.0.0.1:10808` and that proxy is not running, unset it first:

```bash
unset http_proxy https_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY all_proxy
docker compose up --build -d
```

This starts PostgreSQL, RabbitMQ, a one-shot migration, a one-shot seed, the API, the relay, and the worker. The API listens on `http://127.0.0.1:8080`. PostgreSQL is also published on `127.0.0.1:5432` for local imports.

Swagger UI: [http://127.0.0.1:8080/swagger/index.html](http://127.0.0.1:8080/swagger/index.html)  
OpenAPI spec: [http://127.0.0.1:8080/openapi.yaml](http://127.0.0.1:8080/openapi.yaml)

In Swagger UI, click **Authorize** and paste `demo-store-a` or `demo-store-b`.

## Web desk

Keep the Compose API running, then start the Next.js desk:

```bash
cd web
cp .env.example .env.local
npm install
npm run dev
```

Open [http://127.0.0.1:3000](http://127.0.0.1:3000). Choose Nika Home or Atlas Tools, request a Jalali date range, watch the job, and download the CSV when it is ready.

`GET /v1/jobs` lists the authenticated store’s jobs, newest first, with `limit` and `cursor`. The backend still runs without the web app.

## Smoke test

```bash
bash scripts/smoke.sh
```

The smoke test submits one Nika Home `sales_report` for `1404-10-01`, waits for `succeeded`, checks the CSV total `2915000`, replays the same idempotency key, rejects a reused key with different input, and confirms Atlas Tools receives `404`.

## Manual curl example

```bash
curl -sS -X POST http://127.0.0.1:8080/v1/jobs \
  -H "Authorization: Bearer demo-store-a" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-1" \
  -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-08"}'
```

Then poll `GET /v1/jobs/{id}` and download `GET /v1/jobs/{id}/result`.

`sales_report` includes paid orders only. `orders_report` includes every order in the range.

## Import orders from CSV or another database

Map each source column onto a JobRelay `orders` column in a YAML file such as `mappings/company-a.yaml`. Then load a CSV or bulk-read a source table.

```bash
export DATABASE_URL='postgres://jobrelay:jobrelay@127.0.0.1:5432/jobrelay?sslmode=disable'

go run ./cmd/import -mapping mappings/company-a.yaml -csv mappings/example-orders.csv

go run ./cmd/import -mapping mappings/company-a.yaml \
  -source-db "$THEIR_DATABASE_URL" \
  -source-table sales_orders
```

Use a read-only source account issued by the data owner. Re-importing the same `id` updates that order. Seed does not delete imported rows, except the old toy fixture ids.

The example CSV is a Nika Home POS export for Jalali day `1404-10-08`. After import, submit `sales_report` with `"start":"1404-10-08","end":"1404-10-09"` to include paid orders `NH-241008-171` (`1430000` IRR) and `NH-241008-173` (`2190000` IRR).

## Tests

```bash
go test ./...
```

Postgres integration tests run when `DATABASE_URL` is set:

```bash
DATABASE_URL='postgres://jobrelay:jobrelay@127.0.0.1:5432/jobrelay?sslmode=disable' go test ./internal/postgres -count=1
```

Failure and recovery checks:

```bash
bash scripts/phase2.sh
```

That script checks concurrent idempotent submit, cross-store 404, broker outage recovery, worker kill before commit, kill after commit before ACK, permanent failure, and the retry cap.

## Load test

Install k6, then run the local load script. It seeds status IDs and extra sales rows, raises `MAX_OPEN_JOBS` so backlog can be observed, warms up, then holds 100 and 200 HTTP requests/second for five minutes each.

```bash
bash scripts/load.sh
```

The mix is 80% `GET /v1/jobs/{id}` and 20% `POST /v1/jobs` with unique idempotency keys. Download and health endpoints are excluded. Results are written under `tests/load/results/`.

The measured 2026-12-23 run is recorded in `tests/load/RESULTS.md`. On that run the API held 100 and 200 HTTP RPS, and one worker completed about 20 reports/s, so backlog grew and needed about 5 minutes to drain. That run used an earlier toy seed. After a load run, `docker compose up --build -d` restores the Nika Home demo rows.
