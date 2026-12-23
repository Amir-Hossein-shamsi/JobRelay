package reports

import (
	"testing"
	"time"
)

func TestParseJalaliRangeConvertsTehranDayBoundsToUTC(t *testing.T) {
	start, end, err := ParseJalaliRange("1404-10-01", "1404-10-02")
	if err != nil {
		t.Fatalf("ParseJalaliRange: %v", err)
	}
	wantStart := time.Date(2025, 12, 21, 20, 30, 0, 0, time.UTC)
	wantEnd := time.Date(2025, 12, 22, 20, 30, 0, 0, time.UTC)
	if !start.Equal(wantStart) {
		t.Fatalf("start = %s, want %s", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Fatalf("end = %s, want %s", end, wantEnd)
	}
}

func TestParseJalaliRangeRejectsInvalidDate(t *testing.T) {
	_, _, err := ParseJalaliRange("1404-13-01", "1404-13-02")
	if err == nil {
		t.Fatal("expected invalid Jalali month to fail")
	}
}

func TestParseJalaliRangeRejectsEmptyOrInvertedSpan(t *testing.T) {
	_, _, err := ParseJalaliRange("1404-10-02", "1404-10-02")
	if err == nil {
		t.Fatal("expected empty half-open range to fail")
	}
}
