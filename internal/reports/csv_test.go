package reports

import (
	"strings"
	"testing"
	"time"
)

func TestSalesCSVIncludesOnlyPaidOrdersAndExactTotals(t *testing.T) {
	paidAt := time.Date(2025, 12, 22, 8, 0, 0, 0, time.UTC)
	rows := []OrderRow{
		{ID: "a1", Status: "paid", PaidAt: &paidAt, TotalAmount: 10000, Currency: "IRR"},
		{ID: "a2", Status: "paid", PaidAt: &paidAt, TotalAmount: 5050, Currency: "IRR"},
		{ID: "a3", Status: "pending", TotalAmount: 7000, Currency: "IRR"},
	}
	csv, err := SalesCSV(rows, 100, 1<<20)
	if err != nil {
		t.Fatalf("SalesCSV: %v", err)
	}
	if !strings.Contains(csv, "order_id,paid_at,total_amount,currency") {
		t.Fatalf("missing header: %s", csv)
	}
	if strings.Contains(csv, "a3") {
		t.Fatalf("pending order leaked into sales CSV: %s", csv)
	}
	if got := SumAmountColumn(csv); got != 15050 {
		t.Fatalf("sales total = %d, want 15050", got)
	}
}

func TestOrdersCSVIncludesUnpaidOrders(t *testing.T) {
	paidAt := time.Date(2025, 12, 22, 8, 0, 0, 0, time.UTC)
	rows := []OrderRow{
		{ID: "a1", Status: "paid", PaidAt: &paidAt, TotalAmount: 10000, Currency: "IRR"},
		{ID: "a3", Status: "pending", TotalAmount: 7000, Currency: "IRR"},
	}
	csv, err := OrdersCSV(rows, 100, 1<<20)
	if err != nil {
		t.Fatalf("OrdersCSV: %v", err)
	}
	if !strings.Contains(csv, "a3,pending,") {
		t.Fatalf("orders CSV missing unpaid row: %s", csv)
	}
}

func TestOrdersCSVNeutralizesSpreadsheetFormulas(t *testing.T) {
	rows := []OrderRow{
		{ID: "=cmd|'/c calc'!A0", Status: "pending", TotalAmount: 7000, Currency: "IRR"},
	}
	csv, err := OrdersCSV(rows, 100, 1<<20)
	if err != nil {
		t.Fatalf("OrdersCSV: %v", err)
	}
	if !strings.Contains(csv, "'=cmd|'/c calc'!A0") {
		t.Fatalf("formula order id was not neutralized: %s", csv)
	}
}
