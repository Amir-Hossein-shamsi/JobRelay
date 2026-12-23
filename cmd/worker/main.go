package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"math/big"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/config"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/jobs"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/postgres"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/rabbitmq"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/reports"
	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "worker")
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err.Error())
		os.Exit(1)
	}
	if cfg.RabbitURL == "" {
		log.Error("config", "err", "RABBITMQ_URL is required")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("postgres", "err", err.Error())
		os.Exit(1)
	}
	defer store.Close()

	go recoverLoop(ctx, store, cfg, log)

	for {
		if ctx.Err() != nil {
			return
		}
		mq, deliveries, err := connectConsumer(cfg)
		if err != nil {
			log.Error("rabbitmq_consume", "err", err.Error())
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		consumeUntilClose(ctx, store, cfg, log, deliveries)
		mq.Close()
		if ctx.Err() != nil {
			return
		}
		log.Error("rabbitmq_consume", "err", "delivery channel closed")
		time.Sleep(2 * time.Second)
	}
}

func connectConsumer(cfg config.Config) (*rabbitmq.Client, <-chan amqp.Delivery, error) {
	mq, err := rabbitmq.Dial(cfg.RabbitURL)
	if err != nil {
		return nil, nil, err
	}
	deliveries, err := mq.Consume(cfg.Prefetch)
	if err != nil {
		mq.Close()
		return nil, nil, err
	}
	return mq, deliveries, nil
}

func consumeUntilClose(ctx context.Context, store *postgres.Store, cfg config.Config, log *slog.Logger, deliveries <-chan amqp.Delivery) {
	for {
		select {
		case <-ctx.Done():
			return
		case d, ok := <-deliveries:
			if !ok {
				return
			}
			handleDelivery(context.Background(), store, cfg, log, d)
		}
	}
}

func recoverLoop(ctx context.Context, store *postgres.Store, cfg config.Config, log *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := store.RecoverExpiredLeases(ctx, 10, cfg.MaxAttempts, func(attempt int) time.Duration {
				return retryDelay(cfg, attempt)
			})
			if err != nil && ctx.Err() == nil {
				log.Error("recovery_failed", "err", err.Error())
				continue
			}
			if n > 0 {
				log.Info("leases_recovered", "count", n)
			}
		}
	}
}

func handleDelivery(ctx context.Context, store *postgres.Store, cfg config.Config, log *slog.Logger, d amqp.Delivery) {
	started := time.Now()
	var msg rabbitmq.Message
	if err := json.Unmarshal(d.Body, &msg); err != nil {
		log.Error("malformed_message", "err", err.Error())
		_ = d.Reject(false)
		return
	}
	jobID, err := uuid.Parse(msg.JobID)
	if err != nil {
		_ = d.Reject(false)
		return
	}
	claim, err := store.ClaimJob(ctx, jobID, msg.AttemptNo, cfg.Lease)
	if err != nil {
		log.Error("claim_failed", "job_id", msg.JobID, "err", err.Error())
		time.Sleep(time.Second)
		_ = d.Nack(false, true)
		return
	}
	if claim.AlreadyDone {
		_ = d.Ack(false)
		log.Info("duplicate_or_stale_acked", "job_id", msg.JobID, "event_id", msg.EventID, "attempt", msg.AttemptNo)
		return
	}

	if os.Getenv("WORKER_FORCE_TRANSIENT") == "1" {
		finishTransient(ctx, store, cfg, log, d, jobID, claim, msg, "forced_transient", "forced transient failure")
		return
	}

	jobCtx, cancel := context.WithTimeout(ctx, cfg.JobTimeout)
	defer cancel()
	start, end, err := reports.ParseJalaliRange(claim.Job.Params.Start, claim.Job.Params.End)
	if err != nil {
		failPermanent(ctx, store, log, d, jobID, claim.Token, msg, "invalid_range", "stored job range is invalid")
		return
	}
	rows, err := store.ListOrders(jobCtx, claim.Job.StoreID, claim.Job.Kind, start, end, cfg.MaxCSVRows)
	if err != nil {
		log.Error("query_failed", "job_id", msg.JobID, "err", err.Error())
		finishTransient(ctx, store, cfg, log, d, jobID, claim, msg, "query_failed", "report query failed")
		return
	}
	var csv string
	if claim.Job.Kind == jobs.KindSales {
		csv, err = reports.SalesCSV(rows, cfg.MaxCSVRows, cfg.MaxCSVBytes)
	} else {
		csv, err = reports.OrdersCSV(rows, cfg.MaxCSVRows, cfg.MaxCSVBytes)
	}
	if err != nil {
		failPermanent(ctx, store, log, d, jobID, claim.Token, msg, "report_limit", "report exceeded configured limits")
		return
	}
	holdIfRequested("before_commit")
	if err := store.CompleteJob(ctx, jobID, claim.Token, csv); err != nil {
		log.Error("complete_failed", "job_id", msg.JobID, "err", err.Error())
		if err == postgres.ErrStaleLease {
			_ = d.Ack(false)
			return
		}
		time.Sleep(time.Second)
		_ = d.Nack(false, true)
		return
	}
	holdIfRequested("after_commit")
	if err := d.Ack(false); err != nil {
		log.Error("ack_failed", "job_id", msg.JobID, "err", err.Error())
		return
	}
	log.Info("job_finished", "job_id", msg.JobID, "event_id", msg.EventID, "attempt", msg.AttemptNo, "duration_ms", time.Since(started).Milliseconds())
}

