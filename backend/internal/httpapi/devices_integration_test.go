package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	devicePassword = "SuperSecret123!" //nolint:gosec // G101: fixture value, not a credential.
	devicePIN      = "4821"
	wrongDevicePIN = "0000"
)

// shop is a business with a register, its owner, and two cashiers with a PIN.
type shop struct {
	seededAccount
	businessName string
	registerID   uuid.UUID
	cashier      seededCashier
	second       seededCashier
}

func seedShop(ctx context.Context, t *testing.T, tx pgx.Tx) shop {
	t.Helper()

	s := shop{seededAccount: seedAccount(ctx, t, tx, devicePassword), businessName: "Tienda La Esquina SAS"}
	if err := database.WithTenant(ctx, tx, s.tenantID, func(sub pgx.Tx) error {
		if err := fiscal.CreateFirstProfile(ctx, sub, s.tenantID, fiscal.FirstProfile{
			DocumentType: "cc", DocumentNumber: "1012345678", LegalName: s.businessName, TaxRegime: "no_responsable",
		}); err != nil {
			return err
		}
		location, err := store.New(sub).CreateLocation(ctx, store.CreateLocationParams{TenantID: s.tenantID, Name: "Main"})
		if err != nil {
			return err
		}
		register, err := cash.CreateFirstRegister(ctx, sub, s.tenantID, location.ID)
		s.registerID = register.ID
		return err
	}); err != nil {
		t.Fatalf("seed shop: %v", err)
	}
	s.cashier = seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "Bruno Diaz", devicePIN)
	s.second = seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "Carla Ruiz", devicePIN)
	return s
}

func execAsTenant(ctx context.Context, t *testing.T, tx pgx.Tx, tenantID uuid.UUID, sql string, args ...any) {
	t.Helper()

	if err := database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		_, err := sub.Exec(ctx, sql, args...)
		return err
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// insertDevice adds a device that was authorized 100 days ago, and returns its
// ID and token. expiresIn may be negative.
func insertDevice(ctx context.Context, t *testing.T, tx pgx.Tx, s shop, name string, expiresIn time.Duration) (uuid.UUID, *http.Cookie) {
	t.Helper()

	token := uuid.NewString()
	hash := sha256.Sum256([]byte(token))
	var id uuid.UUID
	if err := database.WithTenant(ctx, tx, s.tenantID, func(sub pgx.Tx) error {
		return sub.QueryRow(ctx, `
INSERT INTO trusted_devices (tenant_id, name, token_hash, created_by, created_at, expires_at)
VALUES ($1, $2, $3, $4, now() - interval '100 days', now() + $5::bigint * interval '1 second')
RETURNING id`, s.tenantID, name, hash[:], s.userID, int64(expiresIn.Seconds())).Scan(&id)
	}); err != nil {
		t.Fatalf("insert device: %v", err)
	}
	return id, &http.Cookie{Name: auth.DeviceCookieName, Value: token} //nolint:gosec // G124: a request cookie.
}

func newDeviceAPI(db auth.DB, opts ...httpapi.Option) http.Handler {
	return httpapi.New(db, auth.NewSessionManager(scs.New().Store, true), opts...)
}

func wantCode(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body=%s)", rec.Code, status, rec.Body.String())
	}
}

func decodeInto[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

type deviceStatusBody struct {
	Status string                        `json:"status"`
	Device *httpapi.AuthorizedDeviceBody `json:"device"`
}

type deviceListBody struct {
	Devices []httpapi.DeviceBody `json:"devices"`
}

func deviceStatus(t *testing.T, h http.Handler, cookies ...*http.Cookie) deviceStatusBody {
	t.Helper()
	rec := doJSON(t, h, http.MethodGet, "/auth/device", nil, cookies, nil)
	wantCode(t, rec, http.StatusOK)
	return decodeInto[deviceStatusBody](t, rec)
}

func devicePINLogin(t *testing.T, h http.Handler, device *http.Cookie, userID uuid.UUID, pin string) *httptest.ResponseRecorder {
	t.Helper()
	var cookies []*http.Cookie
	if device != nil {
		cookies = []*http.Cookie{device}
	}
	return doJSON(t, h, http.MethodPost, "/auth/device-pin-login", map[string]any{"user_id": userID, "pin": pin}, cookies, nil)
}

func me(t *testing.T, h http.Handler, session *http.Cookie) httpapi.PrincipalBody {
	t.Helper()
	rec := doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{session}, nil)
	wantCode(t, rec, http.StatusOK)
	return decodeInto[httpapi.PrincipalBody](t, rec)
}

