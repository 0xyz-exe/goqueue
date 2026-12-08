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

func (stub) Ping(context.Context) error                           { return nil }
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
func TestJobBodyRejectsUnknownFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(`{"queue":"q","task_type":"x","payload":{},"unknown":true}`))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	New(stub{}, "secret").ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
