package worker

import (
	"testing"
	"time"
)

func TestComputeBackoff(t *testing.T) {
	base := 2 * time.Second

	if got := ComputeBackoff(base, 1); got != 2*time.Second {
		t.Fatalf("attempt 1: got %v want 2s", got)
	}
	if got := ComputeBackoff(base, 2); got != 4*time.Second {
		t.Fatalf("attempt 2: got %v want 4s", got)
	}
	if got := ComputeBackoff(base, 3); got != 8*time.Second {
		t.Fatalf("attempt 3: got %v want 8s", got)
	}
	if got := ComputeBackoff(base, 20); got != 5*time.Minute {
		t.Fatalf("attempt 20: expected 5m cap, got %v", got)
	}
}

