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

func TestOpenAPIAndSwaggerAreServed(t *testing.T) {
	h := New(nil, auth.New("demo-store-a", "demo-store-b"), 4096, 100, slog.New(slog.NewTextHandler(io.Discard, nil)))

	spec := httptest.NewRecorder()
	h.ServeHTTP(spec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if spec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.yaml status = %d, want 200", spec.Code)
	}
	body := spec.Body.String()
	for _, want := range []string{"openapi:", "/v1/jobs", "sales_report", "orders_report", "Idempotency-Key", "listJobs"} {
		if !strings.Contains(body, want) {
			t.Fatalf("openapi.yaml missing %q", want)
		}
	}

	ui := httptest.NewRecorder()
	h.ServeHTTP(ui, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	if ui.Code != http.StatusOK {
		t.Fatalf("GET /swagger/index.html status = %d, want 200", ui.Code)
	}
	html := ui.Body.String()
	if !strings.Contains(strings.ToLower(html), "swagger") {
		t.Fatal("swagger UI HTML missing swagger marker")
	}
	if !strings.Contains(html, "/swagger/theme.css") {
		t.Fatal("swagger UI HTML missing custom theme")
	}

	asset := httptest.NewRecorder()
	h.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/swagger/theme.css", nil))
	if asset.Code != http.StatusOK {
		t.Fatalf("GET /swagger/theme.css status = %d, want 200", asset.Code)
	}
}
