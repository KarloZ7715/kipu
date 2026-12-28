package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
)

// countingGate verifies passwords for real and counts how often it does.
func countingGate(calls *atomic.Int64) httpapi.Option {
	return httpapi.WithPasswordGate(auth.NewPasswordGate(0, 0, func(password, encoded string) (bool, error) {
		calls.Add(1)
		return auth.VerifyPassword(password, encoded)
	}))
}

func postLogin(t *testing.T, h http.Handler, email, password string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{"email": email, "password": password}, nil, headers)
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("POST /auth/login = %d, want %d (body=%s)", rec.Code, status, rec.Body.String())
	}
}

func unknownEmail() string {
	return "nobody-" + uuid.NewString() + "@example.com"
}

func TestLoginRateLimitPerEmail(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		acct := seedAccount(ctx, t, tx, "CorrectPass99!")
		now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
		var verified atomic.Int64
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true),
			countingGate(&verified), httpapi.WithClock(func() time.Time { return now }))

		// A success clears the failures before it.
		for range 4 {
			wantStatus(t, postLogin(t, h, acct.email, "wrong", nil), http.StatusUnauthorized)
		}
		wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusOK)

		// Case and surrounding spaces do not give a new budget.
		variants := []string{acct.email, strings.ToUpper(acct.email), " " + acct.email, acct.email + " ", "  " + strings.ToUpper(acct.email) + "  "}
		for _, email := range variants {
			wantStatus(t, postLogin(t, h, email, "wrong", nil), http.StatusUnauthorized)
		}

		before := verified.Load()
		now = now.Add(time.Minute + 500*time.Millisecond)
		for _, email := range variants {
			rec := postLogin(t, h, email, acct.password, nil)
			wantStatus(t, rec, http.StatusTooManyRequests)
			if got := rec.Header().Get("Retry-After"); got != "840" {
				t.Fatalf("Retry-After = %q, want 840 (the rest of the window, rounded up)", got)
			}
		}
		if got := verified.Load(); got != before {
			t.Fatalf("blocked logins verified the password %d times", got-before)
		}

		// Another email from the same address is not affected.
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", nil), http.StatusUnauthorized)

		now = now.Add(14 * time.Minute)
		wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusOK)
	})
}

func TestLoginRateLimitPerIP(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name   string
		limits httpapi.LoginLimits
		window time.Duration
	}{
		{name: "failed logins", limits: httpapi.LoginLimits{IPFailures: 3}, window: 15 * time.Minute},
		{name: "all logins", limits: httpapi.LoginLimits{IPRequests: 3}, window: 5 * time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
			var verified atomic.Int64
			h := httpapi.New(pool, auth.NewSessionManager(scs.New().Store, true), countingGate(&verified),
				httpapi.WithLoginLimits(tt.limits), httpapi.WithClock(func() time.Time { return now }))

			for range 3 {
				wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", nil), http.StatusUnauthorized)
			}
			rec := postLogin(t, h, unknownEmail(), "wrong", nil)
			wantStatus(t, rec, http.StatusTooManyRequests)
			if got, want := rec.Header().Get("Retry-After"), strconv.Itoa(int(tt.window.Seconds())); got != want {
				t.Fatalf("Retry-After = %q, want %q", got, want)
			}
			if got := verified.Load(); got != 3 {
				t.Fatalf("verified %d passwords, want 3", got)
			}

			now = now.Add(tt.window)
			wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", nil), http.StatusUnauthorized)
		})
	}

	t.Run("successful logins count toward the request cap", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			acct := seedAccount(ctx, t, tx, "CorrectPass99!")
			h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true),
				httpapi.WithLoginLimits(httpapi.LoginLimits{IPRequests: 2}))

			wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusOK)
			wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusOK)
			wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusTooManyRequests)
		})
	})
}

func TestLoginRateLimitReadsForwardedForOnlyFromTrustedProxies(t *testing.T) {
	pool := appPool(t)
	limits := httpapi.WithLoginLimits(httpapi.LoginLimits{IPFailures: 2})
	forwarded := func(chain string) map[string]string { return map[string]string{"X-Forwarded-For": chain} }

	// httptest requests come from 192.0.2.1.
	t.Run("untrusted peer", func(t *testing.T) {
		h := httpapi.New(pool, auth.NewSessionManager(scs.New().Store, true), limits)
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("198.51.100.1")), http.StatusUnauthorized)
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("198.51.100.2")), http.StatusUnauthorized)
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("198.51.100.3")), http.StatusTooManyRequests)
	})

	t.Run("trusted proxy chain", func(t *testing.T) {
		h := httpapi.New(pool, auth.NewSessionManager(scs.New().Store, true), limits,
			httpapi.WithTrustedProxies([]netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}))

		// The client's own entries, left of its address, change nothing.
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("1.1.1.1, 198.51.100.1, 192.0.2.9")), http.StatusUnauthorized)
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("2.2.2.2, 198.51.100.1, 192.0.2.9")), http.StatusUnauthorized)
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("3.3.3.3, 198.51.100.1, 192.0.2.9")), http.StatusTooManyRequests)
		wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", forwarded("198.51.100.2, 192.0.2.9")), http.StatusUnauthorized)
	})
}

