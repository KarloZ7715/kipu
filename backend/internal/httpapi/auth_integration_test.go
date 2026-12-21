package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const testDatabaseURLEnv = "KIPU_TEST_DATABASE_URL"

func appPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv(testDatabaseURLEnv)
	if url == "" {
		t.Skipf("%s is not set; skipping database integration test", testDatabaseURLEnv)
	}

	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

func inTx(t *testing.T, pool *pgxpool.Pool, fn func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()

	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	fn(ctx, tx)
}

type seededAccount struct {
	tenantID uuid.UUID
	userID   uuid.UUID
	email    string
	password string
	role     string
	fullName string
}

func seedAccount(ctx context.Context, t *testing.T, tx pgx.Tx, password string) seededAccount {
	t.Helper()

	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	acct := seededAccount{
		tenantID: uuid.New(),
		email:    "user-" + uuid.NewString() + "@example.com",
		password: password,
		role:     "owner",
		fullName: "Ana Gomez",
	}

	if err := database.WithTenant(ctx, tx, acct.tenantID, func(sub pgx.Tx) error {
		q := store.New(sub)
		if _, err := q.CreateTenant(ctx, store.CreateTenantParams{
			ID:        acct.tenantID,
			Nit:       "900123456",
			LegalName: "Farmacia Central SAS",
			TaxRegime: "responsable_iva",
		}); err != nil {
			return err
		}

		user, err := q.CreateUser(ctx, store.CreateUserParams{
			TenantID:     acct.tenantID,
			FullName:     acct.fullName,
			Role:         acct.role,
			PasswordHash: hash,
		})
		if err != nil {
			return err
		}
		acct.userID = user.ID

		return q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
			Email:    acct.email,
			TenantID: acct.tenantID,
			UserID:   user.ID,
		})
	}); err != nil {
		t.Fatalf("seed account: %v", err)
	}

	return acct
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}

	req := httptest.NewRequestWithContext(t.Context(), method, "https://kipu.test"+path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func findCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func decodePrincipal(t *testing.T, rec *httptest.ResponseRecorder) httpapi.PrincipalBody {
	t.Helper()
	var out httpapi.PrincipalBody
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode principal: %v (body=%s)", err, rec.Body.String())
	}
	return out
}

func TestAuthLoginMeAndLogoutFlow(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		acct := seedAccount(ctx, t, tx, "SuperSecret123!")
		sm := auth.NewSessionManager(scs.New().Store, true)
		h := httpapi.New(tx, sm)

		// Unauthenticated /auth/me must fail with 401.
		rec := doJSON(t, h, http.MethodGet, "/auth/me", nil, nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /auth/me = %d, want 401", rec.Code)
		}

		// Valid login (mixed case + surrounding spaces normalize cleanly).
		rec = doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    "  " + acct.email + " ",
			"password": acct.password,
		}, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /auth/login = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		got := decodePrincipal(t, rec)
		if got.TenantID != acct.tenantID || got.UserID != acct.userID || got.Role != acct.role || got.FullName != acct.fullName {
			t.Fatalf("login principal = %+v, want tenant=%s user=%s", got, acct.tenantID, acct.userID)
		}

		cookie := findCookie(t, rec, auth.SessionCookieName)
		if cookie == nil || cookie.Value == "" {
			t.Fatalf("missing %s cookie on login", auth.SessionCookieName)
		}
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
			t.Errorf("unexpected cookie flags: HttpOnly=%t Secure=%t SameSite=%v Path=%q",
				cookie.HttpOnly, cookie.Secure, cookie.SameSite, cookie.Path)
		}

		// Authenticated /auth/me returns the same principal.
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{cookie}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /auth/me = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		me := decodePrincipal(t, rec)
		if me != got {
			t.Fatalf("GET /auth/me = %+v, want %+v", me, got)
		}

		// Logging in again rotates the session token (anti session-fixation).
		rec = doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": acct.password,
		}, []*http.Cookie{cookie}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("second POST /auth/login = %d, want 200", rec.Code)
		}
		rotated := findCookie(t, rec, auth.SessionCookieName)
		if rotated == nil || rotated.Value == "" || rotated.Value == cookie.Value {
			t.Fatalf("session token was not rotated on login: old=%q new=%v", cookie.Value, rotated)
		}

		// The pre-rotation cookie must no longer be accepted.
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{cookie}, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET /auth/me with pre-rotation cookie = %d, want 401", rec.Code)
		}

		// Logout destroys the session and clears the cookie.
		rec = doJSON(t, h, http.MethodPost, "/auth/logout", nil, []*http.Cookie{rotated}, nil)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("POST /auth/logout = %d, want 204", rec.Code)
		}

		// Reusing the destroyed cookie fails with 401.
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{rotated}, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET /auth/me after logout = %d, want 401", rec.Code)
		}
	})
}

