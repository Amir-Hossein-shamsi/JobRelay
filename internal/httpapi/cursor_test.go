package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestJobCursorRoundTrip(t *testing.T) {
	id := uuid.MustParse("01e058db-5c7c-470e-8d97-045e829dbd36")
	created := time.Date(2026, 12, 23, 10, 11, 12, 123456789, time.UTC)
	got, err := decodeJobCursor(encodeJobCursor(created, id))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(created) || got.ID != id {
		t.Fatalf("cursor = %+v, want %s %s", got, created, id)
	}
}

func TestJobCursorRejectsGarbage(t *testing.T) {
	if _, err := decodeJobCursor("not-a-cursor"); err == nil {
		t.Fatal("expected invalid cursor")
	}
}