// authorize makes the browser of session a trusted device and returns it with
// the new session and device cookies.
func authorize(t *testing.T, h http.Handler, session *http.Cookie, body map[string]any, more ...*http.Cookie) (httpapi.DeviceBody, *http.Cookie, *http.Cookie) {
	t.Helper()
	rec := doJSON(t, h, http.MethodPost, "/devices", body, append([]*http.Cookie{session}, more...), nil)
	wantCode(t, rec, http.StatusCreated)
	rotated, device := findCookie(t, rec, auth.SessionCookieName), findCookie(t, rec, auth.DeviceCookieName)
	if rotated == nil || device == nil || device.Value == "" {
		t.Fatalf("POST /devices Set-Cookie = %q, want the session and device cookies", rec.Header().Values("Set-Cookie"))
	}
	return decodeInto[httpapi.DeviceBody](t, rec), rotated, device
}

// bothCookies checks that a sign-in answered with the session cookie and the
// device cookie, each in its own Set-Cookie header.
func bothCookies(t *testing.T, rec *httptest.ResponseRecorder) (session, device *http.Cookie) {
	t.Helper()
	session, device = findCookie(t, rec, auth.SessionCookieName), findCookie(t, rec, auth.DeviceCookieName)
	if n := len(rec.Header().Values("Set-Cookie")); n != 2 || session == nil || device == nil {
		t.Fatalf("Set-Cookie = %q, want the session and device cookies", rec.Header().Values("Set-Cookie"))
	}
	if session.Value == "" || device.Value == "" || !device.HttpOnly || !device.Secure ||
		device.SameSite != http.SameSiteLaxMode || device.Path != "/" || device.MaxAge != 7_776_000 {
		t.Errorf("cookies = %v and %v, want a 90 day HttpOnly, Secure, Lax device cookie", session, device)
	}
	return session, device
}

func requireCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	c := findCookie(t, rec, auth.DeviceCookieName)
	if c == nil || c.Value != "" || c.MaxAge >= 0 {
		t.Fatalf("Set-Cookie = %q, want the device cookie removed", rec.Header().Values("Set-Cookie"))
	}
}

func requireUntouched(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if c := findCookie(t, rec, auth.DeviceCookieName); c != nil {
		t.Fatalf("device cookie = %v, want it left alone", c)
	}
}

