package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

type catalogTestEnv struct {
	t        *testing.T
	ctx      context.Context
	tx       pgx.Tx
	tenantA  uuid.UUID
	ownerAID uuid.UUID
	handler  http.Handler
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
	userIDsA := make(map[string]uuid.UUID, len(roles))
	if err := seedTenantUsers(ctx, tx, tenantA, "Tenant A SAS", hash, roles, emailsA, userIDsA); err != nil {
		t.Fatalf("seed tenant A: %v", err)
	}

	tenantB := uuid.New()
	emailsB := make(map[string]string, 1)
	userIDsB := make(map[string]uuid.UUID, 1)
	if err := seedTenantUsers(ctx, tx, tenantB, "Tenant B SAS", hash, []string{auth.RoleOwner}, emailsB, userIDsB); err != nil {
		t.Fatalf("seed tenant B: %v", err)
	}

	sm := auth.NewSessionManager(scs.New().Store, true)
	env := &catalogTestEnv{
		t:        t,
		ctx:      ctx,
		tx:       tx,
		tenantA:  tenantA,
		ownerAID: userIDsA[auth.RoleOwner],
		handler:  New(tx, sm),
	}

	cookiesA := make(map[string]*http.Cookie, len(roles))
	for _, role := range roles {
		cookiesA[role] = env.login(emailsA[role], password)
	}
	cookieB := env.login(emailsB[auth.RoleOwner], password)

	return env, cookiesA, cookieB
}

