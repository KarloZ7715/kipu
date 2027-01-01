// Package httpapi builds the HTTP handler and OpenAPI document for the Kipu API.
package httpapi

import (
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

const (
	apiTitle   = "Kipu API"
	apiVersion = "0.1.0"

	sessionSecurityScheme = "session"

	salesPath = "/sales"
)

// Option changes how New builds the handler.
type Option func(*options)

type options struct {
	loginLimits           LoginLimits
	passwordGate          *auth.PasswordGate
	trustedProxies        []netip.Prefix
	now                   func() time.Time
	privacyPolicyRequired bool
}

// WithLoginLimits changes the rate limits of POST /auth/login.
func WithLoginLimits(limits LoginLimits) Option {
	return func(o *options) { o.loginLimits = limits }
}

// WithPasswordGate changes how many requests hash passwords at once on login
// and password setup.
func WithPasswordGate(gate *auth.PasswordGate) Option {
	return func(o *options) { o.passwordGate = gate }
}

// WithTrustedProxies names the reverse proxies whose X-Forwarded-For header
// identifies the client. No proxy is trusted by default.
func WithTrustedProxies(proxies []netip.Prefix) Option {
	return func(o *options) { o.trustedProxies = proxies }
}

// WithPrivacyPolicyRequired holds users who have not accepted the current
// privacy policy to their own account until they do. It is off by default.
func WithPrivacyPolicyRequired(required bool) Option {
	return func(o *options) { o.privacyPolicyRequired = required }
}

// WithClock replaces the clock the login rate limits read.
func WithClock(now func() time.Time) Option {
	return func(o *options) { o.now = now }
}

// New returns the root HTTP handler with every API operation registered.
// Huma also serves the generated spec at /openapi.json and /openapi.yaml,
// which the frontend consumes through `pnpm api:types`.
func New(db auth.DB, sessions *scs.SessionManager, opts ...Option) http.Handler {
	_, handler := newAPI(db, sessions, opts...)
	return handler
}

func newAPI(db auth.DB, sessions *scs.SessionManager, opts ...Option) (huma.API, http.Handler) {
	o := options{now: time.Now}
	for _, opt := range opts {
		opt(&o)
	}
	if o.passwordGate == nil {
		o.passwordGate = auth.NewPasswordGate(0, 0, nil)
	}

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
	api.UseMiddleware(requireSession(api, db, sessions, o.privacyPolicyRequired))
	policy := policyCheck{db: db, required: o.privacyPolicyRequired}

	registerHealth(api)
	registerAuth(api, db, sessions, o.passwordGate, newLoginLimiter(o.loginLimits, o.now), policy)
	registerPIN(api, db, sessions, policy)
	registerDevices(api, db, sessions, newLoginLimiter(deviceLoginLimits, o.now), policy)
	registerPrivacy(api, db, sessions, policy)
	registerCustomers(api, db)
	registerCatalog(api, db)
	registerCatalogImport(api, db)
	registerPOS(api, db)
	registerInventory(api, db)
	registerStock(api, db)
	registerPurchasing(api, db)
	registerFiscal(api, db)
	registerCash(api, db)
	registerSales(api, db)
	registerDiscounts(api, db)
	registerReports(api, db)
	registerUsers(api, db)

	handler := withClientIP(o.trustedProxies, sessions.LoadAndSave(cleanupMultipart(noStorePersonalData(mux))))
	return api, http.NewCrossOriginProtection().Handler(handler)
}

// noStorePersonalData keeps every answer about customers, and about sales, which
// name their buyers, out of caches, errors included.
func noStorePersonalData(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, prefix := range []string{customersPath, salesPath} {
			if r.URL.Path == prefix || strings.HasPrefix(r.URL.Path, prefix+"/") {
				w.Header().Set("Cache-Control", "no-store")
			}
		}
		next.ServeHTTP(w, r)
	})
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
