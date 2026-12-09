package main

import (
	"errors"
	"testing"
	"time"
)

func TestCallAwakeWakesABlankScreenOnlyWhenTheExtensionIsAway(t *testing.T) {
	away := errors.New("no extension")
	t.Run("answering extension", func(t *testing.T) {
		woken := false
		wokeAt, err := callAwakeWith(func() error { return nil }, func() bool { woken = true; return true }, time.Second)
		if err != nil || !wokeAt.IsZero() || woken {
			t.Fatalf("wokeAt=%v err=%v woken=%t", wokeAt, err, woken)
		}
	})
	t.Run("screen not blank", func(t *testing.T) {
		calls := 0
		wokeAt, err := callAwakeWith(func() error { calls++; return away }, func() bool { return false }, time.Second)
		if !errors.Is(err, away) || !wokeAt.IsZero() || calls != 1 {
			t.Fatalf("wokeAt=%v err=%v calls=%d", wokeAt, err, calls)
		}
	})
	t.Run("extension back after the wake", func(t *testing.T) {
		calls := 0
		wokeAt, err := callAwakeWith(func() error {
			calls++
			if calls < 3 {
				return away
			}
			return nil
		}, func() bool { return true }, time.Second)
		if err != nil || wokeAt.IsZero() || calls != 3 {
			t.Fatalf("wokeAt=%v err=%v calls=%d", wokeAt, err, calls)
		}
	})
	t.Run("extension never back", func(t *testing.T) {
		wokeAt, err := callAwakeWith(func() error { return away }, func() bool { return true }, 250*time.Millisecond)
		if !errors.Is(err, away) || wokeAt.IsZero() {
			t.Fatalf("wokeAt=%v err=%v", wokeAt, err)
		}
	})
}

func TestMessageAwakeFor(t *testing.T) {
	if got := messageAwakeFor(20); got != 20*time.Second {
		t.Fatalf("timed message: %v", got)
	}
	if got := messageAwakeFor(0); got != messageAwake {
		t.Fatalf("message without duration: %v", got)
	}
}
