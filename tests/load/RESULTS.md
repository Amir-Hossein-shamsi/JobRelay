# Phase 3 load results

Measured on 2026-12-23 against the local Compose stack. These are observed numbers, not the suggested gates.

## Environment

- Host: WSL2, Intel Core i9-10850K, 20 CPUs, 15 GiB RAM
- Load generator ran on the same host as the stack
- API / relay / worker replicas: 1 / 1 / 1
- PostgreSQL 16.6, RabbitMQ 3.13.7, k6 v0.57.0, Go 1.26.5
- Orders after seed: 207
- Status IDs seeded for GET: 40
- `MAX_OPEN_JOBS` raised to 100000 during the run so backlog could grow

## Load shape

- Warmup: 20 HTTP RPS for 30s
- Plateau: 100 HTTP RPS for 5 minutes
- Plateau: 200 HTTP RPS for 5 minutes
- Mix: 80% GET status, 20% POST with unique keys
- One request per iteration
- Download and health endpoints excluded

## HTTP results

| Metric | Observed |
|---|---|
| Iterations / HTTP requests | 90602 |
| Achieved overall rate | 143.82 req/s |
| Warmup / 100 / 200 plateaus | 20 / 100 / 200 iters/s, all completed |
| Dropped iterations | 0 |
| HTTP failures | 0 / 90602 |
| Contract failures | 0.00% |
| GET p95 | 1.4 ms |
| POST p95 | 7.38 ms |
| GET requests | 72510 |
| POST requests | 18092 |

Suggested HTTP gates were met: rate held, zero drops, failures under 1%, POST p95 under 250 ms, GET p95 under 150 ms.

## Processing and drain

- Jobs created in the load window: 18132, all later `succeeded`
- Open jobs when k6 stopped: 6006
- Open jobs after 207s of drain: 1886
- Drain completion rate in that window: about 19.9 jobs/s
- Last result committed at 18:21:03Z; k6 summary written at 18:16:02Z
- Approximate drain time: 301 seconds
- Open jobs after drain: 0

The 200 HTTP RPS plateau is not 200 completed reports per second. POST traffic at that plateau is about 40 jobs/s, while one worker completed about 20 jobs/s, so backlog grew.

## Verdict

- API capacity at 100 and 200 HTTP RPS: passed on this host
- End-to-end sustainable processing at the 200 HTTP RPS mix: failed, because queue/backlog grew and needed about 5 minutes to drain
- Bottleneck on this run: single worker completion rate, not API latency

Queue CSV sampling failed during this run because of an awk bug in `scripts/load.sh`. That sampler is fixed for later runs. Backlog numbers above come from the drain log and Postgres counts.