func TestTrustedDeviceLogsCashiersInWithTheirPIN(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "No Pin", "")
		inactive := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "Inactive", devicePIN)
		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE users SET is_active = false WHERE id = $1", inactive.userID)
		seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleAdmin, "Admin With Pin", "482159")
		h := newDeviceAPI(tx)

		rec := postLogin(t, h, s.email, s.password, nil)
		wantCode(t, rec, http.StatusOK)
		requireUntouched(t, rec)
		if got := decodePrincipal(t, rec); got.Device != nil {
			t.Fatalf("login without a device cookie: device = %+v, want null", got.Device)
		}
		owner := findCookie(t, rec, auth.SessionCookieName)

		if got := deviceStatus(t, h); got.Status != "none" || got.Device != nil {
			t.Fatalf("GET /auth/device without a cookie = %+v, want none", got)
		}

		device, bound, cookie := authorize(t, h, owner,
			map[string]any{"name": "  Caja principal  ", "cash_register_id": s.registerID})
		if device.Name != "Caja principal" || !device.IsCurrent || device.Status != "active" || device.LastUsedAt != nil ||
			device.CreatedByName != s.fullName || device.CashRegister == nil || device.CashRegister.ID != s.registerID {
			t.Fatalf("authorized device = %+v", device)
		}
		if got := time.Until(device.ExpiresAt); got < auth.DeviceLifetime-time.Minute || got > auth.DeviceLifetime+time.Minute {
			t.Errorf("device expires in %v, want %v", got, auth.DeviceLifetime)
		}
		want := &httpapi.PrincipalDeviceBody{ID: device.ID, Name: device.Name, CashRegisterID: &s.registerID}
		if got := me(t, h, bound).Device; got == nil || got.ID != want.ID || got.Name != want.Name || *got.CashRegisterID != s.registerID {
			t.Fatalf("GET /auth/me after authorizing = %+v, want %+v", got, want)
		}

		// Only the hash of the token is stored.
		var stored []byte
		if err := database.WithTenant(ctx, tx, s.tenantID, func(sub pgx.Tx) error {
			return sub.QueryRow(ctx, "SELECT token_hash FROM trusted_devices WHERE id = $1", device.ID).Scan(&stored)
		}); err != nil {
			t.Fatalf("read token hash: %v", err)
		}
		if hash := sha256.Sum256([]byte(cookie.Value)); !slices.Equal(stored, hash[:]) {
			t.Errorf("stored token_hash is not the SHA-256 of the cookie")
		}

		rec = doJSON(t, h, http.MethodGet, "/auth/device", nil, []*http.Cookie{cookie}, nil)
		wantCode(t, rec, http.StatusOK)
		if body := rec.Body.String(); strings.Contains(body, "@") || strings.Contains(body, "email") {
			t.Errorf("GET /auth/device = %s, want no emails", body)
		}
		got := decodeInto[deviceStatusBody](t, rec)
		if got.Status != "authorized" || got.Device == nil || got.Device.BusinessName != s.businessName ||
			got.Device.Name != "Caja principal" || got.Device.ID != device.ID ||
			got.Device.CashRegisterID == nil || *got.Device.CashRegisterID != s.registerID {
			t.Fatalf("GET /auth/device = %+v", got)
		}
		if users := got.Device.Cashiers; len(users) != 2 || users[0].UserID != s.cashier.userID || users[1].UserID != s.second.userID {
			t.Fatalf("cashiers = %+v, want only the two active cashiers with a PIN", users)
		}

		rec = devicePINLogin(t, h, cookie, s.cashier.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		cashierSession, renewed := bothCookies(t, rec)
		if renewed.Value != cookie.Value {
			t.Errorf("device token changed on login")
		}
		principal := decodePrincipal(t, rec)
		if principal.UserID != s.cashier.userID || principal.Role != auth.RoleCashier || principal.TenantID != s.tenantID ||
			principal.Device == nil || principal.Device.ID != device.ID || *principal.Device.CashRegisterID != s.registerID {
			t.Fatalf("device-pin-login principal = %+v", principal)
		}
		if got := me(t, h, cashierSession); got.UserID != s.cashier.userID || got.Device == nil || got.Device.ID != device.ID {
			t.Fatalf("GET /auth/me of the cashier = %+v", got)
		}

		// The terminal stays bound when the cashier changes.
		rec = pinSwitch(t, h, cashierSession, s.second.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		if got := decodePrincipal(t, rec).Device; got == nil || got.ID != device.ID {
			t.Errorf("pin-switch principal device = %+v, want %s", got, device.ID)
		}
		switched := findCookie(t, rec, auth.SessionCookieName)
		if got := me(t, h, switched); got.UserID != s.second.userID || got.Device == nil || got.Device.ID != device.ID {
			t.Errorf("GET /auth/me after pin-switch = %+v", got)
		}

		// A password login on the trusted device binds to it and renews it.
		rec = doJSON(t, h, http.MethodPost, "/auth/login",
			map[string]string{"email": s.email, "password": s.password}, []*http.Cookie{cookie}, nil)
		wantCode(t, rec, http.StatusOK)
		ownerAgain, _ := bothCookies(t, rec)
		if got := decodePrincipal(t, rec).Device; got == nil || got.ID != device.ID {
			t.Errorf("password login device = %+v, want %s", got, device.ID)
		}

		rec = doJSON(t, h, http.MethodGet, "/devices", nil, []*http.Cookie{ownerAgain}, nil)
		wantCode(t, rec, http.StatusOK)
		if strings.Contains(rec.Body.String(), "token") {
			t.Errorf("GET /devices = %s, want nothing about tokens", rec.Body.String())
		}
		list := decodeInto[deviceListBody](t, rec).Devices
		if len(list) != 1 || list[0].ID != device.ID || !list[0].IsCurrent || list[0].LastUsedAt == nil {
			t.Fatalf("GET /devices = %+v, want the device, current and used", list)
		}

		// An inactive register is no longer offered.
		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE cash_registers SET is_active = false WHERE id = $1", s.registerID)
		if got := deviceStatus(t, h, cookie); got.Device == nil || got.Device.CashRegisterID != nil {
			t.Errorf("GET /auth/device with an inactive register = %+v, want no register", got.Device)
		}
		if got := me(t, h, ownerAgain).Device; got == nil || got.CashRegisterID != nil {
			t.Errorf("GET /auth/me with an inactive register = %+v, want no register", got)
		}
	})
}