func seedTenantUsers(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, tenantName, hash string, roles []string, emails map[string]string, userIDs map[string]uuid.UUID) error {
	return database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		q := store.New(sub)
		if _, err := q.CreateTenant(ctx, tenantID); err != nil {
			return err
		}
		if _, err := q.CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
			TenantID:            tenantID,
			ValidFrom:           pgtype.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true},
			DocumentType:        "nit",
			DocumentNumber:      "890903938",
			LegalName:           tenantName,
			TaxRegime:           "no_responsable",
			RutResponsibilities: []string{},
			InvoicingObligation: "unknown",
			IssuanceMode:        "internal",
		}); err != nil {
			return err
		}
		for _, role := range roles {
			u, err := q.CreateUser(ctx, store.CreateUserParams{
				TenantID:     tenantID,
				FullName:     tenantName + " " + role,
				Role:         role,
				PasswordHash: hash,
			})
			if err != nil {
				return err
			}
			userIDs[role] = u.ID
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

func TestCatalogBatchPresentationsAtomicCreateCountsSearchAndBaseUnitLock(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)
	owner := cookiesA[auth.RoleOwner]

	// 1. Category product_count starts at 0 and counts active + inactive products.
	cat := decodeJSON[CategoryBody](t, env.do(http.MethodPost, "/categories", owner, map[string]any{"name": "Droguería"}))
	if cat.ProductCount != 0 {
		t.Fatalf("new category product_count = %d, want 0", cat.ProductCount)
	}
	emptyCat := decodeJSON[CategoryBody](t, env.do(http.MethodPost, "/categories", owner, map[string]any{"name": "Vacía"}))

	// 2. Atomic POST /products with initial presentations (defaults price_includes_tax=true when omitted).
	rec := env.do(http.MethodPost, "/products", owner, map[string]any{
		"category_id": cat.ID,
		"name":        "Acetaminofén 500 mg",
		"base_unit":   "unit",
		"min_stock":   "10",
		"presentations": []map[string]any{
			{
				"name":              "Tableta ×1",
				"conversion_factor": "1",
				"sale_price_cents":  20000,
				"tax_type":          "excluido",
				"tax_rate":          "0",
			},
			{
				"name":               "Caja ×100",
				"conversion_factor":  "100",
				"barcode":            "770ATOMIC001",
				"sale_price_cents":   1250000,
				"price_includes_tax": false,
				"tax_type":           "excluido",
				"tax_rate":           "0",
			},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("atomic POST /products = %d: %s", rec.Code, rec.Body.String())
	}
	acet := decodeJSON[ProductDetailBody](t, rec)
	if len(acet.Presentations) != 2 {
		t.Fatalf("atomic presentations len = %d, want 2", len(acet.Presentations))
	}
	// Ordered by conversion_factor DESC: Caja x100 first, Tableta x1 second.
	if acet.Presentations[0].Name != "Caja ×100" || acet.Presentations[0].PriceIncludesTax {
		t.Errorf("first presentation = %+v, want Caja ×100 price_includes_tax=false", acet.Presentations[0])
	}
	if acet.Presentations[1].Name != "Tableta ×1" || !acet.Presentations[1].PriceIncludesTax {
		t.Errorf("second presentation = %+v, want Tableta ×1 price_includes_tax=true", acet.Presentations[1])
	}

	// Deactivate Tableta x1 to verify GET /products still returns inactive presentations.
	rec = env.do(http.MethodPut, "/presentations/"+acet.Presentations[1].ID.String(), owner, map[string]any{
		"name":               "Tableta ×1",
		"conversion_factor":  "1",
		"barcode":            nil,
		"sale_price_cents":   20000,
		"price_includes_tax": true,
		"tax_type":           "excluido",
		"tax_rate":           "0",
		"is_active":          false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("deactivate presentation = %d: %s", rec.Code, rec.Body.String())
	}

	// Product without presentations returns empty slice [] (never null), and is inactive to test category product_count.
	noPres := decodeJSON[ProductDetailBody](t, env.do(http.MethodPost, "/products", owner, map[string]any{
		"category_id": cat.ID,
		"name":        "Arroz Diana Premium",
		"base_unit":   "kg",
	}))
	if noPres.Presentations == nil || len(noPres.Presentations) != 0 {
		t.Fatalf("product without presentations = %#v, want empty non-nil slice", noPres.Presentations)
	}
	rec = env.do(http.MethodPut, "/products/"+noPres.ID.String(), owner, map[string]any{
		"category_id":          cat.ID,
		"name":                 "Arroz Diana Premium",
		"base_unit":            "unit", // allowed because no presentations or stock exist!
		"min_stock":            "0",
		"allow_negative_stock": nil,
		"is_active":            false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT base_unit on product without dependencies = %d: %s", rec.Code, rec.Body.String())
	}

	// Tenant B creates a product to make sure Tenant A counts and batch lists stay isolated.
	catB := decodeJSON[CategoryBody](t, env.do(http.MethodPost, "/categories", cookieB, map[string]any{"name": "Droguería"}))
	if rec = env.do(http.MethodPost, "/products", cookieB, map[string]any{
		"category_id": catB.ID,
		"name":        "Acetaminofén Tenant B",
		"base_unit":   "unit",
		"presentations": []map[string]any{
			{"name": "Caja", "conversion_factor": "1", "barcode": "770ATOMIC001", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"},
		},
	}); rec.Code != http.StatusCreated {
		t.Fatalf("tenant B create = %d: %s", rec.Code, rec.Body.String())
	}

	// Verify category product_count on GET list, GET one, and PUT rename (counts both active + inactive).
	catsList := decodeJSON[struct {
		Items []CategoryBody `json:"items"`
	}](t, env.do(http.MethodGet, "/categories", owner, nil))
	counts := map[uuid.UUID]int64{}
	for _, c := range catsList.Items {
		counts[c.ID] = c.ProductCount
	}
	if counts[cat.ID] != 2 || counts[emptyCat.ID] != 0 {
		t.Fatalf("category counts = %+v, want {cat:2, emptyCat:0}", counts)
	}
	gotCat := decodeJSON[CategoryBody](t, env.do(http.MethodGet, "/categories/"+cat.ID.String(), owner, nil))
	if gotCat.ProductCount != 2 {
		t.Errorf("GET /categories/{id} product_count = %d, want 2", gotCat.ProductCount)
	}
	renamedCat := decodeJSON[CategoryBody](t, env.do(http.MethodPut, "/categories/"+cat.ID.String(), owner, map[string]any{"name": "Salud y Droguería"}))
	if renamedCat.ProductCount != 2 {
		t.Errorf("PUT /categories/{id} product_count = %d, want 2", renamedCat.ProductCount)
	}

	// 3. Atomic rollback tests: validation failure, in-payload duplicates, and DB 409 barcode conflict leave zero orphan rows.
	expectErrorLocation := func(rec *httptest.ResponseRecorder, wantCode int, wantLoc string) {
		t.Helper()
		if rec.Code != wantCode {
			t.Fatalf("status = %d, want %d: %s", rec.Code, wantCode, rec.Body.String())
		}
		var errBody struct {
			Errors []struct {
				Location string `json:"location"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if len(errBody.Errors) == 0 || errBody.Errors[0].Location != wantLoc {
			t.Errorf("error locations = %+v, want %q", errBody.Errors, wantLoc)
		}
	}

	// Invalid tax_rate on presentation[1] -> 422 at body.presentations[1].tax_rate.
	rec = env.do(http.MethodPost, "/products", owner, map[string]any{
		"name":      "Orphan Invalid Tax",
		"base_unit": "unit",
		"presentations": []map[string]any{
			{"name": "P0", "conversion_factor": "1", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"},
			{"name": "P1", "conversion_factor": "2", "sale_price_cents": 200, "tax_type": "iva_19", "tax_rate": "5"},
		},
	})
	expectErrorLocation(rec, http.StatusUnprocessableEntity, "body.presentations[1].tax_rate")

	// Duplicate barcode inside payload -> 422 at body.presentations[1].barcode.
	rec = env.do(http.MethodPost, "/products", owner, map[string]any{
		"name":      "Orphan Dup Barcode Payload",
		"base_unit": "unit",
		"presentations": []map[string]any{
			{"name": "P0", "conversion_factor": "1", "barcode": "770DUPINTRA", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"},
			{"name": "P1", "conversion_factor": "2", "barcode": " 770DUPINTRA ", "sale_price_cents": 200, "tax_type": "excluido", "tax_rate": "0"},
		},
	})
	expectErrorLocation(rec, http.StatusUnprocessableEntity, "body.presentations[1].barcode")

	// Duplicate presentation name inside payload -> 422 at body.presentations[1].name.
	rec = env.do(http.MethodPost, "/products", owner, map[string]any{
		"name":      "Orphan Dup Name Payload",
		"base_unit": "unit",
		"presentations": []map[string]any{
			{"name": "Caja", "conversion_factor": "1", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"},
			{"name": " Caja ", "conversion_factor": "2", "sale_price_cents": 200, "tax_type": "excluido", "tax_rate": "0"},
		},
	})
	expectErrorLocation(rec, http.StatusUnprocessableEntity, "body.presentations[1].name")

	// DB 409 conflict on existing barcode -> 409 at body.presentations[0].barcode and no orphan product created.
	rec = env.do(http.MethodPost, "/products", owner, map[string]any{
		"name":      "Orphan DB Conflict",
		"base_unit": "unit",
		"presentations": []map[string]any{
			{"name": "Caja", "conversion_factor": "1", "barcode": "770ATOMIC001", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"},
		},
	})
	expectErrorLocation(rec, http.StatusConflict, "body.presentations[0].barcode")

	// 4. GET /products batch returns embedded presentations (ordered, including inactive, [] when empty) and zero orphans.
	listResp := decodeJSON[struct {
		Items []ProductDetailBody `json:"items"`
		Total int64               `json:"total"`
	}](t, env.do(http.MethodGet, "/products", owner, nil))
	if listResp.Total != 2 || len(listResp.Items) != 2 {
		t.Fatalf("GET /products total=%d len=%d, want 2 (no orphans)", listResp.Total, len(listResp.Items))
	}
	if listResp.Items[0].ID != acet.ID || len(listResp.Items[0].Presentations) != 2 || listResp.Items[0].Presentations[1].IsActive {
		t.Errorf("batch presentations for Acetaminofén = %+v, want 2 with second inactive", listResp.Items[0].Presentations)
	}
	if listResp.Items[1].ID != noPres.ID || listResp.Items[1].Presentations == nil || len(listResp.Items[1].Presentations) != 0 {
		t.Errorf("batch presentations for Arroz = %#v, want non-nil empty slice", listResp.Items[1].Presentations)
	}

	// 5. Forgiving search: accent-insensitive (incl. NFD combining mark) + any word order + cross-field POS search.
	for _, query := range []string{"acetaminofen", "ACETAMINOFÉN", "Acetaminofe\u0301n", "500 acetaminofen"} {
		res := decodeJSON[struct {
			Items []ProductDetailBody `json:"items"`
			Total int64               `json:"total"`
		}](t, env.do(http.MethodGet, "/products?q="+url.QueryEscape(query), owner, nil))
		if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != acet.ID {
			t.Errorf("GET /products?q=%q = total:%d len:%d, want [Acetaminofén]", query, res.Total, len(res.Items))
		}
	}
	resOrder := decodeJSON[struct {
		Items []ProductDetailBody `json:"items"`
		Total int64               `json:"total"`
	}](t, env.do(http.MethodGet, "/products?q="+url.QueryEscape("diana arroz"), owner, nil))
	if resOrder.Total != 1 || len(resOrder.Items) != 1 || resOrder.Items[0].ID != noPres.ID {
		t.Errorf("word-order GET /products?q='diana arroz' = %+v, want [Arroz Diana Premium]", resOrder)
	}

	// POS /catalog/search spans product name + presentation name without accents.
	posSearch := decodeJSON[struct {
		Items []LookupResultBody `json:"items"`
		Total int                `json:"total"`
	}](t, env.do(http.MethodGet, "/catalog/search?q="+url.QueryEscape("caja acetaminofen"), owner, nil))
	if posSearch.Total != 1 || posSearch.Items[0].PresentationID != acet.Presentations[0].ID {
		t.Errorf("POS search 'caja acetaminofen' = %+v, want [Caja ×100]", posSearch)
	}

	// Literal LIKE wildcard check (% must not match arbitrary names).
	wildRes := decodeJSON[struct {
		Total int64 `json:"total"`
	}](t, env.do(http.MethodGet, "/products?q="+url.QueryEscape("%"), owner, nil))
	if wildRes.Total != 0 {
		t.Errorf("GET /products?q=%% matched %d rows, want 0", wildRes.Total)
	}

	// 6. base_unit protection: locked while presentations exist, allowed when unchanged, 404 across tenants, locked by inventory movements.
	rec = env.do(http.MethodPut, "/products/"+acet.ID.String(), owner, map[string]any{
		"category_id": cat.ID, "name": "Acetaminofén 500 mg", "base_unit": "kg",
		"min_stock": "10", "allow_negative_stock": nil, "is_active": true,
	})
	expectErrorLocation(rec, http.StatusConflict, "body.base_unit")

	// Same base_unit stays allowed even with presentations.
	if rec = env.do(http.MethodPut, "/products/"+acet.ID.String(), owner, map[string]any{
		"category_id": cat.ID, "name": "Acetaminofén 500 mg Forte", "base_unit": "unit",
		"min_stock": "10", "allow_negative_stock": nil, "is_active": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT keeping same base_unit = %d: %s", rec.Code, rec.Body.String())
	}

	// Cross-tenant PUT changing base_unit returns 404 (not 409).
	if rec = env.do(http.MethodPut, "/products/"+acet.ID.String(), cookieB, map[string]any{
		"category_id": nil, "name": "Hijack", "base_unit": "kg",
		"min_stock": "0", "allow_negative_stock": nil, "is_active": true,
	}); rec.Code != http.StatusNotFound {
		t.Errorf("cross-tenant PUT base_unit = %d, want 404", rec.Code)
	}

	// Inventory movement locks base_unit even when the product has zero presentations.
	err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(sub pgx.Tx) error {
		q := store.New(sub)
		loc, err := q.CreateLocation(env.ctx, store.CreateLocationParams{
			TenantID: env.tenantA,
			Name:     "Bodega Test",
		})
		if err != nil {
			return err
		}
		var qty, cost pgtype.Numeric
		if err := qty.Scan("5.000"); err != nil {
			return err
		}
		if err := cost.Scan("1000.000000"); err != nil {
			return err
		}
		sourceType := "catalog_import"
		_, err = q.CreateMovement(env.ctx, store.CreateMovementParams{
			TenantID:      env.tenantA,
			LocationID:    loc.ID,
			ProductID:     noPres.ID,
			MovementType:  "initial_stock",
			QuantityDelta: qty,
			UnitCost:      cost,
			CreatedBy:     env.ownerAID,
			SourceType:    &sourceType,
			BalanceAfter:  qty,
			AvgCostBefore: cost,
			AvgCostAfter:  cost,
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed inventory movement: %v", err)
	}
	rec = env.do(http.MethodPut, "/products/"+noPres.ID.String(), owner, map[string]any{
		"category_id": cat.ID, "name": "Arroz Diana Premium", "base_unit": "kg",
		"min_stock": "0", "allow_negative_stock": nil, "is_active": false,
	})
	expectErrorLocation(rec, http.StatusConflict, "body.base_unit")

	// Confirm raw JSON for product without presentations serializes "presentations":[] (not null).
	rawList := env.do(http.MethodGet, "/products?q=diana", owner, nil)
	if !strings.Contains(rawList.Body.String(), `"presentations":[]`) {
		t.Errorf("expected non-null empty presentations array in JSON, got: %s", rawList.Body.String())
	}
}

func TestListProductsSort(t *testing.T) {
	env, cookiesA, _ := setupCatalogTest(t)
	owner := cookiesA[auth.RoleOwner]

	// Seed products in shuffled ID order with tied timestamps and duplicate names
	// to prove deterministic id tie-breaking across pages without relying on insertion order.
	idBanana := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	idArrozLow := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	idArrozHigh := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	idCherry := uuid.MustParse("00000000-0000-0000-0000-000000000004")
	idZebra := uuid.MustParse("00000000-0000-0000-0000-000000000005")

	type seeded struct {
		id        uuid.UUID
		name      string
		isActive  bool
		createdAt string
		updatedAt string
	}
	rows := []seeded{
		{id: idArrozHigh, name: "Arroz", isActive: true, createdAt: "2026-01-02T10:00:00Z", updatedAt: "2026-01-02T10:00:00Z"},
		{id: idCherry, name: "Cherry", isActive: true, createdAt: "2026-01-03T10:00:00Z", updatedAt: "2026-01-01T10:00:00Z"},
		{id: idBanana, name: "Banana", isActive: true, createdAt: "2026-01-01T10:00:00Z", updatedAt: "2026-01-03T10:00:00Z"},
		{id: idZebra, name: "Zebra", isActive: false, createdAt: "2026-01-04T10:00:00Z", updatedAt: "2026-01-04T10:00:00Z"},
		{id: idArrozLow, name: "Arroz", isActive: true, createdAt: "2026-01-02T10:00:00Z", updatedAt: "2026-01-02T10:00:00Z"},
	}

	err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(sub pgx.Tx) error {
		for _, r := range rows {
			if _, err := sub.Exec(env.ctx, `
				INSERT INTO products (tenant_id, id, name, base_unit, is_active, created_at, updated_at)
				VALUES ($1, $2, $3, 'unit', $4, $5::timestamptz, $6::timestamptz)
			`, env.tenantA, r.id, r.name, r.isActive, r.createdAt, r.updatedAt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed sorted products: %v", err)
	}

	fetchIDs := func(path string) []uuid.UUID {
		t.Helper()
		rec := env.do(http.MethodGet, path, owner, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
		resp := decodeJSON[struct {
			Items []ProductDetailBody `json:"items"`
			Total int64               `json:"total"`
		}](t, rec)
		ids := make([]uuid.UUID, 0, len(resp.Items))
		for _, item := range resp.Items {
			ids = append(ids, item.ID)
		}
		return ids
	}

	assertIDs := func(label string, got, want []uuid.UUID) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", label, got, want)
			}
		}
	}

	// Default (omitted) and explicit name_asc / name_desc, including duplicate-name id tie-break.
	assertIDs("default", fetchIDs("/products?is_active=true"), []uuid.UUID{idArrozLow, idArrozHigh, idBanana, idCherry})
	assertIDs("name_asc", fetchIDs("/products?is_active=true&sort=name_asc"), []uuid.UUID{idArrozLow, idArrozHigh, idBanana, idCherry})
	assertIDs("name_desc", fetchIDs("/products?is_active=true&sort=name_desc"), []uuid.UUID{idCherry, idBanana, idArrozHigh, idArrozLow})

	// Tied timestamps (idArrozLow vs idArrozHigh): DESC breaks ties by id DESC, ASC by id ASC.
	assertIDs("created_desc", fetchIDs("/products?is_active=true&sort=created_desc"), []uuid.UUID{idCherry, idArrozHigh, idArrozLow, idBanana})
	assertIDs("created_asc", fetchIDs("/products?is_active=true&sort=created_asc"), []uuid.UUID{idBanana, idArrozLow, idArrozHigh, idCherry})
	assertIDs("updated_desc", fetchIDs("/products?is_active=true&sort=updated_desc"), []uuid.UUID{idBanana, idArrozHigh, idArrozLow, idCherry})

	// Without is_active filter, Zebra (inactive, newest) appears first on created_desc.
	assertIDs("all created_desc", fetchIDs("/products?sort=created_desc"), []uuid.UUID{idZebra, idCherry, idArrozHigh, idArrozLow, idBanana})

	// Paginating 1 row at a time produces the exact same sequence for both name and timestamp tie-breaks.
	for _, tc := range []struct {
		sort string
		want []uuid.UUID
	}{
		{sort: "name_asc", want: []uuid.UUID{idArrozLow, idArrozHigh, idBanana, idCherry}},
		{sort: "name_desc", want: []uuid.UUID{idCherry, idBanana, idArrozHigh, idArrozLow}},
		{sort: "created_desc", want: []uuid.UUID{idCherry, idArrozHigh, idArrozLow, idBanana}},
	} {
		var paged []uuid.UUID
		for offset := range 4 {
			ids := fetchIDs("/products?is_active=true&sort=" + tc.sort + "&limit=1&offset=" + strconv.Itoa(offset))
			paged = append(paged, ids...)
		}
		assertIDs("paginated "+tc.sort, paged, tc.want)
	}

	// Presentation create, update (e.g. price edit), and delete bump parent product updated_at
	// so the product moves to the top under sort=updated_desc.
	// 1) Create presentation on Cherry (oldest updated_at: 2026-01-01) -> moves to top of updated_desc.
	rec := env.do(http.MethodPost, "/products/"+idCherry.String()+"/presentations", owner, map[string]any{
		"name":              "Unidad",
		"conversion_factor": "1",
		"sale_price_cents":  500000,
		"tax_type":          "exento",
		"tax_rate":          "0",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST presentation = %d: %s", rec.Code, rec.Body.String())
	}
	if got := fetchIDs("/products?is_active=true&sort=updated_desc"); got[0] != idCherry {
		t.Fatalf("after create presentation, updated_desc first = %v, want %v (Cherry)", got[0], idCherry)
	}

	// 2) Update presentation on ArrozLow (updated_at: 2026-01-02) -> create first on ArrozHigh?
	// Seed a presentation directly on ArrozLow (leaving ArrozLow.updated_at in 2026-01-02),
	// then update its price via PUT and verify ArrozLow rises above Banana (2026-01-03).
	var arrozPresID uuid.UUID
	if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(sub pgx.Tx) error {
		return sub.QueryRow(env.ctx, `
			INSERT INTO product_presentations (
				tenant_id, product_id, name, conversion_factor,
				sale_price_cents, price_includes_tax, tax_type, tax_rate
			) VALUES ($1, $2, 'Bolsa 500g', 1, 250000, true, 'exento', 0)
			RETURNING id
		`, env.tenantA, idArrozLow).Scan(&arrozPresID)
	}); err != nil {
		t.Fatalf("seed presentation on ArrozLow: %v", err)
	}
	rec = env.do(http.MethodPut, "/presentations/"+arrozPresID.String(), owner, map[string]any{
		"name":               "Bolsa 500g",
		"conversion_factor":  "1",
		"barcode":            nil,
		"sale_price_cents":   280000,
		"price_includes_tax": true,
		"tax_type":           "exento",
		"tax_rate":           "0",
		"is_active":          true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT presentation = %d: %s", rec.Code, rec.Body.String())
	}
	// Both Cherry and ArrozLow now have tx now() > Banana (2026-01-03), so Banana drops to #3.
	if got := fetchIDs("/products?is_active=true&sort=updated_desc"); got[0] != idCherry || got[1] != idArrozLow {
		t.Fatalf("after update presentation, updated_desc top 2 = %v, want [%v, %v]", got[:2], idCherry, idArrozLow)
	}

	// 3) Delete presentation on ArrozHigh (seeded directly so updated_at stays 2026-01-02) -> rises above Banana.
	var arrozHighPresID uuid.UUID
	if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(sub pgx.Tx) error {
		return sub.QueryRow(env.ctx, `
			INSERT INTO product_presentations (
				tenant_id, product_id, name, conversion_factor,
				sale_price_cents, price_includes_tax, tax_type, tax_rate
			) VALUES ($1, $2, 'Bolsa 1kg', 1, 480000, true, 'exento', 0)
			RETURNING id
		`, env.tenantA, idArrozHigh).Scan(&arrozHighPresID)
	}); err != nil {
		t.Fatalf("seed presentation on ArrozHigh: %v", err)
	}
	rec = env.do(http.MethodDelete, "/presentations/"+arrozHighPresID.String(), owner, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE presentation = %d: %s", rec.Code, rec.Body.String())
	}
	if got := fetchIDs("/products?is_active=true&sort=updated_desc"); got[0] != idCherry || got[1] != idArrozHigh || got[2] != idArrozLow {
		t.Fatalf("after delete presentation, updated_desc top 3 = %v, want [%v, %v, %v]", got[:3], idCherry, idArrozHigh, idArrozLow)
	}

	// Invalid sort value is rejected with 422.
	rec = env.do(http.MethodGet, "/products?sort=price_asc", owner, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("GET /products?sort=price_asc = %d, want 422: %s", rec.Code, rec.Body.String())
	}
}
