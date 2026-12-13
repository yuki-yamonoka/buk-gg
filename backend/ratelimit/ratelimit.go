// Package ratelimit is a small in-memory fixed-window limiter keyed by a string
// (a person id or a client IP). It is per process, which is enough for one Cloud Run
// instance and still limits abuse when there are several.
package ratelimit

import (
	"sync"
	"time"
)

type window struct {
	start time.Time
	count int
}

// Limiter allows Limit events per Window for each key.
type Limiter struct {
	Limit  int
	Window time.Duration

	mu     sync.Mutex
	keys   map[string]*window
	now    func() time.Time
	lastGC time.Time
}

// New returns a limiter.
func New(limit int, per time.Duration) *Limiter {
	return &Limiter{Limit: limit, Window: per, keys: map[string]*window{}, now: time.Now}
}

// Allow records one event for key and reports whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastGC) > l.Window {
		for k, w := range l.keys {
			if now.Sub(w.start) >= l.Window {
				delete(l.keys, k)
			}
		}
		l.lastGC = now
	}
	w, ok := l.keys[key]
	if !ok || now.Sub(w.start) >= l.Window {
		l.keys[key] = &window{start: now, count: 1}
		return true
	}
	if w.count >= l.Limit {
		return false
	}
	w.count++
	return true
}

// SetClock replaces the clock (tests).
func (l *Limiter) SetClock(now func() time.Time) {
	l.mu.Lock()
	l.now = now
	l.mu.Unlock()
}
