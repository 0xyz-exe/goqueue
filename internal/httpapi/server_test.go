package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xyz-exe/goqueue/internal/store/postgres"
)

type stub struct{}

func (stub) Ping(context.Context) error { return nil }
func (stub) DashboardStats(context.Context) (postgres.DashboardStats, error) {
	return postgres.DashboardStats{JobsByState: map[string]int{}, Queues: 0, ActiveWorkers: 0}, nil
}
func (stub) CreateQueue(context.Context, string, int) error       { return nil }
func (stub) ListQueues(context.Context) ([]map[string]any, error) { return nil, nil }
func (stub) SetPaused(context.Context, string, bool) error        { return nil }
func (stub) Submit(context.Context, postgres.Submit) (postgres.Job, bool, error) {
	return postgres.Job{}, false, nil
}
func (stub) GetJob(context.Context, string) (postgres.Job, error)         { return postgres.Job{}, nil }
func (stub) ListJobs(context.Context, int, int) ([]postgres.Job, error)   { return nil, nil }
func (stub) Cancel(context.Context, string) error                         { return nil }
func (stub) Attempts(context.Context, string) ([]postgres.Attempt, error) { return nil, nil }

func TestAPIRequiresConfiguredBearerKey(t *testing.T) {
	for _, tc := range []struct {
		name, key, authorization string
		want                     int
	}{
		{"unconfigured", "", "Bearer secret", http.StatusServiceUnavailable},
		{"missing", "secret", "", http.StatusUnauthorized},
		{"wrong", "secret", "Bearer wrong", http.StatusUnauthorized},
		{"valid", "secret", "Bearer secret", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/queues", nil)
			if tc.authorization != "" {
				r.Header.Set("Authorization", tc.authorization)
			}
			w := httptest.NewRecorder()
			New(stub{}, tc.key).ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}
func TestDashboardRequiresAuthenticationAndRendersEmptyState(t *testing.T) {
	h := New(stub{}, "0123456789abcdef0123456789abcdef")
	unauthenticated := httptest.NewRecorder()
	h.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	if unauthenticated.Code != http.StatusSeeOther || unauthenticated.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated status=%d location=%q", unauthenticated.Code, unauthenticated.Header().Get("Location"))
	}
	r := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	r.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Queue overview") || !strings.Contains(w.Body.String(), "No jobs yet.") || !strings.Contains(w.Body.String(), "aria-label=\"Main navigation\"") {
		t.Fatalf("dashboard status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestDashboardAssetIsServed(t *testing.T) {
	w := httptest.NewRecorder()
	New(stub{}, "secret").ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/dashboard.css", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/css") || !strings.Contains(w.Body.String(), ".shell") {
		t.Fatalf("asset status=%d type=%q", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestDashboardLoginCreatesHttpOnlySession(t *testing.T) {
	key := "test-dashboard-key-that-is-long-enough-0001"
	h := New(stub{}, key)
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/login", nil))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `name="key"`) {
		t.Fatalf("login page: status=%d", page.Code)
	}
	login := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("key="+key))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	login.Header.Set("Origin", "http://example.com")
	loginResponse := httptest.NewRecorder()
	h.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusSeeOther {
		t.Fatalf("login status=%d body=%s", loginResponse.Code, loginResponse.Body.String())
	}
	cookie := loginResponse.Result().Cookies()[0]
	if cookie.Name != "gq_session" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unsafe session cookie: %+v", cookie)
	}
	request := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Queue overview") {
		t.Fatalf("authenticated dashboard: status=%d", response.Code)
	}
}

func TestJobBodyRejectsUnknownFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(`{"queue":"q","task_type":"x","payload":{},"unknown":true}`))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	New(stub{}, "secret").ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
