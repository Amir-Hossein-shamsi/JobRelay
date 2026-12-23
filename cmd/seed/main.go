package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/reports"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fixture struct {
	ID       string
	StoreID  string
	Status   string
	Day      string
	Hour     int
	Amount   int64
	PaidHour int
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "seed")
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

	_, err = pool.Exec(ctx, `
		DELETE FROM orders
		WHERE id IN ('a-paid-1','a-paid-2','a-pending-1','b-paid-1')
		   OR id LIKE 'load-a-%'
		   OR id LIKE 'imp-a-%'
		   OR id LIKE 'NH-%'
		   OR id LIKE 'AT-%'
	`)
	if err != nil {
		log.Error("cleanup", "err", err.Error())
		os.Exit(1)
	}

	rows := demoOrders()
	var daySales int64
	for _, row := range rows {
		start, _, err := reports.ParseJalaliRange(row.Day, nextDay(row.Day))
		if err != nil {
			log.Error("jalali", "day", row.Day, "err", err.Error())
			os.Exit(1)
		}
		orderedAt := start.Add(time.Duration(row.Hour) * time.Hour)
		var paidAt *time.Time
		if row.Status == "paid" {
			paid := start.Add(time.Duration(row.PaidHour) * time.Hour)
			paidAt = &paid
		}
		_, err = pool.Exec(ctx, `
			INSERT INTO orders (id, store_id, status, ordered_at, paid_at, total_amount, currency)
			VALUES ($1,$2,$3,$4,$5,$6,'IRR')
			ON CONFLICT (id) DO UPDATE SET
				store_id = EXCLUDED.store_id,
				status = EXCLUDED.status,
				ordered_at = EXCLUDED.ordered_at,
				paid_at = EXCLUDED.paid_at,
				total_amount = EXCLUDED.total_amount,
				currency = EXCLUDED.currency
		`, row.ID, row.StoreID, row.Status, orderedAt, paidAt, row.Amount)
		if err != nil {
			log.Error("insert", "id", row.ID, "err", err.Error())
			os.Exit(1)
		}
		if row.StoreID == "store-a" && row.Day == "1404-10-01" && row.Status == "paid" {
			daySales += row.Amount
		}
	}
	log.Info("seeded", "orders", len(rows), "nika_home_1404_10_01_sales", daySales)
}

func nextDay(day string) string {
	switch day {
	case "1404-10-01":
		return "1404-10-02"
	case "1404-10-02":
		return "1404-10-03"
	case "1404-10-03":
		return "1404-10-04"
	case "1404-10-04":
		return "1404-10-05"
	case "1404-10-05":
		return "1404-10-06"
	case "1404-10-06":
		return "1404-10-07"
	default:
		return "1404-10-08"
	}
}

func demoOrders() []fixture {
	return []fixture{
		// نیکا هوم، فروشگاه لوازم خانگی تهران
		{ID: "نیکا-14041001-101", StoreID: "store-a", Status: "paid", Day: "1404-10-01", Hour: 10, PaidHour: 10, Amount: 1890000},
		{ID: "نیکا-14041001-102", StoreID: "store-a", Status: "paid", Day: "1404-10-01", Hour: 12, PaidHour: 12, Amount: 640000},
		{ID: "نیکا-14041001-103", StoreID: "store-a", Status: "paid", Day: "1404-10-01", Hour: 16, PaidHour: 17, Amount: 385000},
		{ID: "نیکا-14041001-104", StoreID: "store-a", Status: "pending", Day: "1404-10-01", Hour: 18, Amount: 2150000},
		{ID: "نیکا-14041002-111", StoreID: "store-a", Status: "paid", Day: "1404-10-02", Hour: 11, PaidHour: 11, Amount: 980000},
		{ID: "نیکا-14041002-112", StoreID: "store-a", Status: "paid", Day: "1404-10-02", Hour: 15, PaidHour: 15, Amount: 1275000},
		{ID: "نیکا-14041002-113", StoreID: "store-a", Status: "cancelled", Day: "1404-10-02", Hour: 19, Amount: 450000},
		{ID: "نیکا-14041003-121", StoreID: "store-a", Status: "paid", Day: "1404-10-03", Hour: 9, PaidHour: 10, Amount: 2340000},
		{ID: "نیکا-14041003-122", StoreID: "store-a", Status: "paid", Day: "1404-10-03", Hour: 14, PaidHour: 14, Amount: 720000},
		{ID: "نیکا-14041004-131", StoreID: "store-a", Status: "paid", Day: "1404-10-04", Hour: 13, PaidHour: 13, Amount: 1560000},
		{ID: "نیکا-14041004-132", StoreID: "store-a", Status: "pending", Day: "1404-10-04", Hour: 17, Amount: 890000},
		{ID: "نیکا-14041005-141", StoreID: "store-a", Status: "paid", Day: "1404-10-05", Hour: 10, PaidHour: 10, Amount: 3120000},
		{ID: "نیکا-14041005-142", StoreID: "store-a", Status: "paid", Day: "1404-10-05", Hour: 18, PaidHour: 18, Amount: 540000},
		{ID: "نیکا-14041006-151", StoreID: "store-a", Status: "paid", Day: "1404-10-06", Hour: 12, PaidHour: 12, Amount: 1180000},
		{ID: "نیکا-14041007-161", StoreID: "store-a", Status: "paid", Day: "1404-10-07", Hour: 11, PaidHour: 11, Amount: 2670000},
		{ID: "نیکا-14041007-162", StoreID: "store-a", Status: "paid", Day: "1404-10-07", Hour: 16, PaidHour: 16, Amount: 805000},

		// اطلس ابزار، فروشگاه ابزارآلات جدا برای اثبات جدا بودن فروشگاه‌ها
		{ID: "اطلس-14041001-501", StoreID: "store-b", Status: "paid", Day: "1404-10-01", Hour: 9, PaidHour: 9, Amount: 4750000},
		{ID: "اطلس-14041001-502", StoreID: "store-b", Status: "paid", Day: "1404-10-01", Hour: 14, PaidHour: 14, Amount: 1320000},
		{ID: "اطلس-14041002-511", StoreID: "store-b", Status: "pending", Day: "1404-10-02", Hour: 16, Amount: 860000},
		{ID: "اطلس-14041003-521", StoreID: "store-b", Status: "paid", Day: "1404-10-03", Hour: 11, PaidHour: 12, Amount: 2980000},
		{ID: "اطلس-14041005-531", StoreID: "store-b", Status: "paid", Day: "1404-10-05", Hour: 15, PaidHour: 15, Amount: 1640000},
		{ID: "اطلس-14041007-541", StoreID: "store-b", Status: "cancelled", Day: "1404-10-07", Hour: 10, Amount: 990000},
	}
}
