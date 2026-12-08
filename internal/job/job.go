package job

import (
	"errors"
	"fmt"
	"time"
)

type Status string

const (
	Pending    Status = "pending"
	Scheduled  Status = "scheduled"
	Running    Status = "running"
	RetryWait  Status = "retry_wait"
	Completed  Status = "completed"
	Failed     Status = "failed"
	Cancelled  Status = "cancelled"
	DeadLetter Status = "dead_lettered"
)

var ErrInvalidTransition = errors.New("invalid job status transition")

type Job struct {
	ID        string
	Queue     string
	TaskType  string
	Payload   []byte
	Status    Status
	Attempts  int
	MaxTries  int
	RunAt     time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func CanTransition(from, to Status) bool {
	switch from {
	case Pending:
		return to == Running || to == Scheduled || to == Cancelled
	case Scheduled:
		return to == Running || to == Cancelled
	case Running:
		return to == Completed || to == RetryWait || to == Failed || to == Cancelled || to == DeadLetter
	case RetryWait:
		return to == Running || to == Cancelled || to == DeadLetter
	default:
		return false
	}
}

func (j *Job) Transition(to Status, now time.Time) error {
	if !CanTransition(j.Status, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, j.Status, to)
	}
	j.Status = to
	j.UpdatedAt = now.UTC()
	return nil
}

// RetryDelay calculates capped exponential backoff without duration overflow.
func RetryDelay(base, maximum time.Duration, attempt int) time.Duration {
	if base <= 0 || maximum <= 0 || attempt < 1 {
		return 0
	}
	if base >= maximum {
		return maximum
	}
	d := base
	for i := 1; i < attempt && d < maximum; i++ {
		if d > maximum/2 {
			return maximum
		}
		d *= 2
	}
	if d > maximum {
		return maximum
	}
	return d
}
