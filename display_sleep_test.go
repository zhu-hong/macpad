package main

import (
	"errors"
	"testing"
	"time"
)

func TestAllOnlineDisplaysAsleepRequiresEveryOnlineDisplay(t *testing.T) {
	cases := []struct {
		name       string
		online     int
		asleep     int
		wantAsleep bool
	}{
		{name: "no display connected", online: 0, asleep: 0, wantAsleep: false},
		{name: "one of two displays awake", online: 2, asleep: 1, wantAsleep: false},
		{name: "all displays awake", online: 2, asleep: 0, wantAsleep: false},
		{name: "all displays asleep", online: 2, asleep: 2, wantAsleep: true},
		{name: "single display asleep", online: 1, asleep: 1, wantAsleep: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := allOnlineDisplaysAsleep(tc.online, tc.asleep); got != tc.wantAsleep {
				t.Fatalf("allOnlineDisplaysAsleep(%d, %d) = %v, want %v",
					tc.online, tc.asleep, got, tc.wantAsleep)
			}
		})
	}
}

func TestDisplaySleepGateWakesOnlyForTheFirstBurst(t *testing.T) {
	now := time.Unix(1_000, 0)
	asleep := true
	wakeCalls := 0
	gate := &displaySleepGate{
		allAsleep: func() bool { return asleep },
		declareUserActivity: func() error {
			wakeCalls++
			asleep = false
			return nil
		},
		now: func() time.Time { return now },
	}

	if !gate.shouldSuppressInput() {
		t.Fatal("the input that wakes the display must be suppressed")
	}
	if wakeCalls != 1 {
		t.Fatalf("wake calls = %d, want 1", wakeCalls)
	}

	now = now.Add(100 * time.Millisecond)
	if !gate.shouldSuppressInput() {
		t.Fatal("the rest of the waking burst must stay suppressed even after the display wakes")
	}
	if wakeCalls != 1 {
		t.Fatalf("wake calls inside the same burst = %d, want 1", wakeCalls)
	}

	now = now.Add(displayInputBurstGap)
	if gate.shouldSuppressInput() {
		t.Fatal("a fresh burst after the display is awake should be accepted")
	}
}

func TestDisplaySleepGateChecksStateOnlyOncePerBurstWhenAwake(t *testing.T) {
	now := time.Unix(2_000, 0)
	checks := 0
	gate := &displaySleepGate{
		allAsleep: func() bool {
			checks++
			return false
		},
		declareUserActivity: func() error {
			t.Fatal("user activity must not be declared while a display is awake")
			return nil
		},
		now: func() time.Time { return now },
	}

	if gate.shouldSuppressInput() {
		t.Fatal("awake displays must not suppress input")
	}
	for range 4 {
		now = now.Add(50 * time.Millisecond)
		if gate.shouldSuppressInput() {
			t.Fatal("input in the same awake burst must not be suppressed")
		}
	}
	if checks != 1 {
		t.Fatalf("display state checks in one burst = %d, want 1", checks)
	}

	now = now.Add(displayInputBurstGap)
	if gate.shouldSuppressInput() {
		t.Fatal("new awake burst should still be accepted")
	}
	if checks != 2 {
		t.Fatalf("display state checks after a gap = %d, want 2", checks)
	}
}

func TestDisplaySleepGateRetriesWakeAtMostOncePerSecond(t *testing.T) {
	now := time.Unix(3_000, 0)
	wakeCalls := 0
	gate := &displaySleepGate{
		allAsleep: func() bool { return true },
		declareUserActivity: func() error {
			wakeCalls++
			return nil
		},
		now: func() time.Time { return now },
	}

	if !gate.shouldSuppressInput() || wakeCalls != 1 {
		t.Fatalf("first asleep input: suppress=true, wakeCalls=%d; want true, 1", wakeCalls)
	}
	now = now.Add(displayInputBurstGap)
	if !gate.shouldSuppressInput() || wakeCalls != 1 {
		t.Fatalf("retry within one second should not call wake again; wakeCalls=%d", wakeCalls)
	}
	now = now.Add(displayInputBurstGap)
	if !gate.shouldSuppressInput() || wakeCalls != 1 {
		t.Fatalf("retry at 600ms should not call wake again; wakeCalls=%d", wakeCalls)
	}
	now = now.Add(displayWakeRetryInterval)
	if !gate.shouldSuppressInput() || wakeCalls != 2 {
		t.Fatalf("retry after one second should call wake again; wakeCalls=%d", wakeCalls)
	}
}

func TestDisplaySleepGateRearmsAfterDisplayWakes(t *testing.T) {
	now := time.Unix(4_000, 0)
	asleep := true
	wakeCalls := 0
	gate := &displaySleepGate{
		allAsleep: func() bool { return asleep },
		declareUserActivity: func() error {
			wakeCalls++
			asleep = false
			return nil
		},
		now: func() time.Time { return now },
	}

	if !gate.shouldSuppressInput() {
		t.Fatal("asleep display should suppress the waking burst")
	}
	now = now.Add(displayInputBurstGap)
	if gate.shouldSuppressInput() {
		t.Fatal("awake display should accept a new burst")
	}

	asleep = true
	now = now.Add(displayInputBurstGap)
	if !gate.shouldSuppressInput() {
		t.Fatal("a later sleep episode should suppress input again")
	}
	if wakeCalls != 2 {
		t.Fatalf("wake calls after rearming = %d, want 2", wakeCalls)
	}
}

func TestDisplaySleepGateKeepsSuppressingWhenWakeFails(t *testing.T) {
	gate := &displaySleepGate{
		allAsleep:           func() bool { return true },
		declareUserActivity: func() error { return errors.New("wake failed") },
		now:                 func() time.Time { return time.Unix(5_000, 0) },
	}

	if !gate.shouldSuppressInput() {
		t.Fatal("input must not leak through when declaring user activity fails")
	}
}
