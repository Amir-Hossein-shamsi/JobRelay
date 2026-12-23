package ingest

import (
	"strings"
	"testing"
)

func TestReadCSVUsesSourceHeaders(t *testing.T) {
	csvText := "OrderNo,PayState,CreatedOn,Amount,Ignored\nord-1,completed,2025-12-22T10:00:00Z,100,skip\n"
	rows, err := ReadCSV(strings.NewReader(csvText))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0]["OrderNo"] != "ord-1" || rows[0]["PayState"] != "completed" {
		t.Fatalf("got %#v", rows[0])
	}
}
