package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func serve(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	rec := httptest.NewRecorder()
	New(nil, scs.New()).ServeHTTP(rec, req)

	return rec
}

func TestHealthReturnsOK(t *testing.T) {
	rec := serve(t, http.MethodGet, "/health")

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != "ok" {
		t.Fatalf("GET /health status field = %q, want %q", body.Status, "ok")
	}
}

func TestOpenAPISpecDocumentsHealth(t *testing.T) {
	rec := serve(t, http.MethodGet, "/openapi.json")

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json status = %d, want %d", rec.Code, http.StatusOK)
	}

	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title string `json:"title"`
		} `json:"info"`
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&spec); err != nil {
		t.Fatalf("decode spec: %v", err)
	}

	if !strings.HasPrefix(spec.OpenAPI, "3.") {
		t.Errorf("openapi version = %q, want 3.x", spec.OpenAPI)
	}
	if spec.Info.Title != apiTitle {
		t.Errorf("info.title = %q, want %q", spec.Info.Title, apiTitle)
	}
	for _, check := range []struct {
		path   string
		method string
	}{
		{"/health", "get"},
		{"/auth/login", "post"},
		{"/auth/logout", "post"},
		{"/auth/me", "get"},
	} {
		if _, ok := spec.Paths[check.path][check.method]; !ok {
			t.Errorf("spec is missing %s %s; paths = %v", strings.ToUpper(check.method), check.path, spec.Paths)
		}
	}
}

// TestEveryNonPublicOperationRequiresSession guards future endpoints so a
// missing Security declaration cannot accidentally expose a protected route.
func TestEveryNonPublicOperationRequiresSession(t *testing.T) {
	rec := serve(t, http.MethodGet, "/openapi.json")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json status = %d, want %d", rec.Code, http.StatusOK)
	}

	var spec struct {
		Paths map[string]map[string]struct {
			Security []map[string][]string `json:"security"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&spec); err != nil {
		t.Fatalf("decode spec: %v", err)
	}

	publicOps := map[string]bool{
		"GET /health":               true,
		"POST /auth/login":          true,
		"POST /auth/logout":         true,
		"POST /auth/password-setup": true,
		"GET /privacy-policy":       true,
		// Both identify the business by the trusted device cookie.
		"GET /auth/device":            true,
		"POST /auth/device-pin-login": true,
	}

	for path, methods := range spec.Paths {
		for method, op := range methods {
			key := strings.ToUpper(method) + " " + path
			if publicOps[key] {
				delete(publicOps, key)
				continue
			}

			hasSession := false
			for _, req := range op.Security {
				scopes, ok := req[sessionSecurityScheme]
				if !ok {
					continue
				}
				hasSession = true
				for _, scope := range scopes {
					if !auth.IsValidRole(scope) {
						t.Errorf("%s: unknown role scope %q in %q security", key, scope, sessionSecurityScheme)
					}
				}
			}
			if !hasSession {
				t.Errorf("%s: missing %q security requirement (add it or list in publicOps)", key, sessionSecurityScheme)
			}
		}
	}

	for stale := range publicOps {
		t.Errorf("%s: listed in publicOps but not present in OpenAPI spec", stale)
	}
}

// Clients type errors from the default response, which Huma leaves out when an
// operation declares its error statuses.
func TestCostCorrectionOperationsDocumentErrors(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]struct {
			Responses map[string]any `json:"responses"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(serve(t, http.MethodGet, "/openapi.json").Body).Decode(&spec); err != nil {
		t.Fatalf("decode spec: %v", err)
	}
	for path, method := range map[string]string{
		"/inventory/cost-adjustments":      "post",
		"/purchases/{id}/reversal-preview": "get",
		"/purchases/{id}/reversal":         "post",
	} {
		if _, ok := spec.Paths[path][method].Responses["default"]; !ok {
			t.Errorf("%s %s: no default error response", method, path)
		}
	}
}

func TestAllowedRoles(t *testing.T) {
	tests := []struct {
		name      string
		op        *huma.Operation
		wantAuth  bool
		wantRoles []string
	}{
		{name: "nil operation", op: nil, wantAuth: false},
		{name: "public operation", op: &huma.Operation{}, wantAuth: false},
		{name: "any authenticated role", op: &huma.Operation{Security: sessionSecurity()}, wantAuth: true},
		{
			name:      "restricted to owner and admin",
			op:        &huma.Operation{Security: requireRoles(auth.RoleOwner, auth.RoleAdmin)},
			wantAuth:  true,
			wantRoles: []string{auth.RoleOwner, auth.RoleAdmin},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotAuth, gotRoles := allowedRoles(tt.op)
			if gotAuth != tt.wantAuth {
				t.Fatalf("allowedRoles() needsSession = %t, want %t", gotAuth, tt.wantAuth)
			}
			if len(gotRoles) != len(tt.wantRoles) {
				t.Fatalf("allowedRoles() roles = %v, want %v", gotRoles, tt.wantRoles)
			}
			for i := range gotRoles {
				if gotRoles[i] != tt.wantRoles[i] {
					t.Fatalf("allowedRoles() roles[%d] = %q, want %q", i, gotRoles[i], tt.wantRoles[i])
				}
			}
		})
	}
}
