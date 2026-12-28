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
		if len(c.entries) != maxEntries || c.order.Len() != maxEntries {
			t.Errorf("%s: tracks %d keys and %d windows, want %d", name, len(c.entries), c.order.Len(), maxEntries)
		}
	}
	if _, ok := l.emailFailures.entries["user0@example.com"]; ok {
		t.Error("the oldest key was kept")
	}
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
