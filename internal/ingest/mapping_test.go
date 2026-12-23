package ingest

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadMappingRequiresCoreTargets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.yaml")
	if err := os.WriteFile(path, []byte("store_id: store-a\ncolumns:\n  id: OrderNo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadMapping(path)
	if err == nil {
		t.Fatal("expected missing required targets to fail")
	}
}

func TestTransformRowMapsAnySourceColumnAndStatus(t *testing.T) {
	m := Mapping{
		StoreID: "store-a",
		Defaults: Defaults{
			Currency: "IRR",
		},
		Columns: map[string]string{
			"id":           "OrderNo",
			"status":       "PayState",
			"ordered_at":   "CreatedOn",
			"paid_at":      "PaidOn",
			"total_amount": "Amount",
		},
		StatusMap: map[string]string{
			"completed": "paid",
		},
	}
	row, err := TransformRow(m, map[string]string{
		"OrderNo":   "ord-9",
		"PayState":  "completed",
		"CreatedOn": "2025-12-22T10:00:00Z",
		"PaidOn":    "2025-12-22T11:00:00Z",
		"Amount":    "2500",
		"Ignored":   "extra",
	})
	if err != nil {
		t.Fatal(err)
	}
	if row.ID != "ord-9" || row.StoreID != "store-a" || row.Status != "paid" {
		t.Fatalf("got %+v", row)
	}
	if row.TotalAmount != 2500 || row.Currency != "IRR" {
		t.Fatalf("amount/currency %+v", row)
	}
	if row.PaidAt == nil || !row.PaidAt.Equal(time.Date(2025, 12, 22, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("paid_at %+v", row.PaidAt)
	}
}

func TestTransformRowAcceptsPostgresTimestampText(t *testing.T) {
	m := Mapping{
		StoreID: "store-a",
		Defaults: Defaults{
			Currency: "IRR",
		},
		Columns: map[string]string{
			"id":           "id",
			"status":       "status",
			"ordered_at":   "ordered_at",
			"total_amount": "total_amount",
		},
	}
	row, err := TransformRow(m, map[string]string{
		"id":           "1",
		"status":       "paid",
		"ordered_at":   "2025-12-24 10:00:00 +0000 GMT",
		"total_amount": "10",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !row.OrderedAt.Equal(time.Date(2025, 12, 24, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("ordered_at = %s", row.OrderedAt)
	}
}

func TestTransformRowRejectsUnknownStatus(t *testing.T) {
	m := Mapping{
		StoreID: "store-a",
		Defaults: Defaults{
			Currency: "IRR",
		},
		Columns: map[string]string{
			"id":           "id",
			"status":       "status",
			"ordered_at":   "ordered_at",
			"total_amount": "total_amount",
		},
	}
	_, err := TransformRow(m, map[string]string{
		"id":           "1",
		"status":       "mystery",
		"ordered_at":   "2025-12-22T10:00:00Z",
		"total_amount": "10",
	})
	if err == nil {
		t.Fatal("expected unknown status to fail")
	}
}
