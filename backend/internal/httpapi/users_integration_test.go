package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

type savedUser struct {
	User   UserBody
	Access *UserAccessBody
}

type userList struct {
	Items      []UserBody
	AdminLimit *int32 `json:"admin_limit"`
	AdminCount int64  `json:"admin_count"`
}

func userBody(role, access string) map[string]any {
	body := map[string]any{"full_name": "Luisa Mora", "role": role}
	if role == auth.RoleCashier {
		body["pin"] = access
	} else {
		body["email"] = access
	}
	return body
}

// change is the update that keeps u as it is, except for the given fields.
func change(u UserBody, fields map[string]any) map[string]any {
	body := map[string]any{"full_name": u.FullName, "role": u.Role, "is_active": u.IsActive}
	for k, v := range fields {
		body[k] = v
	}
	return body
}

func newEmail() string { return "user-" + uuid.NewString() + "@example.com" }

func (e *catalogTestEnv) userWithRole(t *testing.T, owner *http.Cookie, role string) UserBody {
	t.Helper()
	var list userList
	e.cash(t, http.MethodGet, "/users", nil, owner, http.StatusOK, &list)
	for _, u := range list.Items {
		if u.Role == role {
			return u
		}
	}
	t.Fatalf("no user with role %s", role)
	return UserBody{}
}

func (e *catalogTestEnv) setAdminLimit(t *testing.T, limit int) {
	t.Helper()
	if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(e.ctx, "UPDATE tenants SET admin_user_limit = $1 WHERE id = $2", limit, e.tenantA)
		return err
	}); err != nil {
		t.Fatalf("set limit: %v", err)
	}
}

func TestUserRoles(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := env.userWithRole(t, cookies[auth.RoleOwner], auth.RoleOwner)
	warehouse := env.userWithRole(t, cookies[auth.RoleOwner], auth.RoleWarehouse)
	ownerPath, path := "/users/"+owner.ID.String(), "/users/"+warehouse.ID.String()
	valid := userBody(auth.RoleCashier, "1234")

	for _, tt := range []struct {
		name, method, path string
		body               any
		cookie             *http.Cookie
		want               int
	}{
		{"anonymous list", http.MethodGet, "/users", nil, nil, http.StatusUnauthorized},
		{"anonymous create", http.MethodPost, "/users", valid, nil, http.StatusUnauthorized},
		{"cashier list", http.MethodGet, "/users", nil, cookies[auth.RoleCashier], http.StatusForbidden},
		{"warehouse create", http.MethodPost, "/users", valid, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"warehouse renew", http.MethodPost, path + "/access", nil, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"admin creates owner", http.MethodPost, "/users", userBody(auth.RoleOwner, newEmail()), cookies[auth.RoleAdmin], http.StatusForbidden},
		{"admin renames owner", http.MethodPatch, ownerPath, change(owner, map[string]any{"full_name": "X"}), cookies[auth.RoleAdmin], http.StatusForbidden},
		{"admin demotes owner", http.MethodPatch, ownerPath, change(owner, map[string]any{"role": "admin"}), cookies[auth.RoleAdmin], http.StatusForbidden},
		{"admin promotes to owner", http.MethodPatch, path, change(warehouse, map[string]any{"role": "owner"}), cookies[auth.RoleAdmin], http.StatusForbidden},
		{"admin renews owner access", http.MethodPost, ownerPath + "/access", nil, cookies[auth.RoleAdmin], http.StatusForbidden},
		{"other tenant update", http.MethodPatch, path, change(warehouse, nil), cookieB, http.StatusNotFound},
		{"other tenant renew", http.MethodPost, path + "/access", nil, cookieB, http.StatusNotFound},
		{"admin creates cashier", http.MethodPost, "/users", valid, cookies[auth.RoleAdmin], http.StatusCreated},
		{"admin renames warehouse", http.MethodPatch, path, change(warehouse, map[string]any{"full_name": "X"}), cookies[auth.RoleAdmin], http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) { env.cash(t, tt.method, tt.path, tt.body, tt.cookie, tt.want, nil) })
	}

	var other userList
	env.cash(t, http.MethodGet, "/users", nil, cookieB, http.StatusOK, &other)
	if len(other.Items) != 1 || other.AdminCount != 1 || other.AdminLimit != nil {
		t.Errorf("tenant B users = %+v, want only its owner", other)
	}
}