func finishTransient(ctx context.Context, store *postgres.Store, cfg config.Config, log *slog.Logger, d amqp.Delivery, jobID uuid.UUID, claim postgres.ClaimResult, msg rabbitmq.Message, code, message string) {
	if !jobs.CanRetry(claim.Job.AttemptNo, cfg.MaxAttempts) {
		failPermanent(ctx, store, log, d, jobID, claim.Token, msg, code, message)
		return
	}
	available := time.Now().UTC().Add(retryDelay(cfg, claim.Job.AttemptNo))
	if err := store.ScheduleRetry(ctx, jobID, claim.Token, code, message, available); err != nil {
		log.Error("retry_schedule_failed", "job_id", msg.JobID, "err", err.Error())
		if err == postgres.ErrStaleLease {
			_ = d.Ack(false)
			return
		}
		time.Sleep(time.Second)
		_ = d.Nack(false, true)
		return
	}
	_ = d.Ack(false)
	log.Info("job_retry_scheduled", "job_id", msg.JobID, "event_id", msg.EventID, "attempt", claim.Job.AttemptNo, "error_code", code)
}

func failPermanent(ctx context.Context, store *postgres.Store, log *slog.Logger, d amqp.Delivery, jobID, token uuid.UUID, msg rabbitmq.Message, code, message string) {
	if err := store.FailJob(ctx, jobID, token, code, message); err != nil {
		log.Error("fail_persist_failed", "job_id", msg.JobID, "err", err.Error())
		if err == postgres.ErrStaleLease {
			_ = d.Ack(false)
			return
		}
		time.Sleep(time.Second)
		_ = d.Nack(false, true)
		return
	}
	_ = d.Ack(false)
	log.Info("job_failed", "job_id", msg.JobID, "event_id", msg.EventID, "attempt", msg.AttemptNo, "error_code", code)
}

func retryDelay(cfg config.Config, attempt int) time.Duration {
	jitter := time.Duration(0)
	if cfg.RetryBase > 0 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(cfg.RetryBase)+1))
		if err == nil {
			jitter = time.Duration(n.Int64())
		}
	}
	return jobs.RetryDelay(attempt, cfg.RetryBase, jitter)
}

func holdIfRequested(point string) {
	if os.Getenv("WORKER_HOLD_POINT") != point {
		return
	}
	seconds := 0
	if v := os.Getenv("WORKER_HOLD_SECONDS"); v != "" {
		for _, ch := range v {
			if ch < '0' || ch > '9' {
				return
			}
			seconds = seconds*10 + int(ch-'0')
		}
	}
	if seconds <= 0 {
		return
	}
	time.Sleep(time.Duration(seconds) * time.Second)
}
