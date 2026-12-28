package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const cashierPassword = "CashierPass123!" //nolint:gosec // G101: fixture value, not a credential.

type seededCashier struct {
	userID   uuid.UUID
	email    string
	fullName string
}

// seedUserInTenant adds a user with an email identity to an existing tenant
// and, when pin is not empty, sets its PIN.
func seedUserInTenant(ctx context.Context, t *testing.T, tx pgx.Tx, tenantID uuid.UUID, role, fullName, pin string) seededCashier {
	t.Helper()

	passwordHash, err := auth.HashPassword(cashierPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	c := seededCashier{email: "cashier-" + uuid.NewString() + "@example.com", fullName: fullName}
	if err := database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		q := store.New(sub)
		user, err := q.CreateUser(ctx, store.CreateUserParams{
			TenantID: tenantID, FullName: fullName, Role: role, PasswordHash: passwordHash,
		})
		if err != nil {
			return err
		}
		c.userID = user.ID

		if err := q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
			Email: c.email, TenantID: tenantID, UserID: user.ID,
		}); err != nil {
			return err
		}

		if pin == "" {
			return nil
		}
		pinHash, err := auth.HashPassword(pin)
		if err != nil {
			return err
		}
		return q.SetUserPIN(ctx, store.SetUserPINParams{PinHash: &pinHash, TenantID: tenantID, ID: user.ID})
	}); err != nil {
		t.Fatalf("seed %s: %v", role, err)
	}

	return c
}

func login(t *testing.T, h http.Handler, email, password string) *http.Cookie {
	t.Helper()

	rec := doJSON(t, h, http.MethodPost, "/auth/login", map[string]string{"email": email, "password": password}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /auth/login = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	cookie := findCookie(t, rec, auth.SessionCookieName)
	if cookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	return cookie
}

func pinSwitch(t *testing.T, h http.Handler, cookie *http.Cookie, userID uuid.UUID, pin string) *httptest.ResponseRecorder {
	t.Helper()
	return doJSON(t, h, http.MethodPost, "/auth/pin-switch", map[string]any{"user_id": userID, "pin": pin}, []*http.Cookie{cookie}, nil)
}

type pinState struct {
	attempts    int32
	lockedUntil *time.Time
}

func readPINState(ctx context.Context, t *testing.T, tx pgx.Tx, tenantID, userID uuid.UUID) pinState {
	t.Helper()

	var s pinState
	if err := database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		return sub.QueryRow(ctx,
			"SELECT pin_failed_attempts, pin_locked_until FROM users WHERE tenant_id = $1 AND id = $2",
			tenantID, userID).Scan(&s.attempts, &s.lockedUntil)
	}); err != nil {
		t.Fatalf("read PIN state: %v", err)
	}
	return s
}

