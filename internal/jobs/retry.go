package jobs

import "time"

func RetryDelay(attempt int, base, jitter time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := base
	for i := 1; i < attempt; i++ {
		delay *= 2
	}
	if jitter > 0 {
		delay += jitter
	}
	return delay
}

func CanRetry(attempt, maxAttempts int) bool {
	return attempt < maxAttempts
}
