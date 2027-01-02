package api

import (
	"fmt"
	"testing"
	"time"
)

func TestLimitsTakeAndUndo(t *testing.T) {
	var l limits
	now := time.Now()
	a, b := limitKey{"a", 2}, limitKey{"b", 3}
	for range 2 {
		if !l.take(now, time.Minute, a, b) {
			t.Fatal("take refused below the limit")
		}
	}
	// a is at its limit: nothing is counted, b included.
	if l.take(now, time.Minute, a, b) {
		t.Fatal("take passed at the limit")
	}
	if got := l.keys["b"].count; got != 2 {
		t.Fatalf("b counted %d, want 2", got)
	}
	l.undo("a")
	if !l.take(now, time.Minute, a, b) {
		t.Fatal("take refused after undo")
	}
	if !l.take(now.Add(time.Minute), time.Minute, a) {
		t.Fatal("window didn't end")
	}
}

// A flood of distinct keys drops the ones below their limit before it would
// lift a lockout.
func TestLimitsPruneKeepsLockouts(t *testing.T) {
	var l limits
	now := time.Now()
	locked := limitKey{"locked", 1}
	l.take(now, time.Hour, locked)
	for i := range maxLimitKeys + 10 {
		l.take(now, time.Hour, limitKey{fmt.Sprint("k", i), 5})
	}
	if l.take(now, time.Hour, locked) {
		t.Fatal("the flood lifted the lockout")
	}
	if len(l.keys) > maxLimitKeys {
		t.Fatalf("%d keys", len(l.keys))
	}
}

func TestLimitsJobDropsOnlyExpiredKeys(t *testing.T) {
	a := &API{}
	now := time.Now()
	a.limits.take(now.Add(-time.Hour), time.Minute, limitKey{"login:192.0.2.1", 5})
	a.limits.take(now, time.Hour, limitKey{"login:192.0.2.2", 5})
	if _, err := a.LimitsJob().Run(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if len(a.limits.keys) != 1 || a.limits.keys["login:192.0.2.2"] == nil {
		t.Fatalf("left %v", a.limits.keys)
	}
}