func TestPINSwitchChangesActiveUserAndRotatesSession(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedAccount(ctx, t, tx, "SuperSecret123!")
		cashier := seedUserInTenant(ctx, t, tx, owner.tenantID, "cashier", "Bruno Diaz", "4821")
		seedUserInTenant(ctx, t, tx, owner.tenantID, "cashier", "Carla No Pin", "")
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true))

		terminal := login(t, h, owner.email, owner.password)

		// The picker lists only cashiers that have a PIN.
		rec := doJSON(t, h, http.MethodGet, "/auth/pin-users", nil, []*http.Cookie{terminal}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /auth/pin-users = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		var list struct {
			Users []httpapi.PINUserBody `json:"users"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
			t.Fatalf("decode pin users: %v", err)
		}
		if len(list.Users) != 1 || list.Users[0].UserID != cashier.userID || list.Users[0].FullName != cashier.fullName {
			t.Fatalf("GET /auth/pin-users = %+v, want only %s", list.Users, cashier.fullName)
		}

		rec = pinSwitch(t, h, terminal, cashier.userID, "4821")
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /auth/pin-switch = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		got := decodePrincipal(t, rec)
		want := httpapi.PrincipalBody{TenantID: owner.tenantID, UserID: cashier.userID, FullName: cashier.fullName, Role: "cashier", EnabledModules: []string{}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("pin-switch principal = %+v, want %+v", got, want)
		}

		switched := findCookie(t, rec, auth.SessionCookieName)
		if switched == nil || switched.Value == "" || switched.Value == terminal.Value {
			t.Fatalf("session token was not rotated on PIN switch: old=%q new=%v", terminal.Value, switched)
		}

		// /auth/me, which later feeds created_by, now resolves to the cashier.
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{switched}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /auth/me after switch = %d, want 200", rec.Code)
		}
		if me := decodePrincipal(t, rec); !reflect.DeepEqual(me, want) {
			t.Fatalf("GET /auth/me after switch = %+v, want %+v", me, want)
		}

		// The pre-switch token no longer works.
		rec = doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{terminal}, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET /auth/me with pre-switch cookie = %d, want 401", rec.Code)
		}
	})
}

func TestPINSwitchLocksAfterRepeatedFailures(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedAccount(ctx, t, tx, "SuperSecret123!")
		cashier := seedUserInTenant(ctx, t, tx, owner.tenantID, "cashier", "Bruno Diaz", "4821")
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true))
		terminal := login(t, h, owner.email, owner.password)

		for i := 1; i <= auth.PINMaxAttempts; i++ {
			if rec := pinSwitch(t, h, terminal, cashier.userID, "0000"); rec.Code != http.StatusForbidden {
				t.Fatalf("wrong PIN attempt %d = %d, want 403", i, rec.Code)
			}
		}

		state := readPINState(ctx, t, tx, owner.tenantID, cashier.userID)
		if state.attempts != auth.PINMaxAttempts || state.lockedUntil == nil {
			t.Fatalf("after %d wrong PINs: attempts=%d lockedUntil=%v, want locked", auth.PINMaxAttempts, state.attempts, state.lockedUntil)
		}
		if d := time.Until(*state.lockedUntil); d < auth.PINLockout-time.Minute || d > auth.PINLockout {
			t.Errorf("lock lasts %v, want about %v", d, auth.PINLockout)
		}

		// While locked, even the correct PIN is refused and the terminal
		// session is kept.
		if rec := pinSwitch(t, h, terminal, cashier.userID, "4821"); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("correct PIN while locked = %d, want 429", rec.Code)
		}
		if rec := doJSON(t, h, http.MethodGet, "/auth/me", nil, []*http.Cookie{terminal}, nil); rec.Code != http.StatusOK {
			t.Fatalf("terminal session after lockout = %d, want 200", rec.Code)
		}

		// Expire the lock. The next wrong PIN starts a new count instead of
		// locking again right away.
		if err := database.WithTenant(ctx, tx, owner.tenantID, func(sub pgx.Tx) error {
			_, err := sub.Exec(ctx, "UPDATE users SET pin_locked_until = now() - interval '1 minute' WHERE tenant_id = $1 AND id = $2",
				owner.tenantID, cashier.userID)
			return err
		}); err != nil {
			t.Fatalf("expire lock: %v", err)
		}
		if rec := pinSwitch(t, h, terminal, cashier.userID, "0000"); rec.Code != http.StatusForbidden {
			t.Fatalf("wrong PIN after lock expiry = %d, want 403", rec.Code)
		}
		if state := readPINState(ctx, t, tx, owner.tenantID, cashier.userID); state.attempts != 1 || state.lockedUntil != nil {
			t.Fatalf("after expiry and one wrong PIN: attempts=%d lockedUntil=%v, want 1 and unlocked", state.attempts, state.lockedUntil)
		}

		// A correct PIN switches and resets the count.
		if rec := pinSwitch(t, h, terminal, cashier.userID, "4821"); rec.Code != http.StatusOK {
			t.Fatalf("correct PIN after lock expiry = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if state := readPINState(ctx, t, tx, owner.tenantID, cashier.userID); state.attempts != 0 || state.lockedUntil != nil {
			t.Fatalf("after a correct PIN: attempts=%d lockedUntil=%v, want reset", state.attempts, state.lockedUntil)
		}
	})
}

func TestPINSwitchRejectsIneligibleTargetsIdentically(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedAccount(ctx, t, tx, "SuperSecret123!")
		other := seedAccount(ctx, t, tx, "OtherSecret123!")
		foreignCashier := seedUserInTenant(ctx, t, tx, other.tenantID, "cashier", "Foreign Cashier", "4821")
		admin := seedUserInTenant(ctx, t, tx, owner.tenantID, "admin", "Admin With Pin", "4821")
		noPIN := seedUserInTenant(ctx, t, tx, owner.tenantID, "cashier", "No Pin", "")
		inactive := seedUserInTenant(ctx, t, tx, owner.tenantID, "cashier", "Inactive", "4821")
		if err := database.WithTenant(ctx, tx, owner.tenantID, func(sub pgx.Tx) error {
			_, err := sub.Exec(ctx, "UPDATE users SET is_active = false WHERE tenant_id = $1 AND id = $2", owner.tenantID, inactive.userID)
			return err
		}); err != nil {
			t.Fatalf("deactivate cashier: %v", err)
		}

		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true))
		terminal := login(t, h, owner.email, owner.password)

		tests := []struct {
			name   string
			userID uuid.UUID
		}{
			{name: "cashier of another tenant", userID: foreignCashier.userID},
			{name: "non-cashier role", userID: admin.userID},
			{name: "cashier without PIN", userID: noPIN.userID},
			{name: "inactive cashier", userID: inactive.userID},
			{name: "unknown user", userID: uuid.New()},
		}

		var firstBody string
		for _, tt := range tests {
			rec := pinSwitch(t, h, terminal, tt.userID, "4821")
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s: POST /auth/pin-switch = %d, want 403", tt.name, rec.Code)
				continue
			}
			if firstBody == "" {
				firstBody = rec.Body.String()
			} else if rec.Body.String() != firstBody {
				t.Errorf("%s: body %q differs from %q", tt.name, rec.Body.String(), firstBody)
			}
		}

		// The other tenant's cashier was never touched by this tenant's attempts.
		if state := readPINState(ctx, t, tx, other.tenantID, foreignCashier.userID); state.attempts != 0 {
			t.Errorf("foreign cashier attempts = %d, want 0", state.attempts)
		}
	})
}

func TestSetMyPIN(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedAccount(ctx, t, tx, "SuperSecret123!")
		cashier := seedUserInTenant(ctx, t, tx, owner.tenantID, "cashier", "Bruno Diaz", "")
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true))

		cashierSession := login(t, h, cashier.email, cashierPassword)
		setPIN := func(cookie *http.Cookie, password, pin string) *httptest.ResponseRecorder {
			return doJSON(t, h, http.MethodPut, "/auth/me/pin",
				map[string]string{"current_password": password, "pin": pin}, []*http.Cookie{cookie}, nil)
		}

		if rec := setPIN(cashierSession, "wrong-password", "4821"); rec.Code != http.StatusForbidden {
			t.Fatalf("PUT /auth/me/pin with wrong password = %d, want 403", rec.Code)
		}
		for _, pin := range []string{"123", "1234567", "12a4", " 1234"} {
			if rec := setPIN(cashierSession, cashierPassword, pin); rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("PUT /auth/me/pin with PIN %q = %d, want 422", pin, rec.Code)
			}
		}
		if rec := setPIN(cashierSession, cashierPassword, "4821"); rec.Code != http.StatusNoContent {
			t.Fatalf("PUT /auth/me/pin = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}

		// A supervisor PIN needs 6 digits that are not easy to guess.
		ownerSession := login(t, h, owner.email, owner.password)
		admin := seedUserInTenant(ctx, t, tx, owner.tenantID, auth.RoleAdmin, "Berta Admin", "")
		adminSession := login(t, h, admin.email, cashierPassword)
		for _, pin := range []string{"4821", "48215", "000000", "123456", "987654"} {
			if rec := setPIN(ownerSession, owner.password, pin); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "body.pin") {
				t.Errorf("owner PUT /auth/me/pin with PIN %q = %d %s, want 422 at body.pin", pin, rec.Code, rec.Body.String())
			}
		}
		if rec := setPIN(ownerSession, "wrong-password", "482159"); rec.Code != http.StatusForbidden {
			t.Errorf("owner PUT /auth/me/pin with wrong password = %d, want 403", rec.Code)
		}
		if rec := setPIN(ownerSession, owner.password, "482159"); rec.Code != http.StatusNoContent {
			t.Fatalf("owner PUT /auth/me/pin = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}
		if rec := setPIN(adminSession, cashierPassword, "482159"); rec.Code != http.StatusNoContent {
			t.Fatalf("admin PUT /auth/me/pin = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
		}

		// It never switches the session, and those tries are not counted.
		if rec := pinSwitch(t, h, cashierSession, owner.userID, "482159"); rec.Code != http.StatusForbidden {
			t.Errorf("POST /auth/pin-switch to the owner = %d, want 403", rec.Code)
		}
		if state := readPINState(ctx, t, tx, owner.tenantID, owner.userID); state.attempts != 0 {
			t.Errorf("owner attempts after a PIN switch = %d, want 0", state.attempts)
		}

		// Each picker lists its own roles.
		for path, want := range map[string]string{
			"/auth/supervisors": owner.fullName + ", " + admin.fullName,
			"/auth/pin-users":   cashier.fullName,
		} {
			rec := doJSON(t, h, http.MethodGet, path, nil, []*http.Cookie{cashierSession}, nil)
			var list struct {
				Users []httpapi.PINUserBody `json:"users"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
				t.Fatalf("decode %s: %v", path, err)
			}
			names := make([]string, len(list.Users))
			for i, u := range list.Users {
				names[i] = u.FullName
			}
			if got := strings.Join(names, ", "); rec.Code != http.StatusOK || got != want {
				t.Errorf("GET %s = %d %q, want 200 %q", path, rec.Code, got, want)
			}
		}

		// The new PIN works from the owner's terminal session.
		if rec := pinSwitch(t, h, ownerSession, cashier.userID, "4821"); rec.Code != http.StatusOK {
			t.Fatalf("POST /auth/pin-switch with the new PIN = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		// Warehouse users can choose a supervisor to approve a disposal, but cannot
		// list PIN users, switch into a cashier session, or have a PIN.
		warehouse := seedUserInTenant(ctx, t, tx, owner.tenantID, auth.RoleWarehouse, "Diego Bodega", "")
		warehouseSession := login(t, h, warehouse.email, cashierPassword)
		if rec := doJSON(t, h, http.MethodGet, "/auth/pin-users", nil, []*http.Cookie{warehouseSession}, nil); rec.Code != http.StatusForbidden {
			t.Errorf("warehouse GET /auth/pin-users = %d, want 403", rec.Code)
		}
		if rec := doJSON(t, h, http.MethodGet, "/auth/supervisors", nil, []*http.Cookie{warehouseSession}, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), owner.fullName) {
			t.Errorf("warehouse GET /auth/supervisors = %d, want 200 with the owner (body=%s)", rec.Code, rec.Body.String())
		}
		if rec := setPIN(warehouseSession, cashierPassword, "482159"); rec.Code != http.StatusForbidden {
			t.Errorf("warehouse PUT /auth/me/pin = %d, want 403", rec.Code)
		}
		if rec := pinSwitch(t, h, warehouseSession, cashier.userID, "4821"); rec.Code != http.StatusForbidden {
			t.Errorf("warehouse POST /auth/pin-switch = %d, want 403", rec.Code)
		}
	})
}

func TestPINEndpointsRequireSession(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true))

		tests := []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/auth/pin-users", nil},
			{http.MethodGet, "/auth/supervisors", nil},
			{http.MethodPost, "/auth/pin-switch", map[string]any{"user_id": uuid.New(), "pin": "4821"}},
			{http.MethodPut, "/auth/me/pin", map[string]string{"current_password": "x", "pin": "4821"}},
		}
		for _, tt := range tests {
			if rec := doJSON(t, h, tt.method, tt.path, tt.body, nil, nil); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s without a session = %d, want 401", tt.method, tt.path, rec.Code)
			}
		}
	})
}
