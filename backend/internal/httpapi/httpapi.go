// Package httpapi builds the HTTP handler and OpenAPI document for the Kipu API.
package httpapi

import (
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

const (
	apiTitle   = "Kipu API"
	apiVersion = "0.1.0"

	sessionSecurityScheme = "session"
)

// New returns the root HTTP handler with every API operation registered.
// Huma also serves the generated spec at /openapi.json and /openapi.yaml,
// which the frontend consumes through `pnpm api:types`.
func New(db auth.DB, sessions *scs.SessionManager) http.Handler {
	_, handler := newAPI(db, sessions)
	return handler
}

func newAPI(db auth.DB, sessions *scs.SessionManager) (huma.API, http.Handler) {
	mux := http.NewServeMux()

	cfg := huma.DefaultConfig(apiTitle, apiVersion)
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		sessionSecurityScheme: {
			Type: "apiKey",
			In:   "cookie",
			Name: auth.SessionCookieName,
		},
	}

	api := humago.New(mux, cfg)
	api.UseMiddleware(requireSession(api, db, sessions))

	registerHealth(api)
	registerAuth(api, db, sessions)
	registerPIN(api, db, sessions)
	registerCatalog(api, db)
	registerCatalogImport(api, db)
	registerInventory(api, db)
	registerPurchasing(api, db)
	registerFiscal(api, db)
	registerCash(api, db)
	registerUsers(api, db)

	return api, http.NewCrossOriginProtection().Handler(sessions.LoadAndSave(cleanupMultipart(mux)))
}

// cleanupMultipart removes any spilled multipart temp files from the request
// cloned by scs's LoadAndSave middleware, including when Huma rejects a request
// with 422 before the operation handler runs.
func cleanupMultipart(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		next.ServeHTTP(w, r)
	})
}