// TestLoginReleasesUnfinishedAttempts checks that a login that never reaches a
// verdict gives back both its failure reservation and its verification slot.
func TestLoginReleasesUnfinishedAttempts(t *testing.T) {
	pool := appPool(t)
	var panicking atomic.Bool
	gate := auth.NewPasswordGate(1, 100*time.Millisecond, func(password, encoded string) (bool, error) {
		if panicking.Load() {
			panic("verify failed")
		}
		return auth.VerifyPassword(password, encoded)
	})
	h := httpapi.New(pool, auth.NewSessionManager(scs.New().Store, true), httpapi.WithPasswordGate(gate),
		httpapi.WithLoginLimits(httpapi.LoginLimits{EmailFailures: 1, IPFailures: 1}))

	t.Run("canceled request", func(t *testing.T) {
		email := unknownEmail()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		body := strings.NewReader(`{"email":"` + email + `","password":"wrong"}`)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/auth/login", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		wantStatus(t, rec, http.StatusInternalServerError)
	})

	t.Run("panic", func(t *testing.T) {
		panicking.Store(true)
		defer panicking.Store(false)
		defer func() {
			if recover() == nil {
				t.Error("the verification did not panic")
			}
		}()
		postLogin(t, h, unknownEmail(), "wrong", nil)
	})

	// One failure per IP and one slot: a leak of either would turn this away.
	wantStatus(t, postLogin(t, h, unknownEmail(), "wrong", nil), http.StatusUnauthorized)
}

func TestLoginRateLimitSuspendedTenant(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		acct := seedAccount(ctx, t, tx, "CorrectPass99!")
		if err := database.WithTenant(ctx, tx, acct.tenantID, func(sub pgx.Tx) error {
			_, err := sub.Exec(ctx, "UPDATE tenants SET status = 'suspended' WHERE id = $1", acct.tenantID)
			return err
		}); err != nil {
			t.Fatalf("suspend tenant: %v", err)
		}
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true),
			httpapi.WithLoginLimits(httpapi.LoginLimits{EmailFailures: 2}))

		// A correct password is not a failure, and does not clear earlier ones.
		wantStatus(t, postLogin(t, h, acct.email, "wrong", nil), http.StatusUnauthorized)
		for range 3 {
			wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusForbidden)
		}
		wantStatus(t, postLogin(t, h, acct.email, "wrong", nil), http.StatusUnauthorized)
		wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusTooManyRequests)
	})
}

// TestLoginBoundsConcurrentVerificationsWithoutHoldingConnections holds every
// verification slot and checks that the rest of a burst is turned away and that
// no database connection stays checked out while passwords are being hashed.
func TestLoginBoundsConcurrentVerificationsWithoutHoldingConnections(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()

	// A committed account, so the burst also takes the path that opens a tenant
	// transaction.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	acct := seedAccount(ctx, t, tx, "CorrectPass99!")
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	const slots, burst = 2, 20
	var running, peak, verified atomic.Int64
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseAll()
	gate := auth.NewPasswordGate(slots, 100*time.Millisecond, func(password, encoded string) (bool, error) {
		verified.Add(1)
		now := running.Add(1)
		defer running.Add(-1)
		for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
		}
		<-release
		return auth.VerifyPassword(password, encoded)
	})
	h := httpapi.New(pool, auth.NewSessionManager(scs.New().Store, true), httpapi.WithPasswordGate(gate),
		httpapi.WithLoginLimits(httpapi.LoginLimits{EmailFailures: burst, IPFailures: burst, IPRequests: burst + 1}))

	responses := make(chan *httptest.ResponseRecorder, burst)
	var wg sync.WaitGroup
	for i := range burst {
		email := acct.email
		if i%2 == 1 {
			email = unknownEmail()
		}
		wg.Go(func() { responses <- postLogin(t, h, email, acct.password, nil) })
	}

	// The slots stay taken until release, so everyone else must time out.
	for range burst - slots {
		select {
		case rec := <-responses:
			wantStatus(t, rec, http.StatusServiceUnavailable)
			if got := rec.Header().Get("Retry-After"); got != "1" {
				t.Errorf("Retry-After = %q, want 1", got)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("logins past the cap did not time out")
		}
	}
	if got := pool.Stat().AcquiredConns(); got != 0 {
		t.Errorf("%d connections are checked out during password verification, want 0", got)
	}

	releaseAll()
	wg.Wait()
	for range slots {
		if rec := <-responses; rec.Code != http.StatusOK && rec.Code != http.StatusUnauthorized {
			t.Errorf("admitted login = %d, want 200 or 401 (body=%s)", rec.Code, rec.Body.String())
		}
	}
	if peak.Load() != slots || verified.Load() != slots {
		t.Errorf("peak = %d and total = %d verifications, want %d", peak.Load(), verified.Load(), slots)
	}

	// Every slot was returned.
	wantStatus(t, postLogin(t, h, acct.email, acct.password, nil), http.StatusOK)
}
