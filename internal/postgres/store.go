package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/jobs"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/reports"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

type Job struct {
	ID               uuid.UUID
	StoreID          string
	Kind             string
	Params           jobs.Request
	Status           string
	RequestHash      string
	IdempotencyKey   string
	AttemptNo        int
	LastErrorCode    string
	LastErrorMessage string
	CreatedAt        time.Time
}

type OutboxEvent struct {
	EventID   uuid.UUID
	JobID     uuid.UUID
	AttemptNo int
}

func Connect(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) InsertJobWithOutbox(ctx context.Context, storeID, idemKey string, req jobs.Request, hash string, maxOpenJobs int) (Job, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, false, err
	}
	defer tx.Rollback(ctx)

	existing, err := s.jobByIdempotencyTx(ctx, tx, storeID, idemKey)
	if err == nil {
		if existing.RequestHash != hash {
			return Job{}, false, ErrIdempotencyConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return Job{}, false, err
		}
		return existing, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, err
	}

	if maxOpenJobs > 0 {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(881100)`); err != nil {
			return Job{}, false, err
		}
		var open int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM jobs WHERE status IN ('queued','running','retry_wait')
		`).Scan(&open); err != nil {
			return Job{}, false, err
		}
		if open >= maxOpenJobs {
			return Job{}, false, ErrBacklogFull
		}
	}

	jobID := uuid.New()
	eventID := uuid.New()
	now := time.Now().UTC()
	params, err := json.Marshal(req)
	if err != nil {
		return Job{}, false, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO jobs (id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,1,$8,$8)
	`, jobID, storeID, req.Kind, params, jobs.StatusQueued, hash, idemKey, now)
	if err != nil {
		_ = tx.Rollback(ctx)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			existing, getErr := s.jobByIdempotency(ctx, storeID, idemKey)
			if getErr != nil {
				return Job{}, false, err
			}
			if existing.RequestHash != hash {
				return Job{}, false, ErrIdempotencyConflict
			}
			return existing, true, nil
		}
		return Job{}, false, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO outbox (event_id, job_id, attempt_no, available_at)
		VALUES ($1,$2,1,$3)
	`, eventID, jobID, now)
	if err != nil {
		return Job{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Job{}, false, err
	}
	return Job{ID: jobID, StoreID: storeID, Kind: req.Kind, Params: req, Status: jobs.StatusQueued, RequestHash: hash, IdempotencyKey: idemKey, AttemptNo: 1}, false, nil
}

func (s *Store) jobByIdempotency(ctx context.Context, storeID, idemKey string) (Job, error) {
	return s.scanJob(s.pool.QueryRow(ctx, `
		SELECT id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, COALESCE(last_error_code,''), COALESCE(last_error_message,'')
		FROM jobs WHERE store_id=$1 AND idempotency_key=$2
	`, storeID, idemKey))
}

func (s *Store) jobByIdempotencyTx(ctx context.Context, tx pgx.Tx, storeID, idemKey string) (Job, error) {
	return s.scanJob(tx.QueryRow(ctx, `
		SELECT id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, COALESCE(last_error_code,''), COALESCE(last_error_message,'')
		FROM jobs WHERE store_id=$1 AND idempotency_key=$2
	`, storeID, idemKey))
}

