package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func TestRoleAuthorizationMatrix(t *testing.T) {
	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}

	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	const password = "RoleTestPassword123!"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	// Seed one tenant with one user per fixed role.
	tenantID := uuid.New()
	emails := make(map[string]string, 4)
	roles := []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier, auth.RoleWarehouse}

	if err := database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		q := store.New(sub)
		if _, err := q.CreateTenant(ctx, store.CreateTenantParams{
			ID:        tenantID,
			Nit:       "900555444",
			LegalName: "Roles Test SAS",
			TaxRegime: "responsable_iva",
		}); err != nil {
			return err
		}

		for _, role := range roles {
			user, err := q.CreateUser(ctx, store.CreateUserParams{
				TenantID:     tenantID,
				FullName:     "User " + role,
				Role:         role,
				PasswordHash: hash,
			})
			if err != nil {
				return err
			}
			email := role + "-" + uuid.NewString() + "@example.com"
			emails[role] = email
			if err := q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
				Email:    email,
				TenantID: tenantID,
				UserID:   user.ID,
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed roles: %v", err)
	}

	sm := auth.NewSessionManager(scs.New().Store, true)
	api, handler := newAPI(tx, sm)

	// Register synthetic routes representing costs, expenses, tenant settings,
	// and a general authenticated POS route behind the real requireSession middleware.
	type okOutput struct {
		Body struct {
			OK bool `json:"ok"`
		}
	}
	okHandler := func(_ context.Context, _ *struct{}) (*okOutput, error) {
		out := &okOutput{}
		out.Body.OK = true
		return out, nil
	}

	restrictedRoutes := []string{"/costs", "/expenses", "/tenant/settings"}
	for _, path := range restrictedRoutes {
		huma.Register(api, huma.Operation{
			OperationID: "get-" + path[1:],
			Method:      http.MethodGet,
			Path:        path,
			Security:    requireRoles(auth.RoleOwner, auth.RoleAdmin),
		}, okHandler)
	}
	huma.Register(api, huma.Operation{
		OperationID: "get-pos-any",
		Method:      http.MethodGet,
		Path:        "/pos/any",
		Security:    sessionSecurity(),
	}, okHandler)

	// Unauthenticated requests always get 401 (never 403).
	for _, path := range append(restrictedRoutes, "/pos/any") {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "https://kipu.test"+path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s = %d, want 401", path, rec.Code)
		}
	}

	loginAs := func(t *testing.T, role string) *http.Cookie {
		t.Helper()
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(map[string]string{
			"email":    emails[role],
			"password": password,
		}); err != nil {
			t.Fatalf("encode login: %v", err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "https://kipu.test/auth/login", &buf)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login as %s = %d, want 200", role, rec.Code)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.SessionCookieName {
				return c
			}
		}
		t.Fatalf("login as %s did not set session cookie", role)
		return nil
	}

	wantRestricted := map[string]int{
		auth.RoleOwner:     http.StatusOK,
		auth.RoleAdmin:     http.StatusOK,
		auth.RoleCashier:   http.StatusForbidden,
		auth.RoleWarehouse: http.StatusForbidden,
	}

	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			cookie := loginAs(t, role)

			for _, path := range restrictedRoutes {
				req := httptest.NewRequestWithContext(ctx, http.MethodGet, "https://kipu.test"+path, nil)
				req.AddCookie(cookie)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != wantRestricted[role] {
					t.Errorf("role=%s GET %s = %d, want %d", role, path, rec.Code, wantRestricted[role])
				}
			}

			// A 403 role denial must not destroy the user's session.
			for _, path := range []string{"/pos/any", "/auth/me"} {
				req := httptest.NewRequestWithContext(ctx, http.MethodGet, "https://kipu.test"+path, nil)
				req.AddCookie(cookie)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Errorf("role=%s GET %s after restricted checks = %d, want 200", role, path, rec.Code)
				}
			}
		})
	}
}
