package httpapi

import (
	"fmt"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("172.16.0.0/12")}

	tests := []struct {
		name      string
		trusted   []netip.Prefix
		remote    string
		forwarded []string
		want      string
	}{
		{name: "ignores the header when no proxy is trusted", remote: "127.0.0.1:5000", forwarded: []string{"9.9.9.9"}, want: "127.0.0.1"},
		{name: "ignores the header from an untrusted peer", trusted: trusted, remote: "203.0.113.7:5000", forwarded: []string{"9.9.9.9"}, want: "203.0.113.7"},
		{name: "reads the client behind a proxy chain", trusted: trusted, remote: "127.0.0.1:5000", forwarded: []string{"9.9.9.9, 198.51.100.4, 172.18.0.3"}, want: "198.51.100.4"},
		{name: "reads every header line", trusted: trusted, remote: "127.0.0.1:5000", forwarded: []string{"9.9.9.9, 198.51.100.4", "172.18.0.3"}, want: "198.51.100.4"},
		{name: "stops at an invalid hop", trusted: trusted, remote: "127.0.0.1:5000", forwarded: []string{"9.9.9.9, unknown, 172.18.0.3"}, want: "172.18.0.3"},
		{name: "keeps the peer without a header", trusted: trusted, remote: "127.0.0.1:5000", want: "127.0.0.1"},
		{name: "unmaps an IPv4 peer", trusted: trusted, remote: "[::ffff:127.0.0.1]:5000", forwarded: []string{"198.51.100.4"}, want: "198.51.100.4"},
		{name: "unmaps an IPv4-mapped client hop", trusted: trusted, remote: "127.0.0.1:5000", forwarded: []string{"9.9.9.9, ::ffff:198.51.100.4"}, want: "198.51.100.4"},
		{name: "trusts an IPv4-mapped proxy hop", trusted: trusted, remote: "127.0.0.1:5000", forwarded: []string{"198.51.100.4, ::ffff:172.18.0.3"}, want: "198.51.100.4"},
		{name: "drops the port of an IPv6 peer", remote: "[2001:db8::1]:5000", want: "2001:db8::1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "POST", "/auth/login", nil)
			r.RemoteAddr = tt.remote
			for _, value := range tt.forwarded {
				r.Header.Add("X-Forwarded-For", value)
			}
			if got := clientIP(r, tt.trusted); got != tt.want {
				t.Fatalf("clientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoginLimiterBoundsTrackedKeys(t *testing.T) {
	const maxEntries = 50
	l := newLoginLimiter(LoginLimits{MaxEntries: maxEntries}, time.Now)

	for i := range maxEntries * 10 {
		done, _ := l.admit(fmt.Sprintf("10.0.%d.%d", i/256, i%256), fmt.Sprintf("user%d@example.com", i))
		done(loginRejected)
	}

	for name, c := range map[string]*windowCounter{"email": l.emailFailures, "ip failures": l.ipFailures, "ip requests": l.ipRequests} {
		if len(c.entries) != maxEntries || c.byStart.Len() != maxEntries {
			t.Errorf("%s: tracks %d keys and %d windows, want %d", name, len(c.entries), c.byStart.Len(), maxEntries)
		}
	}
	if _, ok := l.emailFailures.entries["user0@example.com"]; ok {
		t.Error("the oldest key was kept")
	}
}

func TestLoginLimiterEviction(t *testing.T) {
	const maxEntries = 50
	limits := LoginLimits{EmailFailures: 2, MaxEntries: maxEntries}
	reject := func(l *loginLimiter, ip, email string) {
		t.Helper()
		done, _ := l.admit(ip, email)
		if done == nil {
			t.Fatalf("%s was blocked", email)
		}
		done(loginRejected)
	}
	spray := func(l *loginLimiter, keys int) {
		t.Helper()
		for i := range keys {
			reject(l, fmt.Sprintf("10.1.%d.%d", i/256, i%256), fmt.Sprintf("spray%d@example.com", i))
		}
	}
	blocked := func(l *loginLimiter, email string) bool {
		done, _ := l.admit("10.2.0.1", email)
		if done != nil {
			done(loginAborted)
		}
		return done == nil
	}

	t.Run("keeps a blocked key through a spray of new ones", func(t *testing.T) {
		l := newLoginLimiter(limits, time.Now)
		reject(l, "10.0.0.1", "victim@example.com")
		reject(l, "10.0.0.1", "victim@example.com")
		spray(l, maxEntries*3)
		if !blocked(l, "victim@example.com") {
			t.Fatal("the spray evicted the blocked key")
		}
	})

	t.Run("drops the oldest blocked key when all are blocked", func(t *testing.T) {
		l := newLoginLimiter(LoginLimits{EmailFailures: 1, MaxEntries: maxEntries}, time.Now)
		spray(l, maxEntries+1)
		if blocked(l, "spray0@example.com") {
			t.Fatal("the oldest blocked key was kept")
		}
		if !blocked(l, "spray2@example.com") {
			t.Fatal("a newer blocked key was dropped")
		}
	})

	t.Run("drops an expired blocked key before a live one", func(t *testing.T) {
		now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
		l := newLoginLimiter(LoginLimits{EmailFailures: 2, MaxEntries: 2}, func() time.Time { return now })
		reject(l, "10.0.0.1", "old@example.com")
		reject(l, "10.0.0.1", "old@example.com")
		now = now.Add(time.Hour)
		reject(l, "10.0.0.2", "live@example.com")
		reject(l, "10.0.0.3", "new@example.com")
		reject(l, "10.0.0.4", "live@example.com")
		if !blocked(l, "live@example.com") {
			t.Fatal("the live key was dropped instead of the expired one")
		}
	})
}

func TestLoginLimiterResults(t *testing.T) {
	limits := LoginLimits{EmailFailures: 2, IPFailures: 100, IPRequests: 100}

	t.Run("counts attempts in progress", func(t *testing.T) {
		l := newLoginLimiter(limits, time.Now)
		l.admit("10.0.0.1", "a@example.com")
		l.admit("10.0.0.2", "a@example.com")
		if done, wait := l.admit("10.0.0.3", "a@example.com"); done != nil || wait <= 0 {
			t.Fatal("a third concurrent attempt was admitted")
		}
	})

	t.Run("does not count an aborted attempt as a failure", func(t *testing.T) {
		l := newLoginLimiter(limits, time.Now)
		for range 5 {
			done, _ := l.admit("10.0.0.1", "a@example.com")
			if done == nil {
				t.Fatal("aborted attempts blocked the email")
			}
			done(loginAborted)
		}
	})

	t.Run("a success keeps the attempts still in progress", func(t *testing.T) {
		l := newLoginLimiter(limits, time.Now)
		success, _ := l.admit("10.0.0.1", "a@example.com")
		guess, _ := l.admit("10.0.0.2", "a@example.com")
		success(loginAccepted)
		guess(loginRejected)

		next, _ := l.admit("10.0.0.3", "a@example.com")
		if next == nil {
			t.Fatal("the success still counts as a failure")
		}
		next(loginRejected)
		if done, _ := l.admit("10.0.0.4", "a@example.com"); done != nil {
			t.Fatal("the rejection that finished after the success was not counted")
		}
	})

	t.Run("groups IPv6 addresses by /64", func(t *testing.T) {
		l := newLoginLimiter(LoginLimits{IPRequests: 1}, time.Now)
		l.admit("2001:db8::1", "a@example.com")
		if done, _ := l.admit("2001:db8::2", "b@example.com"); done != nil {
			t.Fatal("a second address of the same /64 was admitted")
		}
		if done, _ := l.admit("2001:db8:0:1::1", "c@example.com"); done == nil {
			t.Fatal("another /64 was blocked")
		}
	})
}
