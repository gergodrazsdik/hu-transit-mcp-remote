package limit

import (
	"strings"
	"testing"
	"time"
)

func TestPerUserRate(t *testing.T) {
	l := New(Config{PerUserPerMinute: 6}) // burst 2, then one every 10 s
	now := time.Date(2026, 11, 9, 8, 0, 0, 0, time.UTC)
	for i := range 2 {
		if err := l.Allow("a", now); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	err := l.Allow("a", now)
	if err == nil || !strings.Contains(err.Error(), "try again in 10 seconds") {
		t.Errorf("third call: %v", err)
	}
	if err := l.Allow("b", now); err != nil {
		t.Errorf("another user: %v", err)
	}
	if err := l.Allow("a", now.Add(10*time.Second)); err != nil {
		t.Errorf("after the wait: %v", err)
	}
}

func TestGlobalRateRefundsTheUsersToken(t *testing.T) {
	l := New(Config{PerUserPerMinute: 60, GlobalPerMinute: 3}) // global burst 1
	now := time.Date(2026, 11, 9, 8, 0, 0, 0, time.UTC)
	if err := l.Allow("a", now); err != nil {
		t.Fatal(err)
	}
	for range 30 { // refused globally: must not use up a's own allowance
		if err := l.Allow("a", now); err == nil {
			t.Fatal("global limit not applied")
		}
	}
	if err := l.Allow("a", now.Add(20*time.Second)); err != nil {
		t.Errorf("after the global wait: %v", err)
	}
}

func TestDailyCapResetsAtMidnight(t *testing.T) {
	budapest, _ := time.LoadLocation("Europe/Budapest")
	l := New(Config{PerDay: 2, Location: budapest})
	evening := time.Date(2026, 11, 9, 23, 0, 0, 0, budapest)
	for range 2 {
		if err := l.Allow("a", evening); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Allow("b", evening); err == nil || !strings.Contains(err.Error(), "Daily limit of 2") {
		t.Errorf("over the cap: %v", err)
	}
	if err := l.Allow("a", evening.Add(time.Hour)); err != nil {
		t.Errorf("next day: %v", err)
	}
}