func TestUntrustedDeviceCookies(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		h := newDeviceAPI(tx)

		expiredID, expired := insertDevice(ctx, t, tx, s, "Old counter", -time.Minute)
		revokedID, revoked := insertDevice(ctx, t, tx, s, "Sold laptop", time.Hour)
		owner := login(t, h, s.email, s.password)
		wantCode(t, doJSON(t, h, http.MethodPost, "/devices/"+revokedID.String()+"/revoke", nil, []*http.Cookie{owner}, nil),
			http.StatusNoContent)
		unknown := &http.Cookie{Name: auth.DeviceCookieName, Value: "nobody-has-this-token"} //nolint:gosec // G124: a request cookie.

		for name, tt := range map[string]struct {
			cookie *http.Cookie
			status string
		}{
			"missing": {cookie: nil, status: "none"},
			"unknown": {cookie: unknown, status: "none"},
			"expired": {cookie: expired, status: "expired"},
			"revoked": {cookie: revoked, status: "revoked"},
		} {
			var cookies []*http.Cookie
			if tt.cookie != nil {
				cookies = []*http.Cookie{tt.cookie}
			}
			if got := deviceStatus(t, h, cookies...); got.Status != tt.status || got.Device != nil {
				t.Errorf("%s: GET /auth/device = %+v, want %s without a device", name, got, tt.status)
			}
			rec := devicePINLogin(t, h, tt.cookie, s.cashier.userID, devicePIN)
			if rec.Code != http.StatusUnauthorized || findCookie(t, rec, auth.SessionCookieName) != nil {
				t.Errorf("%s: device-pin-login = %d %q, want 401 without a session", name, rec.Code, rec.Header().Values("Set-Cookie"))
			}
			if tt.cookie == nil {
				continue
			}
			// A password login still works, and removes the dead cookie.
			rec = doJSON(t, h, http.MethodPost, "/auth/login",
				map[string]string{"email": s.email, "password": s.password}, cookies, nil)
			wantCode(t, rec, http.StatusOK)
			requireCleared(t, rec)
			if got := decodePrincipal(t, rec).Device; got != nil {
				t.Errorf("%s: login device = %+v, want null", name, got)
			}
		}

		// Expiry never interrupts a session that is already open.
		activeID, active := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
		rec := devicePINLogin(t, h, active, s.cashier.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		session, _ := bothCookies(t, rec)
		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE trusted_devices SET expires_at = now() - interval '1 minute' WHERE id = $1", activeID)
		if got := me(t, h, session).Device; got == nil || got.ID != activeID {
			t.Errorf("GET /auth/me on an expired device = %+v, want the session kept", got)
		}
		wantCode(t, devicePINLogin(t, h, active, s.cashier.userID, devicePIN), http.StatusUnauthorized)

		// Authorizing that browser again replaces the expired device, keeping
		// its name, and revoked devices free theirs.
		replaced, _, _ := authorize(t, h, login(t, h, s.email, s.password), map[string]any{"name": "Old counter"}, expired)
		if replaced.ID == expiredID {
			t.Fatalf("authorize returned the expired device")
		}
		rec = doJSON(t, h, http.MethodGet, "/devices", nil, []*http.Cookie{login(t, h, s.email, s.password)}, nil)
		wantCode(t, rec, http.StatusOK)
		statuses := map[uuid.UUID]string{}
		for _, d := range decodeInto[deviceListBody](t, rec).Devices {
			statuses[d.ID] = d.Status
			if d.Status == "revoked" && (d.RevokedAt == nil || d.RevokedByName == nil || *d.RevokedByName != s.fullName) {
				t.Errorf("revoked device = %+v, want who revoked it and when", d)
			}
		}
		want := map[uuid.UUID]string{expiredID: "revoked", revokedID: "revoked", activeID: "expired", replaced.ID: "active"}
		for id, status := range want {
			if statuses[id] != status {
				t.Errorf("device %s status = %q, want %q", id, statuses[id], status)
			}
		}
	})
}

// A password login removes the cookie of an expired device, so authorizing the
// browser again has only the name to tell that it is the same computer.
func TestExpiredDeviceNameCanBeAuthorizedAgain(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		expiredID, expired := insertDevice(ctx, t, tx, s, "Front counter", -time.Minute)
		h := newDeviceAPI(tx)

		rec := doJSON(t, h, http.MethodPost, "/auth/login",
			map[string]string{"email": s.email, "password": s.password}, []*http.Cookie{expired}, nil)
		wantCode(t, rec, http.StatusOK)
		requireCleared(t, rec)
		owner := findCookie(t, rec, auth.SessionCookieName)

		device, session, _ := authorize(t, h, owner, map[string]any{"name": "front COUNTER"})

		rec = doJSON(t, h, http.MethodGet, "/devices", nil, []*http.Cookie{session}, nil)
		wantCode(t, rec, http.StatusOK)
		statuses := map[uuid.UUID]string{}
		for _, d := range decodeInto[deviceListBody](t, rec).Devices {
			statuses[d.ID] = d.Status
		}
		if statuses[expiredID] != "revoked" || statuses[device.ID] != "active" || len(statuses) != 2 {
			t.Errorf("statuses = %v, want the expired device %s revoked and %s active", statuses, expiredID, device.ID)
		}
	})
}