func TestUserWithPassword(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	const password = "a-long-new-password"
	email := newEmail()

	var saved, renewed savedUser
	env.cash(t, http.MethodPost, "/users", userBody(auth.RoleWarehouse, email), owner, http.StatusCreated, &saved)
	u := saved.User
	if !u.IsActive || !u.AwaitingPassword || u.HasPIN || u.Email == nil || *u.Email != email || saved.Access == nil {
		t.Fatalf("created user = %+v, access %v, want an active one waiting for a password", u, saved.Access)
	}
	path := "/users/" + u.ID.String()

	// An email enters one business only.
	for _, cookie := range []*http.Cookie{owner, cookieB} {
		body := env.cash(t, http.MethodPost, "/users", userBody(auth.RoleAdmin, strings.ToUpper(email)), cookie, http.StatusConflict, nil)
		if !strings.Contains(body, "body.email") {
			t.Errorf("taken email body = %s, want an error at body.email", body)
		}
	}

	env.cash(t, http.MethodPost, path+"/access", nil, owner, http.StatusOK, &renewed)
	setup := func(token string, want int) {
		t.Helper()
		env.cash(t, http.MethodPost, "/auth/password-setup",
			map[string]any{"email": email, "token": token, "password": password}, nil, want, nil)
	}
	setup(saved.Access.Token, http.StatusForbidden)
	setup(renewed.Access.Token, http.StatusNoContent)
	session, idle := env.login(email, password), env.login(email, password)
	env.cash(t, http.MethodPost, path+"/access", nil, owner, http.StatusConflict, nil)

	// Deactivating cuts the open session and the login; reactivating restores
	// the login with the same password.
	env.cash(t, http.MethodGet, "/auth/me", nil, session, http.StatusOK, nil)
	env.cash(t, http.MethodPatch, path, change(u, map[string]any{"is_active": false}), owner, http.StatusOK, nil)
	env.cash(t, http.MethodGet, "/auth/me", nil, session, http.StatusUnauthorized, nil)
	credentials := map[string]any{"email": email, "password": password}
	env.cash(t, http.MethodPost, "/auth/login", credentials, nil, http.StatusUnauthorized, nil)
	saved = savedUser{}
	env.cash(t, http.MethodPatch, path, change(u, nil), owner, http.StatusOK, &saved)
	if saved.Access != nil || saved.User.AwaitingPassword {
		t.Errorf("reactivated user = %+v, want the password kept", saved)
	}
	// The old session stays closed, although it made no request in between.
	env.cash(t, http.MethodGet, "/auth/me", nil, idle, http.StatusUnauthorized, nil)
	env.login(email, password)

	// A change only touches the fields it sends.
	env.cash(t, http.MethodPatch, path, map[string]any{"is_active": false}, owner, http.StatusOK, nil)
	env.cash(t, http.MethodPatch, path, map[string]any{"full_name": "Renamed"}, owner, http.StatusOK, &saved)
	if saved.User.IsActive || saved.User.FullName != "Renamed" || saved.User.Role != auth.RoleWarehouse {
		t.Errorf("renamed user = %+v, want it still inactive in warehouse", saved.User)
	}

	env.cash(t, http.MethodPatch, path, change(u, map[string]any{"email": newEmail()}), owner, http.StatusUnprocessableEntity, nil)
}

