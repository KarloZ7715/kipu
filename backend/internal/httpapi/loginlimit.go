package httpapi

import (
	"container/list"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// LoginLimits bounds attempts on POST /auth/login. Zero fields take the default.
// The counters live in memory, so they assume a single API instance.
type LoginLimits struct {
	// EmailFailures is the failed logins one email may have per FailureWindow (5).
	EmailFailures int
	// IPFailures is the failed logins one client IP may have per FailureWindow (20).
	IPFailures int
	// FailureWindow starts at a key's first failure (15 minutes).
	FailureWindow time.Duration
	// IPRequests is the logins, successful or not, one client IP may attempt per
	// RequestWindow (30).
	IPRequests int
	// RequestWindow starts at an IP's first request (5 minutes).
	RequestWindow time.Duration
	// MaxEntries is the keys each counter tracks before dropping the oldest (10000).
	MaxEntries int
}

func (l LoginLimits) withDefaults() LoginLimits {
	if l.EmailFailures <= 0 {
		l.EmailFailures = 5
	}
	if l.IPFailures <= 0 {
		l.IPFailures = 20
	}
	if l.FailureWindow <= 0 {
		l.FailureWindow = 15 * time.Minute
	}
	if l.IPRequests <= 0 {
		l.IPRequests = 30
	}
	if l.RequestWindow <= 0 {
		l.RequestWindow = 5 * time.Minute
	}
	if l.MaxEntries <= 0 {
		l.MaxEntries = 10_000
	}
	return l
}

type loginResult int

const (
	// loginAborted did not check the credentials, or failed for another reason.
	loginAborted loginResult = iota
	loginRejected
	loginAccepted
)

type loginLimiter struct {
	now func() time.Time

	mu            sync.Mutex
	emailFailures *windowCounter
	ipFailures    *windowCounter
	ipRequests    *windowCounter
}

func newLoginLimiter(limits LoginLimits, now func() time.Time) *loginLimiter {
	l := limits.withDefaults()
	return &loginLimiter{
		now:           now,
		emailFailures: newWindowCounter(l.EmailFailures, l.FailureWindow, l.MaxEntries),
		ipFailures:    newWindowCounter(l.IPFailures, l.FailureWindow, l.MaxEntries),
		ipRequests:    newWindowCounter(l.IPRequests, l.RequestWindow, l.MaxEntries),
	}
}

// admit decides whether a login may run. When blocked, it returns how long to
// wait and a nil done. Otherwise the attempt counts as a failure right away, so
// that concurrent guesses cannot all pass the check, and the caller must report
// the result to done, which takes the failure back unless it was rejected.
func (l *loginLimiter) admit(clientIP, email string) (done func(loginResult), retryAfter time.Duration) {
	ip := ipKey(clientIP)
	// The same normalization as auth_identities.email_normalized.
	email = strings.ToLower(strings.TrimSpace(email))

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	retryAfter = max(
		l.emailFailures.retryAfter(email, now),
		l.ipFailures.retryAfter(ip, now),
		l.ipRequests.retryAfter(ip, now),
	)
	if retryAfter > 0 {
		return nil, retryAfter
	}

	l.ipRequests.add(ip, now)
	emailHit := l.emailFailures.add(email, now)
	ipHit := l.ipFailures.add(ip, now)

	return func(result loginResult) {
		l.mu.Lock()
		defer l.mu.Unlock()

		switch result {
		case loginAccepted:
			l.emailFailures.reset(email)
			l.ipFailures.takeBack(ipHit)
		case loginAborted:
			l.emailFailures.takeBack(emailHit)
			l.ipFailures.takeBack(ipHit)
		}
	}, 0
}

// ipKey groups IPv6 addresses by /64, since one client usually holds a whole one.
func ipKey(clientIP string) string {
	addr, err := netip.ParseAddr(clientIP)
	if err != nil || !addr.Is6() {
		return clientIP
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

// windowCounter counts hits per key in fixed windows. It is not safe for
// concurrent use.
type windowCounter struct {
	limit      int
	window     time.Duration
	maxEntries int
	entries    map[string]*list.Element
	// order holds the windows oldest first, which is also the order they expire.
	order *list.List
}

type window struct {
	key   string
	start time.Time
	hits  int
}

func newWindowCounter(limit int, length time.Duration, maxEntries int) *windowCounter {
	return &windowCounter{
		limit:      limit,
		window:     length,
		maxEntries: maxEntries,
		entries:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

// retryAfter returns how long key stays blocked, or zero if it may proceed.
func (c *windowCounter) retryAfter(key string, now time.Time) time.Duration {
	el, ok := c.entries[key]
	if !ok {
		return 0
	}
	w := el.Value.(*window)
	left := w.start.Add(c.window).Sub(now)
	if left <= 0 {
		c.reset(key)
		return 0
	}
	if w.hits < c.limit {
		return 0
	}
	return left
}

// add counts a hit on key. Call retryAfter first, which drops an expired window.
func (c *windowCounter) add(key string, now time.Time) *window {
	if el, ok := c.entries[key]; ok {
		w := el.Value.(*window)
		w.hits++
		return w
	}
	if len(c.entries) >= c.maxEntries {
		c.reset(c.order.Front().Value.(*window).key)
	}
	w := &window{key: key, start: now, hits: 1}
	c.entries[key] = c.order.PushBack(w)
	return w
}

// takeBack removes a hit from w, unless its window is already gone.
func (c *windowCounter) takeBack(w *window) {
	el, ok := c.entries[w.key]
	if !ok || el.Value.(*window) != w {
		return
	}
	if w.hits--; w.hits == 0 {
		c.reset(w.key)
	}
}

func (c *windowCounter) reset(key string) {
	if el, ok := c.entries[key]; ok {
		c.order.Remove(el)
		delete(c.entries, key)
	}
}
