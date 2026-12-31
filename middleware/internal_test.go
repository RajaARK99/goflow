package middleware

import (
	"fmt"
	"testing"
	"time"
)

func TestMemoryStoreRefills(t *testing.T) {
	var s MemoryStore
	start := time.Unix(1000, 0)
	for _, tt := range []struct {
		after, wait time.Duration
	}{{0, 0}, {0, 0}, {0, 5 * time.Second}, {4 * time.Second, time.Second}, {5 * time.Second, 0}, {5 * time.Second, 5 * time.Second}, {time.Minute, 0}, {time.Minute, 0}, {time.Minute, 5 * time.Second}} {
		if got := s.take("a", 2, 10*time.Second, start.Add(tt.after)); got != tt.wait {
			t.Errorf("after %v: wait %v, want %v", tt.after, got, tt.wait)
		}
	}
}

func TestMemoryStoreIsBounded(t *testing.T) {
	var s MemoryStore
	count := func() (n int) {
		for i := range s.shards {
			n += len(s.shards[i].full)
		}
		return n
	}
	now := time.Unix(1000, 0)
	for i := range 300_000 {
		s.take(fmt.Sprint(i), 1, time.Hour, now)
	}
	if n := count(); n > 101_000 {
		t.Errorf("%d clients are remembered", n)
	}
	// Later, new clients push out those that no longer matter.
	for i := range 50_000 {
		s.take(fmt.Sprint("new", i), 1, time.Hour, now.Add(2*time.Hour))
	}
	if n := count(); n > 60_000 {
		t.Errorf("%d clients are remembered after a while", n)
	}
}