// hookStore runs hooks around the reads and writes of a session store.
type hookStore struct {
	scs.Store
	find   func(token string) ([]byte, bool)
	commit func(data []byte)
}

func (s *hookStore) Find(token string) ([]byte, bool, error) {
	if s.find != nil {
		if data, ok := s.find(token); ok {
			return data, true, nil
		}
	}
	return s.Store.Find(token)
}

func (s *hookStore) Commit(token string, data []byte, expiry time.Time) error {
	if s.commit != nil {
		s.commit(data)
	}
	return s.Store.Commit(token, data, expiry)
}

func TestRevokingTheCurrentDeviceNeverEndsTheSession(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		sessions := &hookStore{Store: scs.New().Store}
		h := httpapi.New(tx, auth.NewSessionManager(sessions, true))
		device, bound, _ := authorize(t, h, login(t, h, s.email, s.password), map[string]any{"name": "Counter"})
		stale, found, err := sessions.Find(bound.Value)
		if err != nil || !found {
			t.Fatalf("read the bound session: %t, %v", found, err)
		}

		// The session must already be saved without the device when the device
		// is revoked, or a request arriving in between would end it.
		var revokedOnSave []bool
		sessions.commit = func([]byte) {
			var revoked bool
			execErr := database.WithTenant(ctx, tx, s.tenantID, func(sub pgx.Tx) error {
				return sub.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM trusted_devices WHERE id = $1", device.ID).Scan(&revoked)
			})
			if execErr != nil {
				t.Errorf("read the device: %v", execErr)
			}
			revokedOnSave = append(revokedOnSave, revoked)
		}
		rec := doJSON(t, h, http.MethodPost, "/devices/"+device.ID.String()+"/revoke", nil, []*http.Cookie{bound}, nil)
		wantCode(t, rec, http.StatusNoContent)
		requireCleared(t, rec)
		sessions.commit = nil
		if len(revokedOnSave) == 0 || revokedOnSave[0] {
			t.Errorf("device revoked at each session save = %v, want the first save before revoking", revokedOnSave)
		}
		if kept := findCookie(t, rec, auth.SessionCookieName); kept == nil || kept.Value != bound.Value {
			t.Errorf("session cookie after revoking = %v, want the same session", kept)
		}

		// A request that read the session before that save still sees the
		// device in it. It is refused, but the session survives it.
		sessions.find = func(string) ([]byte, bool) {
			sessions.find = nil
			return stale, true
		}
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{bound}, nil)
		wantCode(t, rec, http.StatusUnauthorized)
		if c := findCookie(t, rec, auth.SessionCookieName); c != nil {
			t.Errorf("late request set the session cookie %v, want it left alone", c)
		}
		if got := me(t, h, bound); got.UserID != s.userID || got.Device != nil {
			t.Errorf("session after the late request = %+v, want it kept without a device", got)
		}
	})
}

func TestDevicePINLoginRejectsIneligibleUsersIdentically(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		other := seedShop(ctx, t, tx)
		admin := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleAdmin, "Admin With Pin", "482159")
		warehouse := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleWarehouse, "Diego Bodega", devicePIN)
		noPIN := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "No Pin", "")
		inactive := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "Inactive", devicePIN)
		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE users SET is_active = false WHERE id = $1", inactive.userID)
		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE users SET pin_hash = (SELECT pin_hash FROM users WHERE id = $2) WHERE id = $1",
			s.userID, admin.userID)
		_, device := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
		h := newDeviceAPI(tx)

		wrong := devicePINLogin(t, h, device, s.cashier.userID, wrongDevicePIN)
		wantCode(t, wrong, http.StatusForbidden)

		for name, tt := range map[string]struct {
			userID uuid.UUID
			pin    string
		}{
			"owner":           {s.userID, "482159"},
			"admin":           {admin.userID, "482159"},
			"warehouse":       {warehouse.userID, devicePIN},
			"cashier no PIN":  {noPIN.userID, devicePIN},
			"inactive":        {inactive.userID, devicePIN},
			"other tenant":    {other.cashier.userID, devicePIN},
			"unknown user ID": {uuid.New(), devicePIN},
		} {
			rec := devicePINLogin(t, h, device, tt.userID, tt.pin)
			if rec.Code != http.StatusForbidden || rec.Body.String() != wrong.Body.String() {
				t.Errorf("%s: device-pin-login = %d %s, want 403 %s", name, rec.Code, rec.Body.String(), wrong.Body.String())
			}
		}
		if state := readPINState(ctx, t, tx, other.tenantID, other.cashier.userID); state.attempts != 0 {
			t.Errorf("other tenant's cashier attempts = %d, want 0", state.attempts)
		}
		for _, pin := range []string{"123", "1234567", "12a4"} {
			wantCode(t, devicePINLogin(t, h, device, s.cashier.userID, pin), http.StatusUnprocessableEntity)
		}

		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE tenants SET status = 'suspended' WHERE id = $1", s.tenantID)
		wantCode(t, devicePINLogin(t, h, device, s.cashier.userID, devicePIN), http.StatusForbidden)
		wantCode(t, doJSON(t, h, http.MethodGet, "/auth/device", nil, []*http.Cookie{device}, nil), http.StatusForbidden)
	})
}

