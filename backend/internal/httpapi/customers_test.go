package httpapi

import (
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func operationsOf(item *huma.PathItem) []*huma.Operation {
	var ops []*huma.Operation
	for _, op := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch} {
		if op != nil {
			ops = append(ops, op)
		}
	}
	return ops
}

// URLs end up in proxy logs and browser history, so no operation about
// customers may take their data there.
func TestCustomerOperationsKeepPersonalDataOutOfURLs(t *testing.T) {
	api, _ := newAPI(nil, auth.NewSessionManager(scs.New().Store, true))

	var operations int
	for path, item := range api.OpenAPI().Paths {
		if path != customersPath && !strings.HasPrefix(path, customersPath+"/") {
			continue
		}
		for _, op := range operationsOf(item) {
			operations++
			for _, p := range op.Parameters {
				switch {
				case p.In == "path" && p.Name == "id":
				case p.In == "query" && p.Name == "purpose" && path == customersPath+"/privacy-notice":
				default:
					t.Errorf("%s %s declares the %s parameter %q: send personal data in the body",
						op.Method, path, p.In, p.Name)
				}
			}
		}
	}
	if operations == 0 {
		t.Fatal("found no customer operations")
	}
}
