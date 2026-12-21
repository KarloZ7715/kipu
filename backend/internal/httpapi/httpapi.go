// Package httpapi builds the HTTP handler and OpenAPI document for the Kipu API.
package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

const (
	apiTitle   = "Kipu API"
	apiVersion = "0.1.0"
)

// New returns the root HTTP handler with every API operation registered.
// Huma also serves the generated spec at /openapi.json and /openapi.yaml,
// which the frontend consumes through `pnpm api:types`.
func New() http.Handler {
	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig(apiTitle, apiVersion))

	registerHealth(api)

	return mux
}
