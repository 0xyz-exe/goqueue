package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/0xyz-exe/goqueue/internal/store/postgres"
)

type Store interface {
	Ping(context.Context) error
	CreateQueue(context.Context, string, int) error
	ListQueues(context.Context) ([]map[string]any, error)
	SetPaused(context.Context, string, bool) error
	Submit(context.Context, postgres.Submit) (postgres.Job, bool, error)
	GetJob(context.Context, string) (postgres.Job, error)
	ListJobs(context.Context, int, int) ([]postgres.Job, error)
	Cancel(context.Context, string) error
	Attempts(context.Context, string) ([]postgres.Attempt, error)
}
type Server struct {
	store Store
	key   string
}

func New(store Store, key string) http.Handler {
	s := &Server{store: store, key: key}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", s.health)
	m.HandleFunc("GET /readyz", s.ready)
	m.HandleFunc("/api/v1/", s.auth(s.api))
	return m
}
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]any{"status": "ok"})
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeError(w, 503, "not_ready", "database unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ready"})
}
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.key == "" {
			writeError(w, 503, "auth_unconfigured", "API authentication is not configured")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.key)) != 1 {
			writeError(w, 401, "unauthorized", "valid bearer token required")
			return
		}
		next(w, r)
	}
}
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v1/jobs":
		var in postgres.Submit
		if err := decode(w, r, &in); err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
		if in.Queue == "" || in.TaskType == "" || len(in.Payload) == 0 || !json.Valid(in.Payload) || in.Priority < -1000 || in.Priority > 1000 || in.MaxAttempts < 0 || in.MaxAttempts > 100 {
			writeError(w, 400, "invalid_request", "invalid job fields")
			return
		}
		j, existing, err := s.store.Submit(r.Context(), in)
		if errors.Is(err, postgres.ErrIdempotencyConflict) {
			writeError(w, 409, "idempotency_conflict", err.Error())
			return
		}
		if err != nil {
			storeError(w, err)
			return
		}
		code := 201
		if existing {
			code = 200
		}
		writeJSON(w, code, j)
	case r.Method == "GET" && r.URL.Path == "/api/v1/jobs":
		limit, err := queryInt(r, "limit", 50, 1, 200)
		if err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
		offset, err := queryInt(r, "offset", 0, 0, 1000000)
		if err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
		v, err := s.store.ListJobs(r.Context(), limit, offset)
		if err != nil {
			storeError(w, err)
			return
		}
		writeJSON(w, 200, v)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/v1/jobs/") && strings.HasSuffix(r.URL.Path, "/attempts"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/jobs/"), "/attempts")
		v, err := s.store.Attempts(r.Context(), id)
		if err != nil {
			storeError(w, err)
			return
		}
		writeJSON(w, 200, v)
	case strings.HasPrefix(r.URL.Path, "/api/v1/jobs/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/jobs/")
		if r.Method == "GET" && !strings.Contains(id, "/") {
			v, err := s.store.GetJob(r.Context(), id)
			if err != nil {
				storeError(w, err)
				return
			}
			writeJSON(w, 200, v)
			return
		}
		if r.Method == "POST" && strings.HasSuffix(id, "/cancel") {
			id = strings.TrimSuffix(id, "/cancel")
			if err := s.store.Cancel(r.Context(), id); err != nil {
				storeError(w, err)
				return
			}
			w.WriteHeader(204)
			return
		}
		http.NotFound(w, r)
	case r.Method == "GET" && r.URL.Path == "/api/v1/queues":
		v, err := s.store.ListQueues(r.Context())
		if err != nil {
			storeError(w, err)
			return
		}
		writeJSON(w, 200, v)
	case r.Method == "POST" && r.URL.Path == "/api/v1/queues":
		var in struct {
			ID          string `json:"id"`
			MaxAttempts int    `json:"max_attempts"`
		}
		if err := decode(w, r, &in); err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
		if in.ID == "" || len(in.ID) > 100 || strings.TrimSpace(in.ID) != in.ID || in.MaxAttempts < 0 || in.MaxAttempts > 100 {
			writeError(w, 400, "invalid_request", "invalid queue fields")
			return
		}
		if err := s.store.CreateQueue(r.Context(), in.ID, in.MaxAttempts); err != nil {
			storeError(w, err)
			return
		}
		writeJSON(w, 201, in)
	case strings.HasPrefix(r.URL.Path, "/api/v1/queues/") && r.Method == "POST":
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/queues/"), "/")
		if len(parts) != 2 || (parts[1] != "pause" && parts[1] != "resume") {
			http.NotFound(w, r)
			return
		}
		if err := s.store.SetPaused(r.Context(), parts[0], parts[1] == "pause"); err != nil {
			storeError(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"paused": parts[1] == "pause"})
	default:
		http.NotFound(w, r)
	}
}
func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}
func queryInt(r *http.Request, key string, def, min, max int) (int, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def, nil
	}
	n, e := strconv.Atoi(v)
	if e != nil || n < min || n > max {
		return 0, errors.New("invalid " + key)
	}
	return n, nil
}
func storeError(w http.ResponseWriter, err error) {
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(w, 404, "not_found", "resource not found")
		return
	}
	writeError(w, 500, "internal_error", "request failed")
}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