func TestCashierUser(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]

	for name, body := range map[string]map[string]any{
		"without PIN":    {"full_name": "Luisa", "role": "cashier"},
		"with email":     {"full_name": "Luisa", "role": "cashier", "pin": "1234", "email": newEmail()},
		"short PIN":      {"full_name": "Luisa", "role": "cashier", "pin": "123"},
		"blank name":     {"full_name": " ", "role": "cashier", "pin": "1234"},
		"admin with PIN": {"full_name": "Luisa", "role": "admin", "pin": "1234", "email": newEmail()},
		"admin no email": {"full_name": "Luisa", "role": "admin"},
	} {
		t.Run(name, func(t *testing.T) {
			env.cash(t, http.MethodPost, "/users", body, owner, http.StatusUnprocessableEntity, nil)
		})
	}

	var saved savedUser
	t.Run("without a PIN yet", func(t *testing.T) {
		// The seeded cashier enters with email and never set a PIN.
		seeded := env.userWithRole(t, owner, auth.RoleCashier)
		path := "/users/" + seeded.ID.String()
		env.cash(t, http.MethodPatch, path, map[string]any{"full_name": "Renamed"}, owner, http.StatusOK, &saved)
		if saved.User.FullName != "Renamed" || saved.User.HasPIN {
			t.Errorf("renamed cashier = %+v, want the new name and still no PIN", saved.User)
		}
		env.cash(t, http.MethodPatch, path, map[string]any{"is_active": false}, owner, http.StatusOK, nil)
		env.cash(t, http.MethodGet, "/auth/me", nil, cookies[auth.RoleCashier], http.StatusUnauthorized, nil)
	})

	env.cash(t, http.MethodPost, "/users", userBody(auth.RoleCashier, "1234"), owner, http.StatusCreated, &saved)
	u := saved.User
	if !u.HasPIN || u.Email != nil || u.AwaitingPassword || saved.Access != nil {
		t.Fatalf("created cashier = %+v, want one that only has a PIN", saved)
	}
	path := "/users/" + u.ID.String()

	enter := func(pin string, want int) *http.Cookie {
		t.Helper()
		rec := env.do(http.MethodPost, "/auth/pin-switch", env.login(*env.userWithRole(t, owner, auth.RoleAdmin).Email, "CatalogTestPassword123!"),
			map[string]any{"user_id": u.ID, "pin": pin})
		if rec.Code != want {
			t.Fatalf("PIN switch = %d, want %d; body=%s", rec.Code, want, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.SessionCookieName {
				return c
			}
		}
		return nil
	}
	enter("1234", http.StatusOK)
	env.cash(t, http.MethodPatch, path, change(u, map[string]any{"pin": "567890"}), owner, http.StatusOK, nil)
	enter("1234", http.StatusForbidden)
	terminal := enter("567890", http.StatusOK)

	// A promotion needs an email, drops the PIN that someone else assigned, and
	// ends the sessions that were opened with it.
	promotion := map[string]any{"role": "admin"}
	env.cash(t, http.MethodPatch, path, change(u, promotion), owner, http.StatusUnprocessableEntity, nil)
	env.cash(t, http.MethodGet, "/auth/me", nil, terminal, http.StatusOK, nil)
	promotion["email"] = newEmail()
	env.cash(t, http.MethodPatch, path, change(u, promotion), owner, http.StatusOK, &saved)
	if saved.User.HasPIN || !saved.User.AwaitingPassword || saved.Access == nil {
		t.Errorf("promoted cashier = %+v, want an access and no PIN", saved)
	}
	env.cash(t, http.MethodGet, "/users", nil, terminal, http.StatusUnauthorized, nil)

	// Back to cashier: a new PIN is required, and the terminal works again.
	env.cash(t, http.MethodPatch, path, change(u, nil), owner, http.StatusUnprocessableEntity, nil)
	env.cash(t, http.MethodPatch, path, change(u, map[string]any{"pin": "4321"}), owner, http.StatusOK, nil)
	env.cash(t, http.MethodGet, "/auth/me", nil, enter("4321", http.StatusOK), http.StatusOK, nil)
}

func TestSupervisorPINFollowsTheRole(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	admin := env.userWithRole(t, owner, auth.RoleAdmin)
	path := "/users/" + admin.ID.String()
	setPIN := map[string]any{"current_password": "CatalogTestPassword123!", "pin": "482159"}
	changeRole := func(role string, wantPIN bool) {
		t.Helper()
		var saved savedUser
		env.cash(t, http.MethodPatch, path, map[string]any{"role": role}, owner, http.StatusOK, &saved)
		if saved.User.Role != role || saved.User.HasPIN != wantPIN {
			t.Errorf("user = %+v, want role %s and has_pin %t", saved.User, role, wantPIN)
		}
	}

	env.cash(t, http.MethodPut, "/auth/me/pin", setPIN, cookies[auth.RoleAdmin], http.StatusNoContent, nil)
	// Nobody else can choose a supervisor's PIN.
	env.cash(t, http.MethodPatch, path, map[string]any{"pin": "111111"}, owner, http.StatusUnprocessableEntity, nil)

	changeRole(auth.RoleOwner, true)
	changeRole(auth.RoleAdmin, true)
	changeRole(auth.RoleWarehouse, false)
	changeRole(auth.RoleAdmin, false)
}

