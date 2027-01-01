package krakendrate

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	return c.now
}

func (c *fakeClock) Since(t time.Time) time.Duration {
	return c.now.Sub(t)
}

func (c *fakeClock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
}

func countAllowed(tb *TokenBucket, attempts int) int {
	allowed := 0
	for i := 0; i < attempts; i++ {
		if tb.Allow() {
			allowed++
		}
	}
	return allowed
}

func TestTokenBucket_IdleFullBucketBurst(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithClock(1, 10, clk)

	clk.Advance(60 * time.Second)

	if got := countAllowed(tb, 100); got != 10 {
		t.Fatalf("idle full bucket: admitted %d of 100 at the same instant, want 10", got)
	}
}

func TestTokenBucket_IdlePartialBucketBurst(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithClock(1, 10, clk)

	if got := countAllowed(tb, 3); got != 3 {
		t.Fatalf("initial consume: admitted %d, want 3", got)
	}

	clk.Advance(60 * time.Second)

	if got := countAllowed(tb, 100); got != 10 {
		t.Fatalf("idle partial bucket: admitted %d of 100 at the same instant, want 10", got)
	}
}

func TestTokenBucket_IdleDrainedBucketBurst(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithClock(1, 10, clk)

	if got := countAllowed(tb, 10); got != 10 {
		t.Fatalf("initial drain: admitted %d, want 10", got)
	}

	clk.Advance(60 * time.Second)

	if got := countAllowed(tb, 100); got != 10 {
		t.Fatalf("idle drained bucket: admitted %d of 100 at the same instant, want 10", got)
	}
}

func TestTokenBucket_PartialRefillAndSubIntervalCarryover(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithClock(1, 10, clk)

	// Drain 5 tokens, leaving 5.
	if got := countAllowed(tb, 5); got != 5 {
		t.Fatalf("initial drain: admitted %d, want 5", got)
	}

	// Advance 2.5s -> should refill 2 tokens (total 7) and keep 0.5s progress.
	clk.Advance(2500 * time.Millisecond)

	if got := countAllowed(tb, 20); got != 7 {
		t.Fatalf("after 2.5s: admitted %d, want 7", got)
	}

	// Advance another 0.5s -> accumulated 1.0s since last refill -> 1 token.
	clk.Advance(500 * time.Millisecond)

	if got := countAllowed(tb, 5); got != 1 {
		t.Fatalf("after +0.5s: admitted %d, want 1", got)
	}
}

func TestTokenBucket_PartialRefillCappedAtCapacity(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithClock(1, 10, clk)

	if got := countAllowed(tb, 3); got != 3 {
		t.Fatalf("initial consume: admitted %d, want 3", got)
	}

	// 7 tokens remain; advancing 5s would yield 5 tokens, must cap at capacity (10).
	clk.Advance(5 * time.Second)

	if got := countAllowed(tb, 20); got != 10 {
		t.Fatalf("partial refill capped: admitted %d, want 10", got)
	}
}

func TestTokenBucket_NegativeElapsedDoesNotRefill(t *testing.T) {
	clk := &fakeClock{now: time.Unix(100, 0)}
	tb := NewTokenBucketWithInitialStock(1, 10, 0, clk)

	clk.Advance(-10 * time.Second)

	if tb.Allow() {
		t.Fatal("expected negative elapsed duration not to refill empty bucket")
	}
}

func TestTokenBucket_InitialStockZero(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithInitialStock(2, 5, 0, clk) // 2 req/s => 500ms/token

	if tb.Allow() {
		t.Fatal("expected initial call with 0 stock to be rejected")
	}

	clk.Advance(1200 * time.Millisecond) // 2 tokens refilled, 200ms remainder

	if got := countAllowed(tb, 5); got != 2 {
		t.Fatalf("after 1.2s: admitted %d, want 2", got)
	}

	clk.Advance(300 * time.Millisecond) // 200ms + 300ms = 500ms => 1 token

	if !tb.Allow() {
		t.Fatal("expected 1 token after sub-interval completion")
	}
	if tb.Allow() {
		t.Fatal("expected no extra tokens after consuming refilled token")
	}
}

func TestTokenBucket_Builder(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	builder := NewTokenBucketBuilder(1, 5, 2, clk)
	tb, ok := builder().(*TokenBucket)
	if !ok {
		t.Fatal("expected builder to return *TokenBucket")
	}

	if got := countAllowed(tb, 5); got != 2 {
		t.Fatalf("initial stock from builder: admitted %d, want 2", got)
	}

	clk.Advance(10 * time.Second)

	if got := countAllowed(tb, 10); got != 5 {
		t.Fatalf("after idle from builder: admitted %d, want 5", got)
	}
}

func TestTokenBucket_ConcurrentBurst(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	tb := NewTokenBucketWithClock(1, 20, clk)
	clk.Advance(60 * time.Second)

	var admitted atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tb.Allow() {
				admitted.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := admitted.Load(); got != 20 {
		t.Fatalf("concurrent burst after idle: admitted %d, want 20", got)
	}
}
