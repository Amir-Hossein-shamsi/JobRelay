package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/auth"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/jobs"
	"github.com/Amir-Hossein-shamsi/JobRelay/internal/postgres"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type Server struct {
	store        *postgres.Store
	auth         auth.Authenticator
	maxBodyBytes int64
	maxOpenJobs  int
	log          *slog.Logger
}

func New(store *postgres.Store, authenticator auth.Authenticator, maxBodyBytes int64, maxOpenJobs int, log *slog.Logger) http.Handler {
	s := &Server{store: store, auth: authenticator, maxBodyBytes: maxBodyBytes, maxOpenJobs: maxOpenJobs, log: log}
	r := chi.NewRouter()
	r.Get("/healthz", s.healthz)
	r.Get("/readyz", s.readyz)
	r.Get("/openapi.yaml", s.openAPI)
	r.Get("/swagger", s.swaggerUI)
	r.Get("/swagger/", s.swaggerUI)
	r.Get("/swagger/index.html", s.swaggerUI)
	r.Handle("/swagger/*", swaggerStaticHandler())
	r.Post("/v1/jobs", s.createJob)
	r.Get("/v1/jobs", s.listJobs)
	r.Get("/v1/jobs/{id}", s.getJob)
	r.Get("/v1/jobs/{id}/result", s.getResult)
	return withSecurityHeaders(withCORS(r, corsOrigins()))
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func corsOrigins() []string {
	raw := strings.TrimSpace(os.Getenv("CORS_ORIGINS"))
	if raw == "" {
		return []string{"http://127.0.0.1:3000", "http://localhost:3000"}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if origin := strings.TrimSpace(part); origin != "" {
			out = append(out, origin)
		}
	}
	return out
}

func withCORS(next http.Handler, origins []string) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		allowed[origin] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if _, ok := allowed[origin]; ok {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Expose-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type createJobRequest struct {
	Kind  string `json:"kind"`
	Start string `json:"start"`
	End   string `json:"end"`
}

func (s *Server) createJob(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.auth.PrincipalFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid token")
		return
	}
	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idem == "" {
		writeError(w, http.StatusBadRequest, "missing_idempotency_key", "Idempotency-Key is required")
		return
	}
	if len(idem) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key is too long")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "request body exceeds limit")
		return
	}
	var in createJobRequest
	if err := json.Unmarshal(body, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body must be JSON")
		return
	}
	req, err := jobs.NormalizeRequest(in.Kind, in.Start, in.End)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	job, replay, err := s.store.InsertJobWithOutbox(r.Context(), principal.StoreID, idem, req, jobs.HashRequest(req), s.maxOpenJobs)
	if errors.Is(err, postgres.ErrIdempotencyConflict) {
		writeError(w, http.StatusConflict, "idempotency_conflict", "Idempotency-Key was reused with different input")
		return
	}
	if errors.Is(err, postgres.ErrBacklogFull) {
		writeError(w, http.StatusServiceUnavailable, "backlog_full", "too many open jobs, retry later")
		return
	}
	if err != nil {
		s.log.Error("submit_failed", "err", err.Error(), "store_id", principal.StoreID)
		writeError(w, http.StatusInternalServerError, "submit_failed", "could not accept job")
		return
	}
	s.log.Info("job_accepted", "job_id", job.ID.String(), "store_id", principal.StoreID, "replay", replay)
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     job.ID.String(),
		"status":     job.Status,
		"status_url": "/v1/jobs/" + job.ID.String(),
	})
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.auth.PrincipalFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid token")
		return
	}
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be an integer from 1 to 50")
			return
		}
		limit = n
	}
	var cursor *postgres.JobCursor
	if raw := strings.TrimSpace(r.URL.Query().Get("cursor")); raw != "" {
		if len(raw) > 256 {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor is invalid")
			return
		}
		parsed, err := decodeJobCursor(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor is invalid")
			return
		}
		cursor = parsed
	}
	found, err := s.store.ListJobsForStore(r.Context(), principal.StoreID, limit+1, cursor)
	if err != nil {
		s.log.Error("list_failed", "err", err.Error(), "store_id", principal.StoreID)
		writeError(w, http.StatusInternalServerError, "list_failed", "could not list jobs")
		return
	}
	var next any
	if len(found) > limit {
		last := found[limit-1]
		next = encodeJobCursor(last.CreatedAt, last.ID)
		found = found[:limit]
	}
	items := make([]map[string]any, 0, len(found))
	for _, job := range found {
		items = append(items, jobJSON(job))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs":        items,
		"next_cursor": next,
	})
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	principal, jobID, ok := s.authorizeJob(w, r)
	if !ok {
		return
	}
	job, err := s.store.GetJobForStore(r.Context(), principal.StoreID, jobID)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "status_failed", "could not read job")
		return
	}
	writeJSON(w, http.StatusOK, jobJSON(job))
}

func jobJSON(job postgres.Job) map[string]any {
	return map[string]any{
		"job_id":             job.ID.String(),
		"kind":               job.Kind,
		"status":             job.Status,
		"start":              job.Params.Start,
		"end":                job.Params.End,
		"created_at":         job.CreatedAt.UTC().Format(time.RFC3339Nano),
		"last_error_code":    emptyToNil(job.LastErrorCode),
		"last_error_message": emptyToNil(job.LastErrorMessage),
	}
}

func (s *Server) getResult(w http.ResponseWriter, r *http.Request) {
	principal, jobID, ok := s.authorizeJob(w, r)
	if !ok {
		return
	}
	csv, _, err := s.store.GetResultForStore(r.Context(), principal.StoreID, jobID)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "job not found")
		return
	}
	if errors.Is(err, postgres.ErrResultNotReady) {
		writeError(w, http.StatusConflict, "result_not_ready", "result is not ready")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "result_failed", "could not read result")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="jobrelay-`+jobID.String()+`.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(csv))
}

func (s *Server) authorizeJob(w http.ResponseWriter, r *http.Request) (auth.Principal, uuid.UUID, bool) {
	principal, ok := s.auth.PrincipalFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid token")
		return auth.Principal{}, uuid.Nil, false
	}
	jobID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "job not found")
		return auth.Principal{}, uuid.Nil, false
	}
	return principal, jobID, true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error_code": code, "error_message": message})
}

func emptyToNil(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		_ = start
	})
}