func (s *Store) GetJobForStore(ctx context.Context, storeID string, jobID uuid.UUID) (Job, error) {
	job, err := s.scanListedJob(s.pool.QueryRow(ctx, `
		SELECT id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, COALESCE(last_error_code,''), COALESCE(last_error_message,''), created_at
		FROM jobs WHERE id=$1 AND store_id=$2
	`, jobID, storeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	return job, err
}

type JobCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

func (s *Store) ListJobsForStore(ctx context.Context, storeID string, limit int, cursor *JobCursor) ([]Job, error) {
	if limit < 1 {
		limit = 1
	}
	var rows pgx.Rows
	var err error
	if cursor == nil {
		rows, err = s.pool.Query(ctx, `
			SELECT id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, COALESCE(last_error_code,''), COALESCE(last_error_message,''), created_at
			FROM jobs
			WHERE store_id=$1
			ORDER BY created_at DESC, id DESC
			LIMIT $2
		`, storeID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, COALESCE(last_error_code,''), COALESCE(last_error_message,''), created_at
			FROM jobs
			WHERE store_id=$1 AND (created_at, id) < ($2, $3)
			ORDER BY created_at DESC, id DESC
			LIMIT $4
		`, storeID, cursor.CreatedAt, cursor.ID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobsOut := make([]Job, 0, limit)
	for rows.Next() {
		job, scanErr := s.scanListedJob(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		jobsOut = append(jobsOut, job)
	}
	return jobsOut, rows.Err()
}

func (s *Store) GetResultForStore(ctx context.Context, storeID string, jobID uuid.UUID) (string, string, error) {
	job, err := s.GetJobForStore(ctx, storeID, jobID)
	if err != nil {
		return "", "", err
	}
	if job.Status != jobs.StatusSucceeded {
		return "", job.Status, ErrResultNotReady
	}
	var csv string
	err = s.pool.QueryRow(ctx, `SELECT csv FROM job_results WHERE job_id=$1`, jobID).Scan(&csv)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", job.Status, ErrResultNotReady
	}
	return csv, job.Status, err
}

func (s *Store) ClaimOutboxBatch(ctx context.Context, limit int, lease time.Duration) ([]OutboxEvent, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT event_id, job_id, attempt_no
		FROM outbox
		WHERE published_at IS NULL
		  AND available_at <= now()
		  AND (lease_until IS NULL OR lease_until < now())
		ORDER BY available_at
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, limit)
	if err != nil {
		return nil, err
	}
	var events []OutboxEvent
	var ids []uuid.UUID
	for rows.Next() {
		var ev OutboxEvent
		if err := rows.Scan(&ev.EventID, &ev.JobID, &ev.AttemptNo); err != nil {
			rows.Close()
			return nil, err
		}
		events = append(events, ev)
		ids = append(ids, ev.EventID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(ids) > 0 {
		_, err = tx.Exec(ctx, `UPDATE outbox SET lease_until = now() + $2::interval WHERE event_id = ANY($1)`, ids, fmt.Sprintf("%d seconds", int(lease.Seconds())))
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *Store) MarkOutboxPublished(ctx context.Context, eventID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE outbox SET published_at=now(), lease_until=NULL WHERE event_id=$1`, eventID)
	return err
}

func (s *Store) ReleaseOutboxLease(ctx context.Context, eventID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE outbox SET lease_until=NULL WHERE event_id=$1 AND published_at IS NULL`, eventID)
	return err
}

type ClaimResult struct {
	Job         Job
	Token       uuid.UUID
	AlreadyDone bool
}

func (s *Store) ClaimJob(ctx context.Context, jobID uuid.UUID, attemptNo int, lease time.Duration) (ClaimResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ClaimResult{}, err
	}
	defer tx.Rollback(ctx)

	job, err := s.scanJob(tx.QueryRow(ctx, `
		SELECT id, store_id, kind, params, status, request_hash, idempotency_key, attempt_no, COALESCE(last_error_code,''), COALESCE(last_error_message,'')
		FROM jobs WHERE id=$1 FOR UPDATE
	`, jobID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ClaimResult{}, ErrNotFound
	}
	if err != nil {
		return ClaimResult{}, err
	}
	if job.Status == jobs.StatusSucceeded || job.Status == jobs.StatusFailed || job.AttemptNo != attemptNo {
		if err := tx.Commit(ctx); err != nil {
			return ClaimResult{}, err
		}
		return ClaimResult{Job: job, AlreadyDone: true}, nil
	}
	if job.Status == jobs.StatusRunning {
		if err := tx.Commit(ctx); err != nil {
			return ClaimResult{}, err
		}
		return ClaimResult{Job: job, AlreadyDone: true}, nil
	}
	if job.Status != jobs.StatusQueued && job.Status != jobs.StatusRetryWait {
		if err := tx.Commit(ctx); err != nil {
			return ClaimResult{}, err
		}
		return ClaimResult{Job: job, AlreadyDone: true}, nil
	}

	token := uuid.New()
	_, err = tx.Exec(ctx, `
		UPDATE jobs
		SET status=$2, lease_token=$3, lease_until=now()+$4::interval, updated_at=now()
		WHERE id=$1
	`, jobID, jobs.StatusRunning, token, fmt.Sprintf("%d seconds", int(lease.Seconds())))
	if err != nil {
		return ClaimResult{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO job_attempts (job_id, attempt_no, started_at)
		VALUES ($1,$2,now())
		ON CONFLICT (job_id, attempt_no) DO NOTHING
	`, jobID, attemptNo)
	if err != nil {
		return ClaimResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ClaimResult{}, err
	}
	job.Status = jobs.StatusRunning
	return ClaimResult{Job: job, Token: token}, nil
}

func (s *Store) CompleteJob(ctx context.Context, jobID, token uuid.UUID, csv string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		UPDATE jobs
		SET status=$3, lease_token=NULL, lease_until=NULL, updated_at=now(), last_error_code=NULL, last_error_message=NULL
		WHERE id=$1 AND lease_token=$2 AND status=$4
	`, jobID, token, jobs.StatusSucceeded, jobs.StatusRunning)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrStaleLease
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO job_results (job_id, csv, byte_size, created_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (job_id) DO NOTHING
	`, jobID, csv, len(csv))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE job_attempts SET finished_at=now(), outcome='succeeded'
		WHERE job_id=$1 AND attempt_no=(SELECT attempt_no FROM jobs WHERE id=$1)
	`, jobID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) FailJob(ctx context.Context, jobID, token uuid.UUID, code, message string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		UPDATE jobs
		SET status=$3, lease_token=NULL, lease_until=NULL, updated_at=now(), last_error_code=$4, last_error_message=$5
		WHERE id=$1 AND lease_token=$2 AND status=$6
	`, jobID, token, jobs.StatusFailed, code, message, jobs.StatusRunning)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrStaleLease
	}
	_, err = tx.Exec(ctx, `
		UPDATE job_attempts SET finished_at=now(), outcome='failed', error_code=$2
		WHERE job_id=$1 AND attempt_no=(SELECT attempt_no FROM jobs WHERE id=$1)
	`, jobID, code)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ListOrders(ctx context.Context, storeID, kind string, start, end time.Time, limit int) ([]reports.OrderRow, error) {
	var rows pgx.Rows
	var err error
	if kind == jobs.KindSales {
		rows, err = s.pool.Query(ctx, `
			SELECT id, status, ordered_at, paid_at, total_amount, currency
			FROM orders
			WHERE store_id=$1 AND status='paid' AND paid_at >= $2 AND paid_at < $3
			ORDER BY paid_at, id
			LIMIT $4
		`, storeID, start, end, limit+1)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, status, ordered_at, paid_at, total_amount, currency
			FROM orders
			WHERE store_id=$1 AND ordered_at >= $2 AND ordered_at < $3
			ORDER BY ordered_at, id
			LIMIT $4
		`, storeID, start, end, limit+1)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []reports.OrderRow
	for rows.Next() {
		var row reports.OrderRow
		if err := rows.Scan(&row.ID, &row.Status, &row.OrderedAt, &row.PaidAt, &row.TotalAmount, &row.Currency); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) scanJob(row pgx.Row) (Job, error) {
	var job Job
	var params []byte
	err := row.Scan(&job.ID, &job.StoreID, &job.Kind, &params, &job.Status, &job.RequestHash, &job.IdempotencyKey, &job.AttemptNo, &job.LastErrorCode, &job.LastErrorMessage)
	if err != nil {
		return Job{}, err
	}
	if err := json.Unmarshal(params, &job.Params); err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Store) scanListedJob(row pgx.Row) (Job, error) {
	var job Job
	var params []byte
	err := row.Scan(&job.ID, &job.StoreID, &job.Kind, &params, &job.Status, &job.RequestHash, &job.IdempotencyKey, &job.AttemptNo, &job.LastErrorCode, &job.LastErrorMessage, &job.CreatedAt)
	if err != nil {
		return Job{}, err
	}
	if err := json.Unmarshal(params, &job.Params); err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Store) ScheduleRetry(ctx context.Context, jobID, token uuid.UUID, code, message string, availableAt time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var attempt int
	err = tx.QueryRow(ctx, `
		UPDATE jobs
		SET status=$3, attempt_no=attempt_no+1, lease_token=NULL, lease_until=NULL, updated_at=now(),
		    last_error_code=$4, last_error_message=$5
		WHERE id=$1 AND lease_token=$2 AND status=$6
		RETURNING attempt_no
	`, jobID, token, jobs.StatusRetryWait, code, message, jobs.StatusRunning).Scan(&attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleLease
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE job_attempts SET finished_at=now(), outcome='retry', error_code=$3
		WHERE job_id=$1 AND attempt_no=$2
	`, jobID, attempt-1, code)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO outbox (event_id, job_id, attempt_no, available_at)
		VALUES ($1,$2,$3,$4)
	`, uuid.New(), jobID, attempt, availableAt.UTC())
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) RecoverExpiredLeases(ctx context.Context, limit, maxAttempts int, nextDelay func(attempt int) time.Duration) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT id, attempt_no, lease_token
		FROM jobs
		WHERE status='running' AND lease_until IS NOT NULL AND lease_until < now()
		ORDER BY lease_until
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, limit)
	if err != nil {
		return 0, err
	}
	type expired struct {
		id      uuid.UUID
		attempt int
		token   uuid.UUID
	}
	var found []expired
	for rows.Next() {
		var item expired
		if err := rows.Scan(&item.id, &item.attempt, &item.token); err != nil {
			rows.Close()
			return 0, err
		}
		found = append(found, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	recovered := 0
	now := time.Now().UTC()
	for _, item := range found {
		_, err = tx.Exec(ctx, `
			UPDATE job_attempts SET finished_at=now(), outcome='lease_expired', error_code='lease_expired'
			WHERE job_id=$1 AND attempt_no=$2 AND finished_at IS NULL
		`, item.id, item.attempt)
		if err != nil {
			return 0, err
		}
		if !jobs.CanRetry(item.attempt, maxAttempts) {
			_, err = tx.Exec(ctx, `
				UPDATE jobs
				SET status=$2, lease_token=NULL, lease_until=NULL, updated_at=now(),
				    last_error_code='lease_expired', last_error_message='worker lease expired'
				WHERE id=$1 AND lease_token=$3 AND status=$4
			`, item.id, jobs.StatusFailed, item.token, jobs.StatusRunning)
			if err != nil {
				return 0, err
			}
			recovered++
			continue
		}
		nextAttempt := item.attempt + 1
		_, err = tx.Exec(ctx, `
			UPDATE jobs
			SET status=$2, attempt_no=$3, lease_token=NULL, lease_until=NULL, updated_at=now(),
			    last_error_code='lease_expired', last_error_message='worker lease expired'
			WHERE id=$1 AND lease_token=$4 AND status=$5
		`, item.id, jobs.StatusRetryWait, nextAttempt, item.token, jobs.StatusRunning)
		if err != nil {
			return 0, err
		}
		delay := time.Duration(0)
		if nextDelay != nil {
			delay = nextDelay(item.attempt)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO outbox (event_id, job_id, attempt_no, available_at)
			VALUES ($1,$2,$3,$4)
		`, uuid.New(), item.id, nextAttempt, now.Add(delay))
		if err != nil {
			return 0, err
		}
		recovered++
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return recovered, nil
}

func (s *Store) CountResults(ctx context.Context, jobID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM job_results WHERE job_id=$1`, jobID).Scan(&n)
	return n, err
}

var (
	ErrNotFound            = errors.New("not found")
	ErrResultNotReady      = errors.New("result not ready")
	ErrIdempotencyConflict = errors.New("idempotency conflict")
	ErrStaleLease          = errors.New("stale lease")
	ErrBacklogFull         = errors.New("backlog full")
)
