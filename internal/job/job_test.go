package job

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestTransitionAndRetryDelay(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.FixedZone("x", 3600))
	j := Job{Status: Pending}
	if err := j.Transition(Running, now); err != nil || j.Status != Running || j.UpdatedAt.Location() != time.UTC {
		t.Fatalf("transition: job=%+v err=%v", j, err)
	}
	if err := j.Transition(Pending, now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition, got %v", err)
	}
	for _, tc := range []struct {
		attempt int
		want    time.Duration
	}{{1, time.Second}, {2, 2 * time.Second}, {3, 4 * time.Second}, {1000, 10 * time.Second}} {
		if got := RetryDelay(time.Second, 10*time.Second, tc.attempt); got != tc.want {
			t.Errorf("RetryDelay(%d)=%s want %s", tc.attempt, got, tc.want)
		}
	}
	if got := RetryDelay(time.Duration(math.MaxInt64/2+1), time.Duration(math.MaxInt64), 2); got != time.Duration(math.MaxInt64) {
		t.Fatalf("overflow cap: %s", got)
	}
}
