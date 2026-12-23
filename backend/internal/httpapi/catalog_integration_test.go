package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

type catalogTestEnv struct {
	t       *testing.T
	ctx     context.Context
	handler http.Handler
}

func setupCatalogTest(t *testing.T) (*catalogTestEnv, map[string]*http.Cookie, *http.Cookie) {
	t.Helper()

	dbURL := os.Getenv("KIPU_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}

	pool, err := database.NewPool(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(ctx)) })

	const password = "CatalogTestPassword123!"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	roles := []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier, auth.RoleWarehouse}
	tenantA := uuid.New()
	emailsA := make(map[string]string, len(roles))
	if err := seedTenantUsers(ctx, tx, tenantA, "900111222", "Tenant A SAS", hash, roles, emailsA); err != nil {
		t.Fatalf("seed tenant A: %v", err)
	}

	tenantB := uuid.New()
	emailsB := make(map[string]string, 1)
	if err := seedTenantUsers(ctx, tx, tenantB, "900333444", "Tenant B SAS", hash, []string{auth.RoleOwner}, emailsB); err != nil {
		t.Fatalf("seed tenant B: %v", err)
	}

	sm := auth.NewSessionManager(scs.New().Store, true)
	env := &catalogTestEnv{
		t:       t,
		ctx:     ctx,
		handler: New(tx, sm),
	}

	cookiesA := make(map[string]*http.Cookie, len(roles))
	for _, role := range roles {
		cookiesA[role] = env.login(emailsA[role], password)
	}
	cookieB := env.login(emailsB[auth.RoleOwner], password)

	return env, cookiesA, cookieB
}