func TestDevicePINLockoutIsSharedWithPINSwitch(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		_, device := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
		h := newDeviceAPI(tx)
		owner := login(t, h, s.email, s.password)

		for range 3 {
			wantCode(t, devicePINLogin(t, h, device, s.cashier.userID, wrongDevicePIN), http.StatusForbidden)
		}
		for range auth.PINMaxAttempts - 3 {
			wantCode(t, pinSwitch(t, h, owner, s.cashier.userID, wrongDevicePIN), http.StatusForbidden)
		}

		rec := devicePINLogin(t, h, device, s.cashier.userID, devicePIN)
		wantCode(t, rec, http.StatusTooManyRequests)
		seconds, err := strconv.Atoi(rec.Header().Get("Retry-After"))
		if err != nil || seconds < 1 || seconds > int(auth.PINLockout.Seconds()) {
			t.Errorf("Retry-After = %q, want the rest of the lock", rec.Header().Get("Retry-After"))
		}
		wantCode(t, pinSwitch(t, h, owner, s.cashier.userID, devicePIN), http.StatusTooManyRequests)
		// Another cashier of the same device is not affected.
		wantCode(t, devicePINLogin(t, h, device, s.second.userID, devicePIN), http.StatusOK)
	})
}

func TestDeviceLoginLimitIsSeparateFromPasswordLogin(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		// Four wrong PINs each, so no cashier gets locked.
		cashiers := []seededCashier{s.cashier, s.second}
		for i := range 3 {
			cashiers = append(cashiers, seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleCashier, "Extra "+strconv.Itoa(i), devicePIN))
		}
		_, device := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
		_, second := insertDevice(ctx, t, tx, s, "Second counter", time.Hour)

		t.Run("device limit", func(t *testing.T) {
			h := newDeviceAPI(tx)
			for _, c := range cashiers {
				for range 4 {
					wantCode(t, devicePINLogin(t, h, device, c.userID, wrongDevicePIN), http.StatusForbidden)
				}
			}
			rec := devicePINLogin(t, h, device, s.cashier.userID, devicePIN)
			wantCode(t, rec, http.StatusTooManyRequests)
			if rec.Header().Get("Retry-After") == "" {
				t.Errorf("429 without Retry-After")
			}
			wantCode(t, postLogin(t, h, s.email, s.password, nil), http.StatusOK)
			// The limit belongs to the device: another one of the business,
			// behind the same address, still works.
			execAsTenant(ctx, t, tx, s.tenantID, "UPDATE users SET pin_failed_attempts = 0, pin_locked_until = NULL")
			wantCode(t, devicePINLogin(t, h, second, s.cashier.userID, devicePIN), http.StatusOK)
		})

		t.Run("password limit", func(t *testing.T) {
			h := newDeviceAPI(tx)
			for range 5 {
				wantCode(t, postLogin(t, h, s.email, "wrong-password", nil), http.StatusUnauthorized)
			}
			wantCode(t, postLogin(t, h, s.email, s.password, nil), http.StatusTooManyRequests)
			wantCode(t, devicePINLogin(t, h, device, s.cashier.userID, devicePIN), http.StatusOK)
		})
	})
}

