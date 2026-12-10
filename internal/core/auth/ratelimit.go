package auth

import (
	"context"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Login attempt limits. Failed attempts are counted per account and per client IP
// inside a sliding window; a successful login clears the account counter.
const (
	MaxFailuresPerAccount = 5
	MaxFailuresPerIP      = 30
	FailureWindow         = 15 * time.Minute
)

// CounterStore is the subset of Redis the limiter needs (satisfied by *redis.Client).
type CounterStore interface {
	Get(ctx context.Context, key string) *redis.StringCmd
	Incr(ctx context.Context, key string) *redis.IntCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
	TTL(ctx context.Context, key string) *redis.DurationCmd
	Del(ctx context.Context, keys ...string) *redis.IntCmd
}

type LoginLimiter struct {
	Store CounterStore
}

func accountKey(identifier string) string {
	return "login_fail:acct:" + strings.ToLower(strings.TrimSpace(identifier))
}

func ipKey(ip string) string { return "login_fail:ip:" + ip }

// Blocked reports whether a login for this account or IP is currently refused,
// and for how long. Store errors fail open so Redis trouble cannot lock everyone out.
func (l LoginLimiter) Blocked(ctx context.Context, identifier, ip string) (bool, time.Duration) {
	for _, c := range []struct {
		key   string
		limit int
	}{{accountKey(identifier), MaxFailuresPerAccount}, {ipKey(ip), MaxFailuresPerIP}} {
		n, err := l.Store.Get(ctx, c.key).Int()
		if err != nil || n < c.limit {
			continue
		}
		ttl, err := l.Store.TTL(ctx, c.key).Result()
		if err != nil || ttl <= 0 {
			ttl = FailureWindow
		}
		return true, ttl
	}
	return false, 0
}

// RecordFailure counts a failed attempt for the account and the IP.
func (l LoginLimiter) RecordFailure(ctx context.Context, identifier, ip string) {
	for _, key := range []string{accountKey(identifier), ipKey(ip)} {
		if _, err := l.Store.Incr(ctx, key).Result(); err != nil {
			continue
		}
		// Set the window whenever the key has no expiry (TTL -1), not only on the first
		// increment: if that Expire call ever failed, the counter would otherwise never
		// expire and the account or IP would stay blocked forever.
		if ttl, err := l.Store.TTL(ctx, key).Result(); err != nil || ttl < 0 {
			l.Store.Expire(ctx, key, FailureWindow)
		}
	}
}

// RecordSuccess clears the account's failure counter.
func (l LoginLimiter) RecordSuccess(ctx context.Context, identifier string) {
	l.Store.Del(ctx, accountKey(identifier))
}