func TestAdminUserLimit(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	warehouse := env.userWithRole(t, owner, auth.RoleWarehouse)
	path := "/users/" + warehouse.ID.String()
	setActive := func(active bool, want int) {
		t.Helper()
		env.cash(t, http.MethodPatch, path, change(warehouse, map[string]any{"is_active": active}), owner, want, nil)
	}

	// The business starts with an owner, an admin, and a warehouse user.
	env.setAdminLimit(t, 3)
	body := env.cash(t, http.MethodPost, "/users", userBody(auth.RoleAdmin, newEmail()), owner, http.StatusConflict, nil)
	if !strings.Contains(body, "limit") {
		t.Errorf("body = %s, want it to mention the limit", body)
	}

	var cashier savedUser
	for i := range 20 {
		env.cash(t, http.MethodPost, "/users", userBody(auth.RoleCashier, fmt.Sprintf("%04d", i)), owner, http.StatusCreated, &cashier)
	}
	promotion := change(cashier.User, map[string]any{"role": "warehouse", "email": newEmail()})
	env.cash(t, http.MethodPatch, "/users/"+cashier.User.ID.String(), promotion, owner, http.StatusConflict, nil)

	// An inactive user frees a place, and needs one to come back.
	setActive(false, http.StatusOK)
	env.cash(t, http.MethodPatch, "/users/"+cashier.User.ID.String(), promotion, owner, http.StatusOK, nil)
	setActive(true, http.StatusConflict)

	// Lowering the limit deactivates nobody and still allows other changes.
	env.setAdminLimit(t, 1)
	var list userList
	env.cash(t, http.MethodGet, "/users", nil, owner, http.StatusOK, &list)
	if list.AdminCount != 3 || list.AdminLimit == nil || *list.AdminLimit != 1 {
		t.Errorf("list = %d of %v, want 3 of 1", list.AdminCount, list.AdminLimit)
	}
	admin := env.userWithRole(t, owner, auth.RoleAdmin)
	env.cash(t, http.MethodPatch, "/users/"+admin.ID.String(), change(admin, map[string]any{"role": "warehouse"}), owner, http.StatusOK, nil)
}

func TestLastOwner(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cookie := cookies[auth.RoleOwner]
	owner := env.userWithRole(t, cookie, auth.RoleOwner)
	path := "/users/" + owner.ID.String()
	demotion, deactivation := change(owner, map[string]any{"role": "admin"}), change(owner, map[string]any{"is_active": false})

	env.cash(t, http.MethodPatch, path, demotion, cookie, http.StatusConflict, nil)
	env.cash(t, http.MethodPatch, path, deactivation, cookie, http.StatusConflict, nil)

	// Neither an owner who cannot enter yet nor an inactive one counts.
	var second savedUser
	email := newEmail()
	env.cash(t, http.MethodPost, "/users", userBody(auth.RoleOwner, email), cookie, http.StatusCreated, &second)
	secondPath := "/users/" + second.User.ID.String()
	env.cash(t, http.MethodPatch, path, demotion, cookie, http.StatusConflict, nil)
	env.cash(t, http.MethodPatch, path, deactivation, cookie, http.StatusConflict, nil)
	env.cash(t, http.MethodPatch, secondPath, map[string]any{"is_active": false}, cookie, http.StatusOK, nil)
	env.cash(t, http.MethodPatch, secondPath, map[string]any{"is_active": true}, cookie, http.StatusOK, nil)
	env.cash(t, http.MethodPost, "/auth/password-setup",
		map[string]any{"email": email, "token": second.Access.Token, "password": "a-long-new-password"}, nil, http.StatusNoContent, nil)
	env.cash(t, http.MethodPatch, secondPath, change(second.User, map[string]any{"is_active": false}), cookie, http.StatusOK, nil)
	env.cash(t, http.MethodPatch, path, demotion, cookie, http.StatusConflict, nil)
	inactive := map[string]any{"full_name": "Renamed", "is_active": false}
	env.cash(t, http.MethodPatch, secondPath, change(second.User, inactive), cookie, http.StatusOK, nil)

	env.cash(t, http.MethodPatch, secondPath, change(second.User, nil), cookie, http.StatusOK, nil)
	env.cash(t, http.MethodPatch, path, demotion, cookie, http.StatusOK, nil)
	// The change applies to the open session.
	env.cash(t, http.MethodPatch, secondPath, change(second.User, nil), cookie, http.StatusForbidden, nil)
}