func TestRevokingADeviceEndsItsSessions(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		other := seedShop(ctx, t, tx)
		h := newDeviceAPI(tx)

		device, onDevice, cookie := authorize(t, h, login(t, h, s.email, s.password), map[string]any{"name": "Counter"})
		rec := devicePINLogin(t, h, cookie, s.cashier.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		cashier, _ := bothCookies(t, rec)

		// The manager revokes it from elsewhere.
		elsewhere := login(t, h, s.email, s.password)
		revoke := "/devices/" + device.ID.String() + "/revoke"
		rec = doJSON(t, h, http.MethodPost, revoke, nil, []*http.Cookie{elsewhere}, nil)
		wantCode(t, rec, http.StatusNoContent)
		requireUntouched(t, rec)
		for name, session := range map[string]*http.Cookie{"cashier": cashier, "manager on the device": onDevice} {
			rec := doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{session}, nil)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s session after revoking = %d, want 401", name, rec.Code)
			}
			if c := findCookie(t, rec, auth.SessionCookieName); c == nil || c.Value != "" {
				t.Errorf("%s session cookie after revoking = %v, want the session destroyed", name, c)
			}
		}
		if got := me(t, h, elsewhere); got.Device != nil {
			t.Errorf("manager elsewhere device = %+v, want null", got.Device)
		}
		// Revoking again changes nothing.
		wantCode(t, doJSON(t, h, http.MethodPost, revoke, nil, []*http.Cookie{elsewhere}, nil), http.StatusNoContent)

		// Revoking the device of the current session keeps the session.
		current, bound, _ := authorize(t, h, elsewhere, map[string]any{"name": "Counter"})
		rec = doJSON(t, h, http.MethodPost, "/devices/"+current.ID.String()+"/revoke", nil, []*http.Cookie{bound}, nil)
		wantCode(t, rec, http.StatusNoContent)
		requireCleared(t, rec)
		if got := me(t, h, bound); got.UserID != s.userID || got.Device != nil {
			t.Errorf("manager after revoking their device = %+v, want the session without a device", got)
		}

		// Another business's device does not exist.
		foreignID, _ := insertDevice(ctx, t, tx, other, "Theirs", time.Hour)
		for _, id := range []uuid.UUID{foreignID, uuid.New()} {
			wantCode(t, doJSON(t, h, http.MethodPost, "/devices/"+id.String()+"/revoke", nil, []*http.Cookie{bound}, nil),
				http.StatusNotFound)
		}
	})
}

func TestDeviceCookieOfAnotherBusinessIsLeftAlone(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		a := seedShop(ctx, t, tx)
		b := seedShop(ctx, t, tx)
		h := newDeviceAPI(tx)

		_, _, cookieA := authorize(t, h, login(t, h, a.email, a.password), map[string]any{"name": "Counter"})

		rec := doJSON(t, h, http.MethodPost, "/auth/login",
			map[string]string{"email": b.email, "password": b.password}, []*http.Cookie{cookieA}, nil)
		wantCode(t, rec, http.StatusOK)
		requireUntouched(t, rec)
		if got := decodePrincipal(t, rec).Device; got != nil {
			t.Fatalf("business B on A's device = %+v, want null", got)
		}
		sessionB := findCookie(t, rec, auth.SessionCookieName)

		// B takes over the browser; A's device stays as it was.
		_, _, cookieB := authorize(t, h, sessionB, map[string]any{"name": "Counter"}, cookieA)
		if cookieB.Value == cookieA.Value {
			t.Fatalf("B got A's device token")
		}
		if got := deviceStatus(t, h, cookieA); got.Status != "authorized" || got.Device.ID == uuid.Nil {
			t.Errorf("A's token = %+v, want still authorized", got)
		}
		wantCode(t, devicePINLogin(t, h, cookieB, a.cashier.userID, devicePIN), http.StatusForbidden)
		wantCode(t, devicePINLogin(t, h, cookieB, b.cashier.userID, devicePIN), http.StatusOK)
	})
}

func TestAuthorizeDeviceRejections(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		other := seedShop(ctx, t, tx)
		h := newDeviceAPI(tx)
		_, session, cookie := authorize(t, h, login(t, h, s.email, s.password), map[string]any{"name": "Caja Única"})

		post := func(body map[string]any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
			return doJSON(t, h, http.MethodPost, "/devices", body, append([]*http.Cookie{session}, cookies...), nil)
		}

		rec := post(map[string]any{"name": "Another name"}, cookie)
		wantCode(t, rec, http.StatusConflict)
		requireUntouched(t, rec)

		rec = post(map[string]any{"name": " caja única "})
		wantCode(t, rec, http.StatusConflict)
		if !strings.Contains(rec.Body.String(), "body.name") {
			t.Errorf("duplicate name = %s, want an error at body.name", rec.Body.String())
		}

		for name, body := range map[string]string{"blank": "   ", "too long": strings.Repeat("ñ", 61), "control": "a\x00b"} {
			if rec := post(map[string]any{"name": body}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "body.name") {
				t.Errorf("%s name = %d %s, want 422 at body.name", name, rec.Code, rec.Body.String())
			}
		}

		execAsTenant(ctx, t, tx, s.tenantID, "UPDATE cash_registers SET is_active = false WHERE id = $1", s.registerID)
		for name, id := range map[string]uuid.UUID{"inactive": s.registerID, "foreign": other.registerID, "unknown": uuid.New()} {
			rec := post(map[string]any{"name": "Other " + name, "cash_register_id": id})
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "body.cash_register_id") {
				t.Errorf("%s register = %d %s, want 422 at body.cash_register_id", name, rec.Code, rec.Body.String())
			}
		}

		// Sixty characters is the limit, and a register is optional.
		rec = post(map[string]any{"name": strings.Repeat("ñ", 60), "cash_register_id": nil})
		wantCode(t, rec, http.StatusCreated)
	})
}

