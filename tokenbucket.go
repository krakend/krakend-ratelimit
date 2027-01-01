package krakendrate

import (
	"sync"
	"time"
)

// NewTokenBucket returns a token bucket with the given rate and capacity, using the default clock and
// an initial stock of cap
func NewTokenBucket(rate float64, capacity uint64) *TokenBucket {
	return NewTokenBucketWithClock(rate, capacity, nil)
}

// Clock defines the interface for clock sources
type Clock interface {
	Now() time.Time
	Since(time.Time) time.Duration
}

// NewTokenBucketWithClock returns a token bucket with the given rate, capacity, and clock and
// an initial stock of capacity
func NewTokenBucketWithClock(rate float64, capacity uint64, c Clock) *TokenBucket {
	return NewTokenBucketWithInitialStock(rate, capacity, capacity, c)
}

// NewTokenBucketWithInitialStock returns a token bucket with the given rate, capacity, clock
// and initial stock
func NewTokenBucketWithInitialStock(r float64, capacity, i uint64, c Clock) *TokenBucket {
	if c == nil {
		c = defaultClock{}
	}
	if capacity < 1 {
		capacity = 1
	}
	if i > capacity {
		i = capacity
	}
	if r < 1e-9 {
		r = 1e-9
	}

	return &TokenBucket{
		fillInterval: time.Duration(int64(1e9 / r)),
		capacity:     capacity,
		clock:        c,
		tokens:       i,
		lastRefill:   c.Now(),
		mu:           new(sync.Mutex),
	}
}

func NewTokenBucketBuilder(rate float64, capacity, initialStock uint64, clk Clock) LimiterBuilderFn {
	// we do not call NewTokenBucketWithIntialStock inside the returned function to
	// avoid the following block of checks that can be done just once
	if clk == nil {
		clk = defaultClock{}
	}
	if capacity < 1 {
		capacity = 1
	}
	if initialStock > capacity {
		initialStock = capacity
	}
	if rate < 1e-9 {
		rate = 1e-9
	}
	fillInterval := time.Duration(int64(1e9 / rate))

	return func() interface{} {
		return &TokenBucket{
			fillInterval: fillInterval,
			capacity:     capacity,
			clock:        clk,
			tokens:       initialStock,
			lastRefill:   clk.Now(),
			mu:           new(sync.Mutex),
		}
	}
}

// TokenBucket is an implementation of the token bucket pattern
type TokenBucket struct {
	fillInterval time.Duration
	capacity     uint64
	tokens       uint64
	clock        Clock
	lastRefill   time.Time
	mu           *sync.Mutex
}

// Allow flags if the current request can be processed or not. It updates the internal state if
// the request can be processed
func (t *TokenBucket) Allow() bool {
	t.mu.Lock()
	r := t.canConsume()
	t.mu.Unlock()
	return r
}

func (t *TokenBucket) canConsume() bool {
	if elapsed := t.clock.Since(t.lastRefill); elapsed >= t.fillInterval {
		tokensToAdd := uint64(elapsed / t.fillInterval)
		t.lastRefill = t.lastRefill.Add(time.Duration(tokensToAdd) * t.fillInterval)

		if tokensToAdd >= t.capacity-t.tokens {
			t.tokens = t.capacity
		} else {
			t.tokens += tokensToAdd
		}
	}

	if t.tokens == 0 {
		return false
	}

	t.tokens--
	return true
}

type defaultClock struct{}

func (defaultClock) Now() time.Time {
	return time.Now()
}

func (defaultClock) Since(t time.Time) time.Duration {
	return time.Since(t)
}
