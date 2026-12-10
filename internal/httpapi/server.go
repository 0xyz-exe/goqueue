package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/0xyz-exe/goqueue/internal/store/postgres"
)

type Store interface {
	Ping(context.Context) error
	DashboardStats(context.Context) (postgres.DashboardStats, error)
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

//go:embed dashboard.html
var dashboardHTML string

//go:embed dashboard.css
var dashboardCSS string

var dashboard = template.Must(template.New("dashboard").Parse(dashboardHTML))
var dashboardAssets = map[string]string{"/assets/dashboard.css": dashboardCSS}

func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	content, ok := dashboardAssets[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = io.WriteString(w, content)
}

type dashboardCard struct {
	Name  string
	Count int
}
type dashboardBar struct {
	Name          string
	Count, Height int
}
type dashboardQueue struct {
	ID     string
	Paused bool
}
type DashboardData struct {
	Cards               []dashboardCard
	Bars                []dashboardBar
	Queues              []dashboardQueue
	Jobs                []postgres.Job
	QueueCount, Workers int
}

func (s *Server) dashboardPage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	stats, err := s.store.DashboardStats(ctx)
	if err != nil {
		writeError(w, 500, "internal_error", "dashboard data unavailable")
		return
	}
	queues, err := s.store.ListQueues(ctx)
	if err != nil {
		writeError(w, 500, "internal_error", "dashboard data unavailable")
		return
	}
	jobs, err := s.store.ListJobs(ctx, 8, 0)
	if err != nil {
		writeError(w, 500, "internal_error", "dashboard data unavailable")
		return
	}
	data := DashboardData{QueueCount: stats.Queues, Workers: stats.ActiveWorkers, Jobs: jobs}
	states := []string{"pending", "scheduled", "running", "retry_wait", "completed", "failed", "dead_lettered"}
	total := 0
	for _, count := range stats.JobsByState {
		total += count
	}
	data.Cards = append(data.Cards, dashboardCard{"total jobs", total})
	for _, name := range states {
		count := stats.JobsByState[name]
		display := name
		if name == "retry_wait" {
			display = "retry wait"
		}
		if name == "dead_lettered" {
			display = "dead letter"
		}
		data.Cards = append(data.Cards, dashboardCard{display, count})
		if count > 0 {
			data.Bars = append(data.Bars, dashboardBar{display, count, count})
		}
	}
	for _, row := range queues {
		id, _ := row["id"].(string)
		paused, _ := row["paused"].(bool)
		data.Queues = append(data.Queues, dashboardQueue{id, paused})
	}
	max := 1
	for _, b := range data.Bars {
		if b.Count > max {
			max = b.Count
		}
	}
	for i := range data.Bars {
		data.Bars[i].Height = maxInt(5, data.Bars[i].Count*100/max)
	}
	w.Header().Set("Cache-Control", "no-store")
	if err := dashboard.Execute(w, data); err != nil {
		return
	}
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func New(store Store, key string) http.Handler {
	s := &Server{store: store, key: key}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", s.health)
	m.HandleFunc("GET /assets/", s.asset)
	m.HandleFunc("GET /login", s.loginPage)
	m.HandleFunc("POST /login", s.login)
	m.HandleFunc("GET /dashboard", s.dashboardAuth(s.dashboardPage))
	m.HandleFunc("GET /dashboard/", s.dashboardAuth(s.dashboardPage))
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
func (s *Server) dashboardAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.validSession(r) {
			next(w, r)
			return
		}
		if got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); len(s.key) >= 32 && subtle.ConstantTimeCompare([]byte(got), []byte(s.key)) == 1 {
			next(w, r)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}
func (s *Server) validSession(r *http.Request) bool {
	c, err := r.Cookie("gq_session")
	if err != nil || len(s.key) < 32 {
		return false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 2 {
		return false
	}
	issued, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Since(time.Unix(issued, 0)) < 0 || time.Since(time.Unix(issued, 0)) > 12*time.Hour {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.key))
	_, _ = mac.Write([]byte(parts[0]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(parts[1])) == 1
}
func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>GoQueue · Sign in</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0b1018;color:#edf3fb;font:16px system-ui}form{width:min(340px,calc(100% - 40px));padding:28px;border:1px solid #263346;border-radius:14px;background:#111a27}label,input,button{display:block;width:100%;box-sizing:border-box;margin-top:12px}input,button{padding:11px;border-radius:7px;border:1px solid #34445a;background:#0b1018;color:#fff}button{cursor:pointer;background:#2865c7;border:0}p{color:#9babc0}</style><form method="post" action="/login"><h1>GoQueue</h1><p>Sign in with the configured API key.</p><label for="key">API key</label><input id="key" name="key" type="password" autocomplete="current-password" required><button>Sign in</button></form></html>`)
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	origin := r.Header.Get("Origin")
	expectedOrigin := "http://" + r.Host
	if r.TLS != nil {
		expectedOrigin = "https://" + r.Host
	}
	if origin == "" || origin != expectedOrigin {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.key == "" || len(s.key) < 32 {
		writeError(w, 503, "auth_unconfigured", "Dashboard authentication is not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.Form.Get("key")) > 256 || subtle.ConstantTimeCompare([]byte(r.Form.Get("key")), []byte(s.key)) != 1 {
		http.Error(w, "Invalid credentials", http.StatusUnauthorized)
		return
	}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(s.key))
	_, _ = mac.Write([]byte(stamp))
	http.SetCookie(w, &http.Cookie{Name: "gq_session", Value: stamp + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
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
