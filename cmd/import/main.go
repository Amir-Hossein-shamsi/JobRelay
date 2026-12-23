package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/ingest"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "import")
	mappingPath := flag.String("mapping", "", "path to YAML column mapping")
	csvPath := flag.String("csv", "", "path to source CSV")
	sourceDB := flag.String("source-db", "", "read-only source database URL")
	sourceTable := flag.String("source-table", "", "source table name")
	databaseURL := flag.String("database-url", os.Getenv("DATABASE_URL"), "JobRelay Postgres URL")
	flag.Parse()

	if *mappingPath == "" || *databaseURL == "" {
		log.Error("usage", "err", "-mapping and DATABASE_URL or -database-url are required")
		os.Exit(1)
	}
	if (*csvPath == "") == (*sourceDB == "") {
		log.Error("usage", "err", "provide exactly one of -csv or -source-db")
		os.Exit(1)
	}
	if *sourceDB != "" && *sourceTable == "" {
		log.Error("usage", "err", "-source-table is required with -source-db")
		os.Exit(1)
	}

	mapping, err := ingest.LoadMapping(*mappingPath)
	if err != nil {
		log.Error("mapping", "err", err.Error())
		os.Exit(1)
	}

	ctx := context.Background()
	var sourceRows []map[string]string
	if *csvPath != "" {
		f, err := os.Open(*csvPath)
		if err != nil {
			log.Error("csv", "err", err.Error())
			os.Exit(1)
		}
		sourceRows, err = ingest.ReadCSV(f)
		f.Close()
		if err != nil {
			log.Error("csv", "err", err.Error())
			os.Exit(1)
		}
	} else {
		srcPool, err := pgxpool.New(ctx, *sourceDB)
		if err != nil {
			log.Error("source_db", "err", "could not connect to source database")
			os.Exit(1)
		}
		defer srcPool.Close()
		sourceRows, err = ingest.ReadSourceTable(ctx, srcPool, *sourceTable, ingest.SourceColumns(mapping))
		if err != nil {
			log.Error("source_table", "err", err.Error())
			os.Exit(1)
		}
	}

	orders := make([]ingest.Order, 0, len(sourceRows))
	for i, src := range sourceRows {
		order, err := ingest.TransformRow(mapping, src)
		if err != nil {
			log.Error("row", "index", i+1, "err", err.Error())
			os.Exit(1)
		}
		orders = append(orders, order)
	}

	dst, err := pgxpool.New(ctx, *databaseURL)
	if err != nil {
		log.Error("database", "err", "could not connect to JobRelay database")
		os.Exit(1)
	}
	defer dst.Close()
	if err := ingest.UpsertOrders(ctx, dst, orders); err != nil {
		log.Error("upsert", "err", err.Error())
		os.Exit(1)
	}
	fmt.Printf("imported %d orders\n", len(orders))
}
