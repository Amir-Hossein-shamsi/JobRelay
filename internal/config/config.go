package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	RabbitURL    string
	StoreAToken  string
	StoreBToken  string
	MaxBodyBytes int64
	MaxCSVRows   int
	MaxCSVBytes  int
	JobTimeout   time.Duration
	Lease        time.Duration
	Prefetch     int
	MaxOpenJobs  int
	MaxAttempts  int
	RetryBase    time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:     getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		RabbitURL:    os.Getenv("RABBITMQ_URL"),
		StoreAToken:  os.Getenv("STORE_A_TOKEN"),
		StoreBToken:  os.Getenv("STORE_B_TOKEN"),
		MaxBodyBytes: int64(getenvInt("MAX_BODY_BYTES", 4096)),
		MaxCSVRows:   getenvInt("MAX_CSV_ROWS", 10000),
		MaxCSVBytes:  getenvInt("MAX_CSV_BYTES", 1<<20),
		JobTimeout:   time.Duration(getenvInt("JOB_TIMEOUT_SECONDS", 15)) * time.Second,
		Lease:        time.Duration(getenvInt("LEASE_SECONDS", 30)) * time.Second,
		Prefetch:     getenvInt("WORKER_PREFETCH", 4),
		MaxOpenJobs:  getenvInt("MAX_OPEN_JOBS", 100),
		MaxAttempts:  getenvInt("MAX_ATTEMPTS", 3),
		RetryBase:    time.Duration(getenvInt("RETRY_BASE_MS", 1000)) * time.Millisecond,
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	return cfg, nil
}

func (c Config) RequireStoreTokens() error {
	if c.StoreAToken == "" || c.StoreBToken == "" {
		return fmt.Errorf("STORE_A_TOKEN and STORE_B_TOKEN are required")
	}
	if c.StoreAToken == c.StoreBToken {
		return fmt.Errorf("STORE_A_TOKEN and STORE_B_TOKEN must be different")
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
