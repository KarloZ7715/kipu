package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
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
		"GET /health":       true,
		"POST /auth/login":  true,
		"POST /auth/logout": true,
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
				if _, ok := req[sessionSecurityScheme]; ok {
					hasSession = true
					break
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
