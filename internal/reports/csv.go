package reports

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type OrderRow struct {
	ID          string
	Status      string
	PaidAt      *time.Time
	OrderedAt   time.Time
	TotalAmount int64
	Currency    string
}

func SalesCSV(rows []OrderRow, maxRows, maxBytes int) (string, error) {
	filtered := make([]OrderRow, 0, len(rows))
	for _, row := range rows {
		if row.Status == "paid" && row.PaidAt != nil {
			filtered = append(filtered, row)
		}
	}
	return writeCSV([]string{"order_id", "paid_at", "total_amount", "currency"}, filtered, maxRows, maxBytes, func(row OrderRow) []string {
		return []string{csvSafe(row.ID), row.PaidAt.UTC().Format(time.RFC3339), strconv.FormatInt(row.TotalAmount, 10), csvSafe(row.Currency)}
	})
}

func OrdersCSV(rows []OrderRow, maxRows, maxBytes int) (string, error) {
	return writeCSV([]string{"order_id", "status", "ordered_at", "paid_at", "total_amount", "currency"}, rows, maxRows, maxBytes, func(row OrderRow) []string {
		paid := ""
		if row.PaidAt != nil {
			paid = row.PaidAt.UTC().Format(time.RFC3339)
		}
		return []string{csvSafe(row.ID), csvSafe(row.Status), row.OrderedAt.UTC().Format(time.RFC3339), paid, strconv.FormatInt(row.TotalAmount, 10), csvSafe(row.Currency)}
	})
}

func writeCSV(header []string, rows []OrderRow, maxRows, maxBytes int, encode func(OrderRow) []string) (string, error) {
	if len(rows) > maxRows {
		return "", fmt.Errorf("row limit exceeded")
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.Write(header); err != nil {
		return "", err
	}
	for _, row := range rows {
		if err := w.Write(encode(row)); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	out := b.String()
	if len(out) > maxBytes {
		return "", fmt.Errorf("csv byte limit exceeded")
	}
	return out, nil
}

func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + value
	default:
		return value
	}
}

func SumAmountColumn(csvText string) int64 {
	r := csv.NewReader(strings.NewReader(csvText))
	records, err := r.ReadAll()
	if err != nil || len(records) == 0 {
		return 0
	}
	amountIdx := -1
	for i, col := range records[0] {
		if col == "total_amount" {
			amountIdx = i
			break
		}
	}
	if amountIdx < 0 {
		return 0
	}
	var sum int64
	for _, rec := range records[1:] {
		n, _ := strconv.ParseInt(rec[amountIdx], 10, 64)
		sum += n
	}
	return sum
}
