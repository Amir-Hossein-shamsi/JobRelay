package ingest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func UpsertOrders(ctx context.Context, pool *pgxpool.Pool, orders []Order) error {
	if len(orders) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, order := range orders {
		batch.Queue(`
			INSERT INTO orders (id, store_id, status, ordered_at, paid_at, total_amount, currency)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (id) DO UPDATE SET
				store_id = EXCLUDED.store_id,
				status = EXCLUDED.status,
				ordered_at = EXCLUDED.ordered_at,
				paid_at = EXCLUDED.paid_at,
				total_amount = EXCLUDED.total_amount,
				currency = EXCLUDED.currency
		`, order.ID, order.StoreID, order.Status, order.OrderedAt, order.PaidAt, order.TotalAmount, order.Currency)
	}
	br := pool.SendBatch(ctx, batch)
	defer br.Close()
	for range orders {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func ReadSourceTable(ctx context.Context, pool *pgxpool.Pool, table string, columns []string) ([]map[string]string, error) {
	if !ValidIdentifier(table) {
		return nil, fmt.Errorf("invalid source table %q", table)
	}
	quoted := make([]string, 0, len(columns))
	seen := map[string]struct{}{}
	for _, col := range columns {
		if col == "" {
			continue
		}
		if !ValidIdentifier(col) {
			return nil, fmt.Errorf("invalid source column %q", col)
		}
		if _, ok := seen[col]; ok {
			continue
		}
		seen[col] = struct{}{}
		quoted = append(quoted, pgx.Identifier{col}.Sanitize())
	}
	if len(quoted) == 0 {
		return nil, fmt.Errorf("no source columns to read")
	}
	sql := fmt.Sprintf("SELECT %s FROM %s", strings.Join(quoted, ", "), pgx.Identifier{table}.Sanitize())
	rows, err := pool.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []map[string]string
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make(map[string]string, len(columns))
		fields := rows.FieldDescriptions()
		for i, field := range fields {
			row[string(field.Name)] = stringify(values[i])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func stringify(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	case time.Time:
		return t.UTC().Format(time.RFC3339)
	default:
		return fmt.Sprint(t)
	}
}

func SourceColumns(m Mapping) []string {
	cols := make([]string, 0, len(m.Columns))
	for _, src := range m.Columns {
		cols = append(cols, src)
	}
	return cols
}
