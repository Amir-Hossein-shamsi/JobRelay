# JobRelay

JobRelay is a local reporting service for shops that already keep orders in PostgreSQL. A store asks for a CSV of sales or orders over a Jalali date range. The API accepts the request immediately, a worker builds the file in the background, and only that store can download it.

The demo ships two local shops that share one database:

- **Nika Home** (`store-a`): Tehran home goods
- **Atlas Tools** (`store-b`): hardware

## Why use this app

A sales export looks simple until the file is large, the date window is wrong, or two shops share one database. A blocking HTTP query then holds the request open, times out, or leaks another shop’s rows.

JobRelay keeps that work off the request path:

1. The store sends a bounded report request with a bearer token and an idempotency key.
2. The API stores the job and an outbox row in one PostgreSQL transaction.
3. A relay publishes the job to RabbitMQ.
4. A worker builds the CSV and writes the result.
5. The same store polls status and downloads the file.

That split matters when a report takes longer than an HTTP timeout, when a worker dies mid-job, or when a client retries the same click. The job id stays stable, the other store cannot read it, and a duplicate delivery does not create a second result.

Use JobRelay when you need:

- asynchronous CSV reports instead of a long blocking query
- store isolation from a bearer token, not from a form field
- Jalali business dates in `Asia/Tehran`
- paid-only sales files, separate from a full orders dump
- a local stack you can run, break, and inspect

It is a local demo and portfolio system, not a hosted multi-tenant product.

## Stack

| Layer | Choice | Why it is here |
|---|---|---|
| API, relay, worker, seed, import | Go 1.26 | Small binaries, clear process split, easy Compose images |
| HTTP router | Chi | Lightweight routing and middleware for the JSON API |
| Database driver | pgx | PostgreSQL access, transactions, and connection pooling |
| Database | PostgreSQL 16 | Orders, jobs, attempts, CSV results, and the outbox |
| Queue | RabbitMQ 3.13 | Hands accepted jobs to workers without blocking the API |
| Web desk | Next.js 15, TypeScript, React 19 | Manual request, status, and download in the browser |
| Local runtime | Docker Compose | Postgres, RabbitMQ, migrate, seed, API, relay, worker |
| API docs | OpenAPI 3 + Swagger UI | Try the HTTP contract without writing a client |
| Load check | k6 | Measure API rate separately from report completion |
| CSV import | YAML mapping + Go importer | Load another shop export or table into `orders` |

The web desk talks only to the API. Date validation, store identity, and job lifecycle stay on the backend. The backend still runs if the desk is stopped.

### How the pieces fit

```text
Browser desk / curl / Swagger
            |
            v
     Go API  ---- PostgreSQL (jobs + outbox + orders)
            |
            v
     Relay  ---- RabbitMQ
            |
            v
     Worker ---- PostgreSQL (CSV result)
```

`POST /v1/jobs` returns `202` with a job id. The client then calls `GET /v1/jobs/{id}` until the status is `succeeded` or `failed`, and downloads `GET /v1/jobs/{id}/result`.

## Screenshots

The desk after a Nika Home week report. The form stays on the left. The selected job shows Queued, Running, Ready, then **Download CSV**.

![JobRelay report desk for Nika Home](docs/screenshots/desk-nika-home.png)

A finished sales CSV for Nika Home on `1404-10-01`. Pending order `NH-241001-104` is absent. Atlas Tools orders never appear.

![Nika Home sales CSV](docs/screenshots/sales-csv.png)

Swagger UI for the same API the desk uses. Authorize with `demo-store-a` or `demo-store-b`, then submit, poll, and download.

![JobRelay Swagger UI](docs/screenshots/swagger.png)

## What a store can request

| Kind | Rows included | Typical use |
|---|---|---|
| `sales_report` | Paid orders only | Daily or weekly sales close |
| `orders_report` | Every order in the range, including pending and cancelled | Operations review |

API dates are Jalali strings such as `1404-10-01`. The interval is `[start, end)` in `Asia/Tehran`, then converted to UTC. `end` is excluded, so a single day uses the next Jalali date as `end`.

`store_id` comes from the bearer token. A request body cannot choose another shop. Atlas Tools receives `404` for a Nika Home job id.

## Demo data

Seed covers Jalali week `1404-10-01` through `1404-10-07`. Amounts are IRR. Order ids look like a POS export: `NH-241001-101` for Nika Home, `AT-241001-501` for Atlas Tools.

Nika Home on `1404-10-01`:

| Order | Status | Amount |
|---|---|---|
| `NH-241001-101` | paid | 1,890,000 |
| `NH-241001-102` | paid | 640,000 |
| `NH-241001-103` | paid | 385,000 |
| `NH-241001-104` | pending | 2,150,000 |

A `sales_report` for `[1404-10-01, 1404-10-02)` therefore totals **2,915,000** IRR. The pending order stays out of the sales file and still appears in an `orders_report`.

Later Nika Home days include paid, pending, and cancelled rows, for example `NH-241002-113` (cancelled) and `NH-241004-132` (pending). A week sales report for `[1404-10-01, 1404-10-08)` includes the later paid orders as well.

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

The desk defaults to Nika Home and the week `[1404-10-01, 1404-10-08)`. `GET /v1/jobs` lists the authenticated store’s jobs, newest first, with `limit` and `cursor`.

## Smoke test

```bash
bash scripts/smoke.sh
```

The smoke test submits one Nika Home `sales_report` for `1404-10-01`, waits for `succeeded`, checks the CSV total `2915000`, replays the same idempotency key, rejects a reused key with different input, and confirms Atlas Tools receives `404`. It also checks that `NH-241001-101` is present and that `NH-241001-104` and `AT-241001-501` are absent.

## Manual curl example

```bash
curl -sS -X POST http://127.0.0.1:8080/v1/jobs \
  -H "Authorization: Bearer demo-store-a" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-1" \
  -d '{"kind":"sales_report","start":"1404-10-01","end":"1404-10-08"}'
```

Then poll `GET /v1/jobs/{id}` and download `GET /v1/jobs/{id}/result`.

A successful day sales file looks like:

```csv
order_id,paid_at,total_amount,currency
NH-241001-101,2025-12-22T06:30:00Z,1890000,IRR
NH-241001-102,2025-12-22T08:30:00Z,640000,IRR
NH-241001-103,2025-12-22T13:30:00Z,385000,IRR
```

## Import orders from CSV or another database

Map each source column onto a JobRelay `orders` column in a YAML file such as `mappings/company-a.yaml`. Then load a CSV or bulk-read a source table.

```bash
export DATABASE_URL='postgres://jobrelay:jobrelay@127.0.0.1:5432/jobrelay?sslmode=disable'

go run ./cmd/import -mapping mappings/company-a.yaml -csv mappings/example-orders.csv

go run ./cmd/import -mapping mappings/company-a.yaml \
  -source-db "$THEIR_DATABASE_URL" \
  -source-table sales_orders
```

Use a read-only source account issued by the data owner. Re-importing the same `id` updates that order. Seed does not delete imported rows, except leftover sample ids from earlier fixtures.

The example CSV is a Nika Home POS export for Jalali day `1404-10-08`:

```csv
OrderNo,PayState,CreatedOn,PaidOn,Amount,Curr,Ignored
NH-241008-171,completed,2025-12-29T07:40:00Z,2025-12-29T07:55:00Z,1430000,IRR,pos-export
NH-241008-172,waiting,2025-12-29T11:10:00Z,,760000,IRR,pos-export
NH-241008-173,completed,2025-12-29T15:20:00Z,2025-12-29T15:28:00Z,2190000,IRR,pos-export
NH-241008-174,cancelled,2025-12-29T18:05:00Z,,510000,IRR,pos-export
```

After import, submit `sales_report` with `"start":"1404-10-08","end":"1404-10-09"` to include paid orders `NH-241008-171` (`1430000` IRR) and `NH-241008-173` (`2190000` IRR).

## Repository layout

| Path | Role |
|---|---|
| `cmd/api` | HTTP API |
| `cmd/relay` | Publishes outbox rows to RabbitMQ |
| `cmd/worker` | Builds CSV files |
| `cmd/seed` | Loads Nika Home and Atlas Tools demo orders |
| `cmd/import` | Maps an external CSV or table into `orders` |
| `cmd/migrate` | Applies SQL migrations |
| `internal/` | Auth, jobs, reports, Postgres, RabbitMQ, ingest |
| `web/` | Next.js report desk |
| `mappings/` | Example import mapping and POS CSV |
| `scripts/` | Smoke, recovery, and load checks |
| `docs/screenshots/` | README images |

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

The measured 2026-12-23 run is recorded in `tests/load/RESULTS.md`. On that run the API held 100 and 200 HTTP RPS, and one worker completed about 20 reports/s, so backlog grew and needed about 5 minutes to drain. That run used an earlier sample seed. After a load run, `docker compose up --build -d` restores the Nika Home demo rows.
