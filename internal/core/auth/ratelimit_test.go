package auth

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// memStore is an in-memory CounterStore for tests.
type memStore struct {
	vals map[string]int
	ttl  map[string]time.Duration
	fail bool
}

func newMem() *memStore { return &memStore{vals: map[string]int{}, ttl: map[string]time.Duration{}} }

func (m *memStore) Get(ctx context.Context, key string) *redis.StringCmd {
	cmd := redis.NewStringCmd(ctx)
	if m.fail {
		cmd.SetErr(context.DeadlineExceeded)
		return cmd
	}
	v, ok := m.vals[key]
	if !ok {
		cmd.SetErr(redis.Nil)
		return cmd
	}
	cmd.SetVal(strconv.Itoa(v))
	return cmd
}
func (m *memStore) Incr(ctx context.Context, key string) *redis.IntCmd {
	m.vals[key]++
	cmd := redis.NewIntCmd(ctx)
	cmd.SetVal(int64(m.vals[key]))
	return cmd
}
func (m *memStore) Expire(ctx context.Context, key string, d time.Duration) *redis.BoolCmd {
	m.ttl[key] = d
	cmd := redis.NewBoolCmd(ctx)
	cmd.SetVal(true)
	return cmd
}
func (m *memStore) TTL(ctx context.Context, key string) *redis.DurationCmd {
	cmd := redis.NewDurationCmd(ctx, time.Second)
	if d, ok := m.ttl[key]; ok {
		cmd.SetVal(d)
	} else {
		cmd.SetVal(-1) // key without expiry, as Redis reports it
	}
	return cmd
}
func (m *memStore) Del(ctx context.Context, keys ...string) *redis.IntCmd {
	for _, k := range keys {
		delete(m.vals, k)
		delete(m.ttl, k)
	}
	return redis.NewIntCmd(ctx)
}

func TestLimiterBlocksAccountAfterFailures(t *testing.T) {
	ctx := context.Background()
	l := LoginLimiter{Store: newMem()}
	for i := 0; i < MaxFailuresPerAccount; i++ {
		if blocked, _ := l.Blocked(ctx, "Student@Skola.cz", "1.2.3.4"); blocked {
			t.Fatalf("blocked too early after %d failures", i)
		}
		l.RecordFailure(ctx, "student@skola.cz", "1.2.3.4")
	}
	blocked, wait := l.Blocked(ctx, "STUDENT@skola.cz ", "5.6.7.8")
	if !blocked || wait != FailureWindow {
		t.Fatalf("account should be blocked from any IP: blocked=%v wait=%v", blocked, wait)
	}
	if blocked, _ := l.Blocked(ctx, "other@skola.cz", "5.6.7.8"); blocked {
		t.Fatal("other accounts must not be affected")
	}
}

func TestLimiterSuccessResetsAccount(t *testing.T) {
	ctx := context.Background()
	l := LoginLimiter{Store: newMem()}
	for i := 0; i < MaxFailuresPerAccount-1; i++ {
		l.RecordFailure(ctx, "a@b.cz", "1.1.1.1")
	}
	l.RecordSuccess(ctx, "a@b.cz")
	l.RecordFailure(ctx, "a@b.cz", "1.1.1.1")
	if blocked, _ := l.Blocked(ctx, "a@b.cz", "9.9.9.9"); blocked {
		t.Fatal("success should reset the account counter")
	}
}

func TestLimiterBlocksIPAcrossAccounts(t *testing.T) {
	ctx := context.Background()
	l := LoginLimiter{Store: newMem()}
	for i := 0; i < MaxFailuresPerIP; i++ {
		l.RecordFailure(ctx, "user"+strconv.Itoa(i)+"@x.cz", "6.6.6.6")
	}
	if blocked, _ := l.Blocked(ctx, "fresh@x.cz", "6.6.6.6"); !blocked {
		t.Fatal("IP spraying many accounts should be blocked")
	}
	if blocked, _ := l.Blocked(ctx, "fresh@x.cz", "7.7.7.7"); blocked {
		t.Fatal("a different IP must not be blocked")
	}
}

func TestLimiterFailsOpen(t *testing.T) {
	m := newMem()
	m.fail = true
	if blocked, _ := (LoginLimiter{Store: m}).Blocked(context.Background(), "a@b.cz", "1.1.1.1"); blocked {
		t.Fatal("store errors must not block logins")
	}
}

func TestLimiterRepairsMissingExpiry(t *testing.T) {
	ctx := context.Background()
	m := newMem()
	l := LoginLimiter{Store: m}
	l.RecordFailure(ctx, "a@b.cz", "1.1.1.1")
	delete(m.ttl, accountKey("a@b.cz")) // simulate the first Expire call failing
	l.RecordFailure(ctx, "a@b.cz", "1.1.1.1")
	if m.ttl[accountKey("a@b.cz")] != FailureWindow {
		t.Fatal("a counter without expiry must get one on the next failure")
	}
}