func TestAuthLoginRejectsWrongPasswordAndUnknownEmailIdentically(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		acct := seedAccount(ctx, t, tx, "CorrectPass99!")
		sm := auth.NewSessionManager(scs.New().Store, true)
		h := httpapi.New(tx, sm)

		wrongPass := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": "WrongPassword",
		}, nil, nil)
		unknownEmail := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    "nobody-" + uuid.NewString() + "@example.com",
			"password": "WrongPassword",
		}, nil, nil)

		if wrongPass.Code != http.StatusUnauthorized || unknownEmail.Code != http.StatusUnauthorized {
			t.Fatalf("statuses = (%d, %d), want (401, 401)", wrongPass.Code, unknownEmail.Code)
		}
		if findCookie(t, wrongPass, auth.SessionCookieName) != nil || findCookie(t, unknownEmail, auth.SessionCookieName) != nil {
			t.Fatal("failed login must not set a session cookie")
		}
		if wrongPass.Body.String() != unknownEmail.Body.String() {
			t.Errorf("error responses differ:\nwrongPass:    %s\nunknownEmail: %s", wrongPass.Body.String(), unknownEmail.Body.String())
		}
	})
}

func TestAuthSuspendedTenantBlockedAtLoginAndActiveSessions(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		acct := seedAccount(ctx, t, tx, "ValidPass123!")
		sm := auth.NewSessionManager(scs.New().Store, true)
		h := httpapi.New(tx, sm)

		// Establish an active session while the tenant is active.
		loginRec := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": acct.password,
		}, nil, nil)
		if loginRec.Code != http.StatusOK {
			t.Fatalf("initial login = %d, want 200", loginRec.Code)
		}
		cookie := findCookie(t, loginRec, auth.SessionCookieName)

		// Suspend the tenant.
		if err := database.WithTenant(ctx, tx, acct.tenantID, func(sub pgx.Tx) error {
			_, err := sub.Exec(ctx, "UPDATE tenants SET status = 'suspended' WHERE id = $1", acct.tenantID)
			return err
		}); err != nil {
			t.Fatalf("suspend tenant: %v", err)
		}

		// Active session must be rejected immediately with 403 and destroyed.
		rec := doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{cookie}, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET /auth/me on suspended tenant = %d, want 403", rec.Code)
		}

		// New login with valid password is rejected with 403 and sets no session cookie.
		rec = doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": acct.password,
		}, nil, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST /auth/login on suspended tenant = %d, want 403", rec.Code)
		}
		if findCookie(t, rec, auth.SessionCookieName) != nil {
			t.Fatal("suspended tenant login must not set a session cookie")
		}

		// Wrong password on a suspended tenant still returns 401 (does not leak status).
		rec = doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": "WrongPassword",
		}, nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password on suspended tenant = %d, want 401", rec.Code)
		}

		// Even if reactivated, the previously destroyed session cannot be reused.
		if err := database.WithTenant(ctx, tx, acct.tenantID, func(sub pgx.Tx) error {
			_, err := sub.Exec(ctx, "UPDATE tenants SET status = 'active' WHERE id = $1", acct.tenantID)
			return err
		}); err != nil {
			t.Fatalf("reactivate tenant: %v", err)
		}
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{cookie}, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("reusing destroyed session after reactivation = %d, want 401", rec.Code)
		}
	})
}

