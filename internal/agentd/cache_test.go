package agentd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

type countingSessions struct {
	calls  int
	vaults []string
	err    error
}

func (s *countingSessions) Vaults(context.Context, string, string) ([]string, error) {
	s.calls++
	return s.vaults, s.err
}

func TestCacheKeepsAnAnswerSixtySeconds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	next := &countingSessions{vaults: []string{"vlt_1"}}
	cache := NewCache(next, func() time.Time { return now })
	ctx := context.Background()

	steps := []struct {
		name      string
		after     time.Duration
		token     string
		wantCalls int
	}{
		{name: "first call reads agentd", token: "tok-a", wantCalls: 1},
		{name: "same token within 60 s is a hit", after: 59 * time.Second, token: "tok-a", wantCalls: 1},
		{name: "another token reads agentd", token: "tok-b", wantCalls: 2},
		{name: "the first answer expires at 60 s", after: time.Second, token: "tok-a", wantCalls: 3},
	}
	for _, s := range steps {
		now = now.Add(s.after)
		got, err := cache.Vaults(ctx, session, s.token)
		if err != nil || !slices.Equal(got, []string{"vlt_1"}) {
			t.Fatalf("%s: Vaults() = %v, %v", s.name, got, err)
		}
		if next.calls != s.wantCalls {
			t.Errorf("%s: agentd calls = %d, want %d", s.name, next.calls, s.wantCalls)
		}
	}
}

func TestCacheKeepsNoRefusal(t *testing.T) {
	next := &countingSessions{err: ErrRefused}
	cache := NewCache(next, time.Now)
	for range 2 {
		if _, err := cache.Vaults(context.Background(), session, "tok"); !errors.Is(err, ErrRefused) {
			t.Fatalf("Vaults() error = %v, want ErrRefused", err)
		}
	}
	if next.calls != 2 {
		t.Errorf("agentd calls = %d, want 2 (refusals are not cached)", next.calls)
	}
}

func TestCacheKeysOnSessionToo(t *testing.T) {
	next := &countingSessions{vaults: []string{"vlt_1"}}
	cache := NewCache(next, time.Now)
	_, _ = cache.Vaults(context.Background(), session, "tok")
	_, _ = cache.Vaults(context.Background(), "sesn_01ZZZZZZZZZZZZZZZZZZZZZZ", "tok")
	if next.calls != 2 {
		t.Errorf("agentd calls = %d, want 2 (a token's answer is not reused for another session)", next.calls)
	}
}

func TestCacheDropsExpiredAnswersWhenFull(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	cache := NewCache(&countingSessions{vaults: []string{"vlt_1"}}, func() time.Time { return now })
	for i := range sweepAbove {
		_, _ = cache.Vaults(context.Background(), session, fmt.Sprint("old-", i))
	}
	now = now.Add(CacheTTL)
	_, _ = cache.Vaults(context.Background(), session, "fresh-1")
	_, _ = cache.Vaults(context.Background(), session, "fresh-2")
	if len(cache.entries) != 2 {
		t.Errorf("entries = %d, want 2 (the expired ones dropped once the cache is full)", len(cache.entries))
	}
}

func TestCacheKeepsNoNewAnswerWhenFullOfLiveOnes(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	next := &countingSessions{vaults: []string{"vlt_1"}}
	cache := NewCache(next, func() time.Time { return now })
	for i := range sweepAbove {
		_, _ = cache.Vaults(context.Background(), session, fmt.Sprint("live-", i))
	}
	_, _ = cache.Vaults(context.Background(), session, "extra")
	got, err := cache.Vaults(context.Background(), session, "extra")
	if err != nil || !slices.Equal(got, []string{"vlt_1"}) {
		t.Fatalf("Vaults() = %v, %v; want agentd's answer", got, err)
	}
	if len(cache.entries) != sweepAbove || next.calls != sweepAbove+2 {
		t.Errorf("entries = %d, agentd calls = %d; want %d, %d (the extra answer is not kept)",
			len(cache.entries), next.calls, sweepAbove, sweepAbove+2)
	}
}

func TestCacheAsksAgainAfterExpiry(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	next := &countingSessions{vaults: []string{"vlt_1"}}
	cache := NewCache(next, func() time.Time { return now })
	_, _ = cache.Vaults(context.Background(), session, "tok")
	next.err = ErrRefused
	now = now.Add(CacheTTL - time.Second)
	if _, err := cache.Vaults(context.Background(), session, "tok"); err != nil {
		t.Fatalf("within 60 s: error = %v, want the cached answer", err)
	}
	now = now.Add(time.Second)
	if _, err := cache.Vaults(context.Background(), session, "tok"); !errors.Is(err, ErrRefused) {
		t.Errorf("after 60 s: error = %v, want agentd's refusal", err)
	}
	if next.calls != 2 {
		t.Errorf("agentd calls = %d, want 2", next.calls)
	}
}
