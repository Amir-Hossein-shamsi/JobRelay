package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/auth"
)

func TestCORSAllowsLocalWebOrigin(t *testing.T) {
	h := New(nil, auth.New("demo-store-a", "demo-store-b"), 4096, 100, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodOptions, "/v1/jobs", nil)
	req.Header.Set("Origin", "http://127.0.0.1:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:3000" {
		t.Fatalf("allow origin = %q", got)
	}
}

func TestListJobsRequiresAuth(t *testing.T) {
	h := New(nil, auth.New("demo-store-a", "demo-store-b"), 4096, 100, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/jobs", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/jobs status = %d, want 401", rec.Code)
	}
}

func TestAPISetsSecurityHeaders(t *testing.T) {
	h := New(nil, auth.New("demo-store-a", "demo-store-b"), 4096, 100, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/jobs", nil)
	h.ServeHTTP(rec, req)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing frame header")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing no-store cache header")
	}
}

func TestCreateJobRejectsLongIdempotencyKey(t *testing.T) {
	h := New(nil, auth.New("demo-store-a", "demo-store-b"), 4096, 100, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", strings.NewReader(`{"kind":"sales_report","start":"1404-10-01","end":"1404-10-02"}`))
	req.Header.Set("Authorization", "Bearer demo-store-a")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", strings.Repeat("a", 129))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /v1/jobs status = %d, want 400", rec.Code)
	}
}
