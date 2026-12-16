package exchange

import (
	"testing"
	"time"
)

// TestRetryDelay pins the wait retryDelay returns, and whether it allows a retry, for each kind of
// Retry-After value:
//   - one to thirty seconds, as a number or as a date, is waited exactly
//   - over thirty seconds, including a number too large to parse, rules out the retry
//   - anything else gives the backoff, pinned at several attempts and random numbers
func TestRetryDelay(t *testing.T) {
	now := time.Date(2026, time.December, 11, 15, 0, 0, 0, time.UTC)
	testCases := []struct {
		name       string
		attempt    int
		retryAfter string
		random     float64
		want       time.Duration
		wantRetry  bool
	}{
		{"first backoff at its longest", 0, "", 1, time.Second, true},
		{"second backoff at its longest", 1, "", 1, 2 * time.Second, true},
		{"third backoff at its longest", 2, "", 1, 4 * time.Second, true},
		{"backoff scaled by the random number", 2, "", 0.5, 2 * time.Second, true},
		{"backoff with a random number of zero", 1, "", 0, 0, true},
		{"retry-after replaces backoff", 0, "7", 0.5, 7 * time.Second, true},
		{"retry-after at the limit", 0, "30", 0.5, 30 * time.Second, true},
		{"retry-after over the limit rules out a retry", 0, "31", 0.5, 0, false},
		{"retry-after too large for a duration rules out a retry", 0, "9999999999", 0.5, 0, false},
		{"retry-after too large for an int64 rules out a retry", 0, "99999999999999999999", 0.5, 0, false},
		{"zero retry-after gives the backoff", 2, "0", 0.5, 2 * time.Second, true},
		{"retry-after with edge whitespace", 0, " 7 ", 0.5, 7 * time.Second, true},
		{"negative retry-after gives the backoff", 1, "-1", 0.5, time.Second, true},
		{"signed retry-after gives the backoff", 0, "+7", 0.5, 500 * time.Millisecond, true},
		{"malformed retry-after gives the backoff", 0, "soon", 0.5, 500 * time.Millisecond, true},
		{"retry-after date", 0, "Fri, 11 Dec 2026 15:00:07 GMT", 0.5, 7 * time.Second, true},
		{"retry-after date over the limit rules out a retry", 0, "Fri, 11 Dec 2026 15:00:31 GMT", 0.5, 0, false},
		{"retry-after date of now gives the backoff", 0, "Fri, 11 Dec 2026 15:00:00 GMT", 0.5, 500 * time.Millisecond, true},
		{"passed retry-after date gives the backoff", 0, "Fri, 11 Dec 2026 14:59:50 GMT", 0.5, 500 * time.Millisecond, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got, gotRetry := retryDelay(testCase.attempt, testCase.retryAfter, now, testCase.random)
			if got != testCase.want || gotRetry != testCase.wantRetry {
				t.Errorf("retryDelay(%d, %q, now, %v) = %v, %t, want %v, %t", testCase.attempt,
					testCase.retryAfter, testCase.random, got, gotRetry, testCase.want, testCase.wantRetry)
			}
		})
	}
}
