package jobs

import "testing"

func TestNormalizeAndHashStableForSameInput(t *testing.T) {
	a, err := NormalizeRequest("sales_report", "1404-10-01", "1404-10-03")
	if err != nil {
		t.Fatal(err)
	}
	b, err := NormalizeRequest(" sales_report ", "1404-10-01", "1404-10-03")
	if err != nil {
		t.Fatal(err)
	}
	if HashRequest(a) != HashRequest(b) {
		t.Fatal("normalized equivalent requests must hash equally")
	}
}

func TestNormalizeRejectsUnknownKind(t *testing.T) {
	_, err := NormalizeRequest("refund_report", "1404-10-01", "1404-10-03")
	if err == nil {
		t.Fatal("expected unknown kind to fail")
	}
}
