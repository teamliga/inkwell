package api

import (
	"context"
	"fmt"
	"sync"
	"time"

	"inkwell/internal/jobs"
)

// limits counts events per key in fixed windows, in memory: a restart forgets
// them, which is fine for slowing down password guessing. When it holds too
// many keys, expired ones are dropped, then the ones still below their limit;
// only if that isn't enough are all of them dropped. So a flood of distinct
// keys can't grow it without bound, and can't lift a lockout cheaply either.
type limits struct {
	mu   sync.Mutex
	keys map[string]*window
}

type window struct {
	count, max int
	until      time.Time
}

const maxLimitKeys = 50_000

func (l *limits) addLocked(key string, max int, d time.Duration, now time.Time) {
	if l.keys == nil {
		l.keys = map[string]*window{}
	}
	w := l.keys[key]
	if w == nil || !now.Before(w.until) {
		if len(l.keys) >= maxLimitKeys {
			l.prune(now)
		}
		w = &window{until: now.Add(d)}
		l.keys[key] = w
	}
	w.max = max
	w.count++
}

// take counts one event under each key, if none of them is at its limit yet,
// in one step: concurrent requests can't all pass the check before any of
// them is counted. It reports whether the events were counted.
func (l *limits) take(now time.Time, d time.Duration, keys ...limitKey) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if w := l.keys[k.key]; w != nil && now.Before(w.until) && w.count >= k.max {
			return false
		}
	}
	for _, k := range keys {
		l.addLocked(k.key, k.max, d, now)
	}
	return true
}

type limitKey struct {
	key string
	max int
}

// undo takes back one event that take counted, for an attempt that succeeded.
func (l *limits) undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := l.keys[key]; w != nil && w.count > 0 {
		w.count--
	}
}

func (l *limits) prune(now time.Time) {
	l.dropExpired(now)
	if len(l.keys) < maxLimitKeys {
		return
	}
	for k, w := range l.keys {
		if w.count < w.max {
			delete(l.keys, k)
		}
	}
	if len(l.keys) >= maxLimitKeys {
		clear(l.keys)
	}
}

// dropExpired needs the lock.
func (l *limits) dropExpired(now time.Time) int {
	before := len(l.keys)
	for k, w := range l.keys {
		if !now.Before(w.until) {
			delete(l.keys, k)
		}
	}
	return before - len(l.keys)
}

// LimitsJob clears the expired counters every night: their keys hold
// addresses.
func (a *API) LimitsJob() jobs.Job {
	return jobs.Job{Name: "limits", Nightly: true, Run: func(_ context.Context, now time.Time) (string, error) {
		a.limits.mu.Lock()
		defer a.limits.mu.Unlock()
		return fmt.Sprintf("Abgelaufene Zähler entfernt: %d", a.limits.dropExpired(now)), nil
	}}
}