func TestAuthInactiveUserBlocked(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		acct := seedAccount(ctx, t, tx, "ValidPass123!")
		sm := auth.NewSessionManager(scs.New().Store, true)
		h := httpapi.New(tx, sm)

		loginRec := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": acct.password,
		}, nil, nil)
		cookie := findCookie(t, loginRec, auth.SessionCookieName)

		if err := database.WithTenant(ctx, tx, acct.tenantID, func(sub pgx.Tx) error {
			_, err := sub.Exec(ctx, "UPDATE users SET is_active = false WHERE tenant_id = $1 AND id = $2", acct.tenantID, acct.userID)
			return err
		}); err != nil {
			t.Fatalf("deactivate user: %v", err)
		}

		if rec := doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{cookie}, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET /auth/me for inactive user = %d, want 401", rec.Code)
		}
		if rec := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    acct.email,
			"password": acct.password,
		}, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("POST /auth/login for inactive user = %d, want 401", rec.Code)
		}
	})
}

func TestAuthTenantComesOnlyFromSessionAndRejectsCrossSitePost(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		tenantA := seedAccount(ctx, t, tx, "PassA123!")
		tenantB := seedAccount(ctx, t, tx, "PassB123!")
		sm := auth.NewSessionManager(scs.New().Store, true)
		h := httpapi.New(tx, sm)

		// Extra tenant_id in the login body is rejected by the request schema.
		rejectedRec := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":     tenantA.email,
			"password":  tenantA.password,
			"tenant_id": tenantB.tenantID.String(),
		}, nil, nil)
		if rejectedRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("login with extra tenant_id in body = %d, want 422", rejectedRec.Code)
		}

		// Spoofed tenant header on login and /auth/me is ignored; session always wins.
		loginRec := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{
			"email":    tenantA.email,
			"password": tenantA.password,
		}, nil, map[string]string{
			"X-Tenant-ID": tenantB.tenantID.String(),
		})
		if loginRec.Code != http.StatusOK {
			t.Fatalf("login = %d, want 200", loginRec.Code)
		}
		cookie := findCookie(t, loginRec, auth.SessionCookieName)

		meRec := doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{cookie}, map[string]string{
			"X-Tenant-ID": tenantB.tenantID.String(),
		})
		if meRec.Code != http.StatusOK {
			t.Fatalf("GET /auth/me = %d, want 200", meRec.Code)
		}
		if got := decodePrincipal(t, meRec); got.TenantID != tenantA.tenantID {
			t.Fatalf("GET /auth/me tenant_id = %s, want %s (spoofed header/body must be ignored)", got.TenantID, tenantA.tenantID)
		}

		// Cross-site POST is blocked by Go's stdlib CrossOriginProtection.
		csrfRec := doJSON(t, h, http.MethodPost, "/auth/logout", nil, []*http.Cookie{cookie}, map[string]string{
			"Origin":         "https://evil.example",
			"Sec-Fetch-Site": "cross-site",
		})
		if csrfRec.Code != http.StatusForbidden {
			t.Fatalf("cross-site POST /auth/logout = %d, want 403", csrfRec.Code)
		}
	})
}

// TestPgxStoreSessionRoundTrip verifies that kipu_app can read, write, and
// delete rows in the migrated sessions table through alexedwards/scs/pgxstore.
func TestPgxStoreSessionRoundTrip(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()
	sessionStore := pgxstore.NewWithCleanupInterval(pool, 0)

	token := "test-token-" + uuid.NewString()
	t.Cleanup(func() {
		_ = sessionStore.DeleteCtx(context.WithoutCancel(ctx), token)
	})

	payload := []byte("session-payload")
	if err := sessionStore.CommitCtx(ctx, token, payload, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("CommitCtx() error = %v", err)
	}

	got, found, err := sessionStore.FindCtx(ctx, token)
	if err != nil || !found || !bytes.Equal(got, payload) {
		t.Fatalf("FindCtx() = (%q, %t, %v), want (%q, true, nil)", got, found, err, payload)
	}

	if err := sessionStore.DeleteCtx(ctx, token); err != nil {
		t.Fatalf("DeleteCtx() error = %v", err)
	}
	if _, found, err := sessionStore.FindCtx(ctx, token); err != nil || found {
		t.Fatalf("FindCtx() after DeleteCtx = (found=%t, err=%v), want (false, nil)", found, err)
	}
}
