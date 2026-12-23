package jobs

import (
	"testing"
	"time"
)

func TestBackoffGrowsWithAttemptAndStaysBounded(t *testing.T) {
	base := 100 * time.Millisecond
	d1 := RetryDelay(1, base, 0)
	d2 := RetryDelay(2, base, 0)
	if d1 != 100*time.Millisecond {
		t.Fatalf("attempt 1 delay = %s, want 100ms", d1)
	}
	if d2 != 200*time.Millisecond {
		t.Fatalf("attempt 2 delay = %s, want 200ms", d2)
	}
	withJitter := RetryDelay(1, base, 40*time.Millisecond)
	if withJitter != 140*time.Millisecond {
		t.Fatalf("jitter delay = %s, want 140ms", withJitter)
	}
}

func TestCanRetryUntilMaxAttempts(t *testing.T) {
	if !CanRetry(1, 3) || !CanRetry(2, 3) {
		t.Fatal("attempts 1 and 2 should retry when max is 3")
	}
	if CanRetry(3, 3) {
		t.Fatal("attempt 3 should not retry when max is 3")
	}
}
