// Package limit caps tool calls: a rate per user, a rate across users, and a daily total, so a
// runaway client can't spend the BKK key's quota. In memory: one replica is all there is.
package limit

import (
	"fmt"
	"math"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Config sets the limits; zero turns one off.
type Config struct {
	PerUserPerMinute int
	GlobalPerMinute  int
	PerDay           int
	// Location decides when a day starts (default UTC).
	Location *time.Location
}

// Limiter checks calls against Config. Make it with New.
type Limiter struct {
	cfg    Config
	global *rate.Limiter

	mu    sync.Mutex
	users map[string]*rate.Limiter
	day   string
	count int
}

// New returns a limiter.
func New(cfg Config) *Limiter {
	if cfg.Location == nil {
		cfg.Location = time.UTC
	}
	l := &Limiter{cfg: cfg, users: map[string]*rate.Limiter{}}
	if cfg.GlobalPerMinute > 0 {
		l.global = perMinute(cfg.GlobalPerMinute)
	}
	return l
}

// perMinute allows n a minute, up to a third of them at once.
func perMinute(n int) *rate.Limiter {
	return rate.NewLimiter(rate.Every(time.Minute/time.Duration(n)), max(1, n/3))
}

// Error is a refused call; its message says which limit and when to retry.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

// Allow counts a call by user at now, or refuses it.
func (l *Limiter) Allow(user string, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if day := now.In(l.cfg.Location).Format(time.DateOnly); day != l.day {
		l.day, l.count = day, 0
		clear(l.users) // also bounds the map
	}
	if l.cfg.PerDay > 0 && l.count >= l.cfg.PerDay {
		return &Error{fmt.Sprintf("Daily limit of %d tool calls reached; it resets at midnight.", l.cfg.PerDay)}
	}
	var u *rate.Limiter
	if l.cfg.PerUserPerMinute > 0 {
		if u = l.users[user]; u == nil {
			u = perMinute(l.cfg.PerUserPerMinute)
			l.users[user] = u
		}
	}
	// Reserve from both, and give the tokens back if either refuses.
	var reservations []*rate.Reservation
	for _, lim := range []*rate.Limiter{u, l.global} {
		if lim == nil {
			continue
		}
		r := lim.ReserveN(now, 1)
		if r.OK() && r.DelayFrom(now) == 0 {
			reservations = append(reservations, r)
			continue
		}
		wait := r.DelayFrom(now)
		r.CancelAt(now)
		for _, prev := range reservations {
			prev.CancelAt(now)
		}
		return &Error{fmt.Sprintf("Too many tool calls; try again in %d seconds.", max(1, int(math.Ceil(wait.Seconds()))))}
	}
	l.count++
	return nil
}