func TestDeviceEndpointsAccess(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		s := seedShop(ctx, t, tx)
		admin := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleAdmin, "Berta Admin", "")
		warehouse := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleWarehouse, "Diego Bodega", "")
		deviceID, device := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
		h := newDeviceAPI(tx)

		calls := []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/devices", nil},
			{http.MethodPost, "/devices", map[string]any{"name": "Mine"}},
			{http.MethodPost, "/devices/" + deviceID.String() + "/revoke", nil},
		}
		for role, session := range map[string]*http.Cookie{
			"anonymous": nil,
			"cashier":   login(t, h, s.cashier.email, cashierPassword),
			"warehouse": login(t, h, warehouse.email, cashierPassword),
		} {
			want := http.StatusForbidden
			var cookies []*http.Cookie
			if session == nil {
				want = http.StatusUnauthorized
			} else {
				cookies = []*http.Cookie{session}
			}
			for _, c := range calls {
				if rec := doJSON(t, h, c.method, c.path, c.body, cookies, nil); rec.Code != want {
					t.Errorf("%s %s %s = %d, want %d", role, c.method, c.path, rec.Code, want)
				}
			}
		}
		rec := doJSON(t, h, http.MethodGet, "/devices", nil, []*http.Cookie{login(t, h, admin.email, cashierPassword)}, nil)
		wantCode(t, rec, http.StatusOK)

		// Another site cannot make the browser log a cashier in.
		rec = doJSON(t, h, http.MethodPost, "/auth/device-pin-login", map[string]any{"user_id": s.cashier.userID, "pin": devicePIN},
			[]*http.Cookie{device}, map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"})
		wantCode(t, rec, http.StatusForbidden)
		if findCookie(t, rec, auth.SessionCookieName) != nil {
			t.Errorf("cross-origin request opened a session")
		}
	})
}

// TestBusyPINChecksAnswer503 holds a cashier's row so that two PIN checks keep
// both slots taken, and checks that the next ones are turned away without
// counting an attempt. It needs committed rows, so it leaves a test business.
func TestBusyPINChecksAnswer503(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	s := seedShop(ctx, t, tx)
	_, device := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	h := newDeviceAPI(pool)
	owner := login(t, h, s.email, s.password)

	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = lock.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := lock.Exec(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", s.tenantID.String()); err != nil {
		t.Fatalf("set tenant: %v", err)
	}
	if _, err := lock.Exec(ctx, "SELECT 1 FROM users WHERE id = $1 FOR UPDATE", s.cashier.userID); err != nil {
		t.Fatalf("lock cashier: %v", err)
	}

	blocked := make(chan *httptest.ResponseRecorder, 2)
	for range cap(blocked) {
		go func() { blocked <- devicePINLogin(t, h, device, s.cashier.userID, devicePIN) }()
	}
	waiting := func() (n int) {
		if err := pool.QueryRow(ctx, `
SELECT count(*) FROM pg_stat_activity
WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%GetPINCandidateForUpdate%'
  AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
			t.Fatalf("count waiting checks: %v", err)
		}
		return n
	}
	// The second one may wait for the first instead of for the lock holder, but
	// both are lock waits.
	for deadline := time.Now().Add(5 * time.Second); waiting() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the PIN checks never waited for the row lock")
		}
	}

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"device-pin-login": devicePINLogin(t, h, device, s.second.userID, wrongDevicePIN),
		"pin-switch":       pinSwitch(t, h, owner, s.second.userID, wrongDevicePIN),
	} {
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "1" {
			t.Errorf("%s with both slots taken = %d Retry-After %q, want 503 and 1", name, rec.Code, rec.Header().Get("Retry-After"))
		}
	}

	if err := lock.Rollback(ctx); err != nil {
		t.Fatalf("release the lock: %v", err)
	}
	for range cap(blocked) {
		if rec := <-blocked; rec.Code != http.StatusOK {
			t.Errorf("blocked PIN login = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
	}
	if err := database.WithTenant(ctx, pool, s.tenantID, func(tx pgx.Tx) error {
		var attempts int
		if err := tx.QueryRow(ctx, "SELECT pin_failed_attempts FROM users WHERE id = $1", s.second.userID).Scan(&attempts); err != nil {
			return err
		}
		if attempts != 0 {
			t.Errorf("attempts after busy checks = %d, want 0", attempts)
		}
		return nil
	}); err != nil {
		t.Fatalf("read attempts: %v", err)
	}
}
