package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "migrate")
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		log.Error("postgres", "err", err.Error())
		os.Exit(1)
	}
	defer pool.Close()

	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = "migrations"
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		log.Error("glob", "err", err.Error())
		os.Exit(1)
	}
	sort.Strings(files)
	rootDir, err := filepath.Abs(dir)
	if err != nil {
		log.Error("migrations_dir", "err", err.Error())
		os.Exit(1)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		log.Error("migrations_dir", "err", err.Error())
		os.Exit(1)
	}
	defer root.Close()
	for _, file := range files {
		abs, err := filepath.Abs(file)
		if err != nil {
			log.Error("read", "file", file, "err", err.Error())
			os.Exit(1)
		}
		rel, err := filepath.Rel(rootDir, abs)
		if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) || !strings.HasSuffix(rel, ".sql") {
			log.Error("read", "file", file, "err", "migration path is outside MIGRATIONS_DIR")
			os.Exit(1)
		}
		sql, err := root.ReadFile(rel)
		if err != nil {
			log.Error("read", "file", file, "err", err.Error())
			os.Exit(1)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			log.Error("apply", "file", file, "err", err.Error())
			os.Exit(1)
		}
		log.Info("applied", "file", file)
	}
}