func seedTenantUsers(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, nit, legalName, hash string, roles []string, emails map[string]string) error {
	return database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		q := store.New(sub)
		if _, err := q.CreateTenant(ctx, store.CreateTenantParams{
			ID:        tenantID,
			Nit:       nit,
			LegalName: legalName,
			TaxRegime: "responsable_iva",
		}); err != nil {
			return err
		}
		for _, role := range roles {
			u, err := q.CreateUser(ctx, store.CreateUserParams{
				TenantID:     tenantID,
				FullName:     legalName + " " + role,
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
				UserID:   u.ID,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (e *catalogTestEnv) login(email, password string) *http.Cookie {
	e.t.Helper()
	rec := e.do(http.MethodPost, "/auth/login", nil, map[string]string{
		"email":    email,
		"password": password,
	})
	if rec.Code != http.StatusOK {
		e.t.Fatalf("login %s = %d: %s", email, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			return c
		}
	}
	e.t.Fatalf("login %s did not set session cookie", email)
	return nil
}

func (e *catalogTestEnv) do(method, path string, cookie *http.Cookie, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if raw, ok := body.(string); ok {
			buf.WriteString(raw)
		} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
			e.t.Fatalf("encode request: %v", err)
		}
	}
	req := httptest.NewRequestWithContext(e.ctx, method, "https://kipu.test"+path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
		t.Fatalf("decode JSON (%d): %v (body=%s)", rec.Code, err, rec.Body.String())
	}
	return v
}

func TestCatalogCRUDLookupSearchAndIsolation(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)
	ownerA := cookiesA[auth.RoleOwner]

	// Create category.
	rec := env.do(http.MethodPost, "/categories", ownerA, map[string]any{"name": "  Painkillers  "})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /categories = %d: %s", rec.Code, rec.Body.String())
	}
	catA := decodeJSON[CategoryBody](t, rec)
	if catA.Name != "Painkillers" {
		t.Fatalf("category name = %q, want Painkillers", catA.Name)
	}

	// Duplicate category name returns 409.
	rec = env.do(http.MethodPost, "/categories", ownerA, map[string]any{"name": "Painkillers"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate category = %d, want 409", rec.Code)
	}

	// Create product under category A.
	rec = env.do(http.MethodPost, "/products", ownerA, map[string]any{
		"category_id": catA.ID,
		"name":        "Acetaminophen 50% _Special_",
		"base_unit":   "unit",
		"min_stock":   "20.5",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /products = %d: %s", rec.Code, rec.Body.String())
	}
	prodA := decodeJSON[ProductBody](t, rec)
	if prodA.MinStock != "20.500" || !prodA.IsActive {
		t.Fatalf("product = %+v, want min_stock=20.500 is_active=true", prodA)
	}

	// Multiple fractional presentations, including a Code128 barcode with '/' and NULL barcodes.
	presentationsToCreate := []map[string]any{
		{
			"name":               "Box x100",
			"conversion_factor":  "100",
			"barcode":            " 770/BOX/100 ",
			"sale_price_cents":   1200000,
			"price_includes_tax": true,
			"tax_type":           "iva_19",
			"tax_rate":           "19",
		},
		{
			"name":               "Blister x10",
			"conversion_factor":  "10",
			"barcode":            "7700000000010",
			"sale_price_cents":   150000,
			"price_includes_tax": false,
			"tax_type":           "iva_5",
			"tax_rate":           "5.00",
		},
		{
			"name":              "Tablet x1",
			"conversion_factor": "1",
			"barcode":           "",
			"sale_price_cents":  20000,
			"tax_type":          "excluido",
			"tax_rate":          "0",
		},
		{
			"name":              "Half tablet",
			"conversion_factor": "0.5",
			"sale_price_cents":  10000,
			"tax_type":          "inc",
			"tax_rate":          "8.00",
		},
	}

	var createdPres []PresentationBody
	for _, payload := range presentationsToCreate {
		rec = env.do(http.MethodPost, "/products/"+prodA.ID.String()+"/presentations", ownerA, payload)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST presentation %v = %d: %s", payload["name"], rec.Code, rec.Body.String())
		}
		createdPres = append(createdPres, decodeJSON[PresentationBody](t, rec))
	}
	boxPres := createdPres[0]
	blisterPres := createdPres[1]
	tabletPres := createdPres[2]

	if boxPres.Barcode == nil || *boxPres.Barcode != "770/BOX/100" {
		t.Fatalf("box barcode = %v, want 770/BOX/100", boxPres.Barcode)
	}
	if boxPres.ConversionFactor != "100.000" || boxPres.TaxRate != "19.00" {
		t.Fatalf("box formatting = %+v", boxPres)
	}
	if blisterPres.PriceIncludesTax {
		t.Fatalf("blister price_includes_tax = true, want false")
	}
	if tabletPres.Barcode != nil || !tabletPres.PriceIncludesTax {
		t.Fatalf("tablet defaults = %+v, want barcode=nil price_includes_tax=true", tabletPres)
	}

	// Duplicate barcode in same tenant -> 409 with body.barcode location.
	rec = env.do(http.MethodPost, "/products/"+prodA.ID.String()+"/presentations", ownerA, map[string]any{
		"name":              "Duplicate barcode pres",
		"conversion_factor": "1",
		"barcode":           "770/BOX/100",
		"sale_price_cents":  10000,
		"tax_type":          "exento",
		"tax_rate":          "0",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate barcode = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	conflictErr := decodeJSON[struct {
		Errors []struct {
			Location string `json:"location"`
		} `json:"errors"`
	}](t, rec)
	if len(conflictErr.Errors) == 0 || conflictErr.Errors[0].Location != "body.barcode" {
		t.Fatalf("duplicate barcode error detail = %+v, want body.barcode", conflictErr)
	}

	// Re-saving a presentation with its own barcode succeeds (200).
	rec = env.do(http.MethodPut, "/presentations/"+boxPres.ID.String(), ownerA, map[string]any{
		"name":               "Box x100",
		"conversion_factor":  "100",
		"barcode":            "770/BOX/100",
		"sale_price_cents":   1250000,
		"price_includes_tax": true,
		"tax_type":           "iva_19",
		"tax_rate":           "19.00",
		"is_active":          true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT presentation own barcode = %d: %s", rec.Code, rec.Body.String())
	}

	// Barcode lookup resolves exact presentation and product (including '/' in barcode).
	rec = env.do(http.MethodGet, "/catalog/barcode?code="+url.QueryEscape("770/BOX/100"), cookiesA[auth.RoleCashier], nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /catalog/barcode = %d: %s", rec.Code, rec.Body.String())
	}
	lookup := decodeJSON[LookupResultBody](t, rec)
	if lookup.PresentationID != boxPres.ID || lookup.ProductID != prodA.ID || !lookup.Sellable || lookup.SalePriceCents != 1250000 {
		t.Fatalf("barcode lookup = %+v", lookup)
	}

	// Unknown barcode returns 404.
	rec = env.do(http.MethodGet, "/catalog/barcode?code=9999999999", ownerA, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown barcode = %d, want 404", rec.Code)
	}

	// Product detail includes all 4 presentations.
	rec = env.do(http.MethodGet, "/products/"+prodA.ID.String(), ownerA, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /products/{id} = %d: %s", rec.Code, rec.Body.String())
	}
	detail := decodeJSON[ProductDetailBody](t, rec)
	if len(detail.Presentations) != 4 {
		t.Fatalf("product detail presentations = %d, want 4", len(detail.Presentations))
	}

	// Search by literal '%' and '_' (escaped ILIKE) and by exact barcode on /products.
	rec = env.do(http.MethodGet, "/products?q="+url.QueryEscape("50% _Special_"), ownerA, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /products?q=escaped = %d: %s", rec.Code, rec.Body.String())
	}
	prodList := decodeJSON[struct {
		Items []ProductBody `json:"items"`
		Total int64         `json:"total"`
	}](t, rec)
	if prodList.Total != 1 || len(prodList.Items) != 1 || prodList.Items[0].ID != prodA.ID {
		t.Fatalf("escaped search = %+v, want 1 match", prodList)
	}

	rec = env.do(http.MethodGet, "/products?q="+url.QueryEscape("7700000000010"), ownerA, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /products?q=barcode = %d: %s", rec.Code, rec.Body.String())
	}
	prodList = decodeJSON[struct {
		Items []ProductBody `json:"items"`
		Total int64         `json:"total"`
	}](t, rec)
	if prodList.Total != 1 || prodList.Items[0].ID != prodA.ID {
		t.Fatalf("barcode filter on /products = %+v, want 1 match", prodList)
	}

	// Deactivate blister presentation: barcode lookup still returns 200 with sellable=false,
	// while /catalog/search excludes it.
	rec = env.do(http.MethodPut, "/presentations/"+blisterPres.ID.String(), ownerA, map[string]any{
		"name":               "Blister x10",
		"conversion_factor":  "10",
		"barcode":            "7700000000010",
		"sale_price_cents":   150000,
		"price_includes_tax": false,
		"tax_type":           "iva_5",
		"tax_rate":           "5.00",
		"is_active":          false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("deactivate presentation = %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.do(http.MethodGet, "/catalog/barcode?code=7700000000010", ownerA, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("lookup inactive presentation = %d, want 200", rec.Code)
	}
	inactiveLookup := decodeJSON[LookupResultBody](t, rec)
	if inactiveLookup.Sellable || inactiveLookup.PresentationIsActive || !inactiveLookup.ProductIsActive {
		t.Fatalf("inactive lookup = %+v, want sellable=false presentation_is_active=false product_is_active=true", inactiveLookup)
	}

	rec = env.do(http.MethodGet, "/catalog/search?q=Blister", ownerA, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search inactive presentation = %d", rec.Code)
	}
	searchRes := decodeJSON[struct {
		Items []LookupResultBody `json:"items"`
		Total int                `json:"total"`
	}](t, rec)
	if searchRes.Total != 0 {
		t.Fatalf("search returned inactive presentation: %+v", searchRes)
	}

	// Tenant B isolation: cannot read/update/delete Tenant A's records, cannot attach A's category,
	// and CAN reuse the exact same barcode independently.
	if rec = env.do(http.MethodGet, "/categories/"+catA.ID.String(), cookieB, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET category = %d, want 404", rec.Code)
	}
	if rec = env.do(http.MethodGet, "/products/"+prodA.ID.String(), cookieB, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET product = %d, want 404", rec.Code)
	}
	if rec = env.do(http.MethodGet, "/products/"+prodA.ID.String()+"/presentations", cookieB, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET presentations = %d, want 404", rec.Code)
	}
	if rec = env.do(http.MethodDelete, "/presentations/"+boxPres.ID.String(), cookieB, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant DELETE presentation = %d, want 404", rec.Code)
	}

	// Tenant B creating product with Tenant A's category -> 422.
	rec = env.do(http.MethodPost, "/products", cookieB, map[string]any{
		"category_id": catA.ID,
		"name":        "Cross-tenant product",
		"base_unit":   "unit",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cross-tenant category_id = %d, want 422", rec.Code)
	}

	// Tenant B creates its own product with the same barcode as Tenant A -> 201, isolated lookup.
	rec = env.do(http.MethodPost, "/products", cookieB, map[string]any{
		"name":      "Tenant B Item",
		"base_unit": "unit",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("Tenant B POST /products = %d: %s", rec.Code, rec.Body.String())
	}
	prodB := decodeJSON[ProductBody](t, rec)

	rec = env.do(http.MethodPost, "/products/"+prodB.ID.String()+"/presentations", cookieB, map[string]any{
		"name":              "Unit",
		"conversion_factor": "1",
		"barcode":           "770/BOX/100",
		"sale_price_cents":  50000,
		"tax_type":          "excluido",
		"tax_rate":          "0",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("Tenant B duplicate cross-tenant barcode = %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.do(http.MethodGet, "/catalog/barcode?code="+url.QueryEscape("770/BOX/100"), cookieB, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Tenant B lookup = %d", rec.Code)
	}
	lookupB := decodeJSON[LookupResultBody](t, rec)
	if lookupB.ProductID != prodB.ID {
		t.Fatalf("Tenant B lookup returned wrong product: %s, want %s", lookupB.ProductID, prodB.ID)
	}

	// Delete category uncategorizes product A; delete product A cascades presentations.
	if rec = env.do(http.MethodDelete, "/categories/"+catA.ID.String(), ownerA, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /categories = %d, want 204", rec.Code)
	}
	rec = env.do(http.MethodGet, "/products/"+prodA.ID.String(), ownerA, nil)
	prodAfterCatDelete := decodeJSON[ProductDetailBody](t, rec)
	if prodAfterCatDelete.CategoryID != nil {
		t.Fatalf("product category_id after category delete = %v, want nil", prodAfterCatDelete.CategoryID)
	}

	if rec = env.do(http.MethodDelete, "/products/"+prodA.ID.String(), ownerA, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /products = %d, want 204", rec.Code)
	}
	if rec = env.do(http.MethodGet, "/presentations/"+boxPres.ID.String(), ownerA, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("presentation after product delete = %d, want 404", rec.Code)
	}
}

func TestCatalogValidationAndRoleMatrix(t *testing.T) {
	env, cookiesA, _ := setupCatalogTest(t)
	owner := cookiesA[auth.RoleOwner]

	// Seed one product for validation & role checks.
	rec := env.do(http.MethodPost, "/products", owner, map[string]any{
		"name":      "Validation Product",
		"base_unit": "kg",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed product = %d: %s", rec.Code, rec.Body.String())
	}
	prod := decodeJSON[ProductBody](t, rec)

	// Invalid payloads return 422 (tax mismatch, zero factor, bad decimals, float JSON, whitespace barcode).
	invalidPresentations := []struct {
		name string
		body any
	}{
		{name: "iva_19 wrong rate", body: map[string]any{"name": "A", "conversion_factor": "1", "sale_price_cents": 100, "tax_type": "iva_19", "tax_rate": "5"}},
		{name: "inc zero rate", body: map[string]any{"name": "A", "conversion_factor": "1", "sale_price_cents": 100, "tax_type": "inc", "tax_rate": "0"}},
		{name: "zero conversion_factor", body: map[string]any{"name": "A", "conversion_factor": "0", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"}},
		{name: "too many decimals", body: map[string]any{"name": "A", "conversion_factor": "1.0001", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"}},
		{name: "whitespace barcode", body: map[string]any{"name": "A", "conversion_factor": "1", "barcode": "   ", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"}},
		{name: "float JSON number", body: `{"name":"A","conversion_factor":0.5,"sale_price_cents":100,"tax_type":"excluido","tax_rate":"0"}`},
	}
	for _, tc := range invalidPresentations {
		rec = env.do(http.MethodPost, "/products/"+prod.ID.String()+"/presentations", owner, tc.body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status = %d, want 422 (body=%s)", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Role matrix: all 4 roles can read; only owner and admin can write; anonymous gets 401.
	for _, path := range []string{"/categories", "/products", "/catalog/search?q=Validation"} {
		if rec = env.do(http.MethodGet, path, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("anon GET %s = %d, want 401", path, rec.Code)
		}
		for role, cookie := range cookiesA {
			if rec = env.do(http.MethodGet, path, cookie, nil); rec.Code != http.StatusOK {
				t.Errorf("role=%s GET %s = %d, want 200", role, path, rec.Code)
			}
		}
	}

	for _, role := range []string{auth.RoleCashier, auth.RoleWarehouse} {
		cookie := cookiesA[role]
		if rec = env.do(http.MethodPost, "/categories", cookie, map[string]any{"name": "Blocked " + role}); rec.Code != http.StatusForbidden {
			t.Errorf("role=%s POST /categories = %d, want 403", role, rec.Code)
		}
		if rec = env.do(http.MethodPost, "/products", cookie, map[string]any{"name": "Blocked", "base_unit": "unit"}); rec.Code != http.StatusForbidden {
			t.Errorf("role=%s POST /products = %d, want 403", role, rec.Code)
		}
		if rec = env.do(http.MethodDelete, "/products/"+prod.ID.String(), cookie, nil); rec.Code != http.StatusForbidden {
			t.Errorf("role=%s DELETE /products = %d, want 403", role, rec.Code)
		}
	}

	// Admin can create a category (201).
	if rec = env.do(http.MethodPost, "/categories", cookiesA[auth.RoleAdmin], map[string]any{"name": "Admin Category"}); rec.Code != http.StatusCreated {
		t.Errorf("admin POST /categories = %d, want 201: %s", rec.Code, rec.Body.String())
	}
}

func TestCatalogSearchOrderingUpdatesFiltersAndFullRoleMatrix(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)
	owner := cookiesA[auth.RoleOwner]

	cat := decodeJSON[CategoryBody](t, env.do(http.MethodPost, "/categories", owner, map[string]any{"name": "Cat One"}))
	// PUT /categories/{id}
	rec := env.do(http.MethodPut, "/categories/"+cat.ID.String(), owner, map[string]any{"name": "Cat Renamed"})
	if rec.Code != http.StatusOK || decodeJSON[CategoryBody](t, rec).Name != "Cat Renamed" {
		t.Fatalf("PUT /categories = %d", rec.Code)
	}

	// Regression test for POS search ordering:
	// Barcode-less "Alpha Item" must sort BEFORE barcoded "Beta Item" on name search,
	// while exact barcode search puts "Beta Item" first.
	prodAlpha := decodeJSON[ProductBody](t, env.do(http.MethodPost, "/products", owner, map[string]any{
		"category_id": cat.ID, "name": "Alpha Item", "base_unit": "unit", "min_stock": "1",
	}))
	prodBeta := decodeJSON[ProductBody](t, env.do(http.MethodPost, "/products", owner, map[string]any{
		"name": "Beta Item", "base_unit": "unit", "min_stock": "2",
	}))
	presAlpha := decodeJSON[PresentationBody](t, env.do(http.MethodPost, "/products/"+prodAlpha.ID.String()+"/presentations", owner, map[string]any{
		"name": "Loose", "conversion_factor": "1", "sale_price_cents": 1000, "tax_type": "excluido", "tax_rate": "0",
	}))
	presBeta := decodeJSON[PresentationBody](t, env.do(http.MethodPost, "/products/"+prodBeta.ID.String()+"/presentations", owner, map[string]any{
		"name": "Barcoded", "conversion_factor": "1", "barcode": "770ORDER999", "sale_price_cents": 2000, "tax_type": "excluido", "tax_rate": "0",
	}))

	// Name search: Alpha (no barcode) must come before Beta (has barcode).
	rec = env.do(http.MethodGet, "/catalog/search?q=Item", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /catalog/search = %d: %s", rec.Code, rec.Body.String())
	}
	searchRes := decodeJSON[struct {
		Items []LookupResultBody `json:"items"`
		Total int                `json:"total"`
	}](t, rec)
	if len(searchRes.Items) != 2 || searchRes.Items[0].PresentationID != presAlpha.ID || searchRes.Items[1].PresentationID != presBeta.ID {
		t.Fatalf("search order = %+v, want [Alpha, Beta]", searchRes.Items)
	}

	// Exact barcode search resolves Beta.
	rec = env.do(http.MethodGet, "/catalog/search?q=770ORDER999", owner, nil)
	searchRes = decodeJSON[struct {
		Items []LookupResultBody `json:"items"`
		Total int                `json:"total"`
	}](t, rec)
	if len(searchRes.Items) != 1 || searchRes.Items[0].PresentationID != presBeta.ID {
		t.Fatalf("barcode search = %+v, want [Beta]", searchRes.Items)
	}

	// Cross-tenant search returns empty; cross-tenant writes return 404.
	rec = env.do(http.MethodGet, "/catalog/search?q=Item", cookieB, nil)
	if decodeJSON[struct {
		Total int `json:"total"`
	}](t, rec).Total != 0 {
		t.Fatalf("cross-tenant search leaked results")
	}
	if rec = env.do(http.MethodPut, "/categories/"+cat.ID.String(), cookieB, map[string]any{"name": "Hijack"}); rec.Code != http.StatusNotFound {
		t.Errorf("cross-tenant PUT category = %d, want 404", rec.Code)
	}
	if rec = env.do(http.MethodPost, "/products/"+prodAlpha.ID.String()+"/presentations", cookieB, map[string]any{
		"name": "Hijack", "conversion_factor": "1", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0",
	}); rec.Code != http.StatusNotFound {
		t.Errorf("cross-tenant POST presentation = %d, want 404", rec.Code)
	}

	// PUT /products/{id}: full replace sets category_id=null, allow_negative_stock=null, is_active=false.
	rec = env.do(http.MethodPut, "/products/"+prodAlpha.ID.String(), owner, map[string]any{
		"category_id": nil, "name": "Alpha Item", "base_unit": "unit", "min_stock": "3.000",
		"allow_negative_stock": nil, "is_active": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /products = %d: %s", rec.Code, rec.Body.String())
	}
	updatedAlpha := decodeJSON[ProductBody](t, rec)
	if updatedAlpha.CategoryID != nil || updatedAlpha.AllowNegativeStock != nil || updatedAlpha.IsActive {
		t.Fatalf("updated product = %+v", updatedAlpha)
	}

	// Inactive product with active presentation is excluded from /catalog/search.
	rec = env.do(http.MethodGet, "/catalog/search?q=Alpha", owner, nil)
	if decodeJSON[struct {
		Total int `json:"total"`
	}](t, rec).Total != 0 {
		t.Fatalf("inactive product appeared in /catalog/search")
	}

	// Pagination & filters on GET /products.
	rec = env.do(http.MethodGet, "/products?limit=1&offset=0", owner, nil)
	page := decodeJSON[struct {
		Items []ProductBody `json:"items"`
		Total int64         `json:"total"`
	}](t, rec)
	if page.Total != 2 || len(page.Items) != 1 {
		t.Fatalf("paginated products = total:%d len:%d, want total:2 len:1", page.Total, len(page.Items))
	}
	rec = env.do(http.MethodGet, "/products?is_active=false", owner, nil)
	page = decodeJSON[struct {
		Items []ProductBody `json:"items"`
		Total int64         `json:"total"`
	}](t, rec)
	if page.Total != 1 || page.Items[0].ID != prodAlpha.ID {
		t.Fatalf("is_active=false filter = %+v, want [Alpha]", page)
	}
	if rec = env.do(http.MethodGet, "/products?is_active=1", owner, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("is_active=1 = %d, want 422", rec.Code)
	}
	if rec = env.do(http.MethodGet, "/products?category_id=not-a-uuid", owner, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid category_id = %d, want 422", rec.Code)
	}
	// NUL byte rejected with 422 (never 500).
	if rec = env.do(http.MethodPost, "/categories", owner, map[string]any{"name": "bad\x00cat"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("NUL category name = %d, want 422", rec.Code)
	}

	// Full role matrix over all 9 write operations: cashier and warehouse get 403.
	writeCalls := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/categories", map[string]any{"name": "X"}},
		{http.MethodPut, "/categories/" + cat.ID.String(), map[string]any{"name": "X"}},
		{http.MethodDelete, "/categories/" + cat.ID.String(), nil},
		{http.MethodPost, "/products", map[string]any{"name": "X", "base_unit": "unit"}},
		{http.MethodPut, "/products/" + prodBeta.ID.String(), map[string]any{"category_id": nil, "name": "X", "base_unit": "unit", "min_stock": "0", "allow_negative_stock": nil, "is_active": true}},
		{http.MethodDelete, "/products/" + prodBeta.ID.String(), nil},
		{http.MethodPost, "/products/" + prodBeta.ID.String() + "/presentations", map[string]any{"name": "X", "conversion_factor": "1", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"}},
		{http.MethodPut, "/presentations/" + presBeta.ID.String(), map[string]any{"name": "X", "conversion_factor": "1", "barcode": nil, "sale_price_cents": 100, "price_includes_tax": true, "tax_type": "excluido", "tax_rate": "0", "is_active": true}},
		{http.MethodDelete, "/presentations/" + presBeta.ID.String(), nil},
	}
	for _, role := range []string{auth.RoleCashier, auth.RoleWarehouse} {
		for _, call := range writeCalls {
			if rec = env.do(call.method, call.path, cookiesA[role], call.body); rec.Code != http.StatusForbidden {
				t.Errorf("role=%s %s %s = %d, want 403", role, call.method, call.path, rec.Code)
			}
		}
	}
}
