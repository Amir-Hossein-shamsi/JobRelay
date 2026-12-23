package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/config"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/postgres"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/rabbitmq"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "relay")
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

	var mq *rabbitmq.Client
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if mq != nil {
				mq.Close()
			}
			return
		case <-ticker.C:
			if mq == nil {
				mq, err = rabbitmq.Dial(cfg.RabbitURL)
				if err != nil {
					log.Error("rabbitmq_dial", "err", err.Error())
					mq = nil
					continue
				}
			}
			if err := publishBatch(ctx, store, mq, cfg.Lease, log); err != nil {
				log.Error("rabbitmq_publish_loop", "err", err.Error())
				mq.Close()
				mq = nil
			}
		}
	}
}

func publishBatch(ctx context.Context, store *postgres.Store, mq *rabbitmq.Client, lease time.Duration, log *slog.Logger) error {
	events, err := store.ClaimOutboxBatch(ctx, 10, lease)
	if err != nil {
		log.Error("outbox_claim_failed", "err", err.Error())
		return nil
	}
	for _, ev := range events {
		pubCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := mq.Publish(pubCtx, rabbitmq.Message{
			EventID:   ev.EventID.String(),
			JobID:     ev.JobID.String(),
			AttemptNo: ev.AttemptNo,
		})
		cancel()
		if err != nil {
			log.Error("publish_failed", "event_id", ev.EventID.String(), "job_id", ev.JobID.String(), "err", err.Error())
			_ = store.ReleaseOutboxLease(ctx, ev.EventID)
			return err
		}
		if err := store.MarkOutboxPublished(ctx, ev.EventID); err != nil {
			log.Error("outbox_mark_failed", "event_id", ev.EventID.String(), "err", err.Error())
			continue
		}
		log.Info("outbox_published", "event_id", ev.EventID.String(), "job_id", ev.JobID.String(), "attempt", ev.AttemptNo)
	}
	return nil
}
