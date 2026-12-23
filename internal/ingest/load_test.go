package ingest

import "testing"

func TestValidIdentifierRejectsSQLFragments(t *testing.T) {
	if ValidIdentifier("sales_orders") != true {
		t.Fatal("expected sales_orders to be valid")
	}
	if ValidIdentifier("orders;drop") {
		t.Fatal("expected SQL fragment to be rejected")
	}
}
