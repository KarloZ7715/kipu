package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func (e *catalogTestEnv) posCatalog(t *testing.T, cookie *http.Cookie, ifNoneMatch string, want int) (POSCatalogBody, *httptest.ResponseRecorder) {
	t.Helper()
	req := jsonRequest(t, http.MethodGet, "/pos/catalog", nil, cookie)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("GET /pos/catalog = %d, want %d; body=%s", rec.Code, want, rec.Body.String())
	}
	var body POSCatalogBody
	if want == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return body, rec
}

func posPresentation(name, factor string, cents int64) map[string]any {
	return map[string]any{
		"name": name, "conversion_factor": factor, "sale_price_cents": cents,
		"price_includes_tax": true, "tax_type": "excluido", "tax_rate": "0",
	}
}

func presentationNames(items []LookupResultBody) []string {
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.ProductName + "/" + it.PresentationName
	}
	return names
}

func TestPOSCatalog(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]

	_, rec := env.posCatalog(t, owner, "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("empty catalog = %s, want items []", rec.Body.String())
	}

	water := env.createProduct(t, owner, map[string]any{"name": "Agua", "presentations": []any{
		posPresentation("Paca", "6", 900_000), posPresentation("Botella", "1", 200_000), posPresentation("Vieja", "2", 1),
	}})
	bread := env.createProduct(t, owner, map[string]any{"name": "Pan", "presentations": []any{posPresentation("Unidad", "1", 50_000)}})
	gone := env.createProduct(t, owner, map[string]any{"name": "Retirado", "presentations": []any{posPresentation("Unidad", "1", 1)}})
	byName := func(name string) PresentationBody {
		t.Helper()
		i := slices.IndexFunc(water.Presentations, func(p PresentationBody) bool { return p.Name == name })
		return water.Presentations[i]
	}
	updatePresentation := func(p PresentationBody, cents int64, active bool) {
		t.Helper()
		env.cash(t, http.MethodPut, "/presentations/"+p.ID.String(), map[string]any{
			"name": p.Name, "conversion_factor": p.ConversionFactor, "barcode": nil, "sale_price_cents": cents,
			"price_includes_tax": true, "tax_type": "excluido", "tax_rate": "0", "is_active": active,
		}, owner, http.StatusOK, nil)
	}
	updateProduct := func(id uuid.UUID, name string, active bool) {
		t.Helper()
		env.cash(t, http.MethodPut, "/products/"+id.String(), map[string]any{
			"category_id": nil, "name": name, "base_unit": "unit", "min_stock": "0",
			"allow_negative_stock": nil, "is_active": active,
		}, owner, http.StatusOK, nil)
	}
	updatePresentation(byName("Vieja"), 1, false)
	updateProduct(gone.ID, "Retirado", false)

	want := []string{"Agua/Botella", "Agua/Paca", "Pan/Unidad"}
	var etag string
	for _, role := range []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier} {
		body, rec := env.posCatalog(t, cookies[role], "", http.StatusOK)
		if got := presentationNames(body.Items); !slices.Equal(got, want) || body.TaxRegime != "no_responsable" || body.GeneratedAt.IsZero() {
			t.Fatalf("%s catalog = %v %q, want %v", role, got, body.TaxRegime, want)
		}
		if rec.Header().Get("Cache-Control") != "private, no-cache" {
			t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
		}
		if etag != "" && etag != rec.Header().Get("ETag") {
			t.Errorf("ETag changed without a change: %q then %q", etag, rec.Header().Get("ETag"))
		}
		etag = rec.Header().Get("ETag")
		for _, leak := range []string{"cost", "supplier", "email"} {
			if strings.Contains(rec.Body.String(), leak) {
				t.Errorf("%s catalog mentions %q: %s", role, leak, rec.Body.String())
			}
		}
	}
	env.posCatalog(t, cookies[auth.RoleWarehouse], "", http.StatusForbidden)
	env.posCatalog(t, nil, "", http.StatusUnauthorized)

	other, _ := env.posCatalog(t, cookieB, "", http.StatusOK)
	if len(other.Items) != 0 {
		t.Errorf("tenant B sees %v", presentationNames(other.Items))
	}

	if !strings.HasPrefix(etag, `W/"`) {
		t.Errorf("ETag = %q, want a weak tag", etag)
	}
	for _, header := range []string{etag, strings.TrimPrefix(etag, "W/"), `"stale", ` + etag, "*"} {
		_, rec := env.posCatalog(t, owner, header, http.StatusNotModified)
		if rec.Body.Len() != 0 || rec.Header().Get("ETag") != etag || rec.Header().Get("Cache-Control") != "private, no-cache" {
			t.Errorf("304 for %q = body %q, headers %v", header, rec.Body.String(), rec.Header())
		}
	}

	changes := func(what string, change func()) {
		t.Helper()
		change()
		_, rec := env.posCatalog(t, owner, etag, http.StatusOK)
		if next := rec.Header().Get("ETag"); next == etag || next == "" {
			t.Errorf("ETag after %s = %q, want a new one", what, next)
		} else {
			etag = next
		}
	}
	changes("a price change", func() { updatePresentation(byName("Botella"), 250_000, true) })
	changes("a product rename", func() { updateProduct(bread.ID, "Pan integral", true) })
	changes("a fiscal correction", func() {
		history, _ := env.fiscal(t, http.MethodGet, nil, owner, http.StatusOK)
		p := history.Items[0]
		env.fiscalAt(t, http.MethodPost, "/"+p.ID.String()+"/corrections", map[string]any{
			"person_type": "legal", "legal_name": p.LegalName, "tax_regime": "responsable_iva",
			"is_simple_regime": p.IsSimpleRegime, "rut_responsibilities": p.RUTResponsibilities,
			"invoicing_obligation": p.InvoicingObligation, "issuance_mode": p.IssuanceMode,
		}, owner, http.StatusCreated)
	})
	if body, _ := env.posCatalog(t, owner, "", http.StatusOK); body.TaxRegime != "responsable_iva" {
		t.Errorf("tax_regime = %q, want responsable_iva", body.TaxRegime)
	}
}

type posAvailabilityResponse struct {
	LocationID uuid.UUID                 `json:"location_id"`
	Items      []POSAvailabilityItemBody `json:"items"`
}

func TestPOSAvailability(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	env.setLots(t, true)
	location := env.addLocation(t, "Main")
	_, register := env.openRegister(t, "CAJA-1", owner)
	session := register.OpenSession.ID

	lotted := env.createProduct(t, owner, map[string]any{
		"name": "Dolex", "allow_negative_stock": true,
		"presentations": []any{posPresentation("Unidad", "1", 100_000)},
	})
	env.adjust(t, lotted.ID, location, 40_000, 100*inventory.CostScale)
	today, yesterday, later := env.businessDay(t, 0), env.businessDay(t, -1), env.businessDay(t, 90)
	assign := func(code, day, qty string) map[string]any {
		return map[string]any{"location_id": location, "lot_code": code, "expires_on": day, "quantity": qty}
	}
	env.cash(t, http.MethodPut, "/products/"+lotted.ID.String()+"/lot-tracking", map[string]any{
		"requires_lot": true, "is_medicine": false,
		"assignments": []any{
			assign("B", later, "4"), assign("A", later, "3"), assign("TODAY", today, "2"),
			assign("OLD", yesterday, "5"), assign("EMPTY", today, "26"),
		},
	}, owner, http.StatusOK, nil)
	batch := make(map[string]uuid.UUID)
	for _, b := range env.batches(t, owner, lotted.ID).Batches {
		batch[*b.LotCode] = *b.BatchID
	}
	env.cash(t, http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(), "session_id": session,
		"items": []any{map[string]any{
			"presentation_id": lotted.Presentations[0].ID, "quantity": "26",
			"picks": []any{map[string]any{"batch_id": batch["EMPTY"], "quantity": "26"}},
		}},
		"payments": []any{map[string]any{"method": "nequi", "amount_cents": 2_600_000}},
	}, owner, http.StatusCreated, nil)

	plain := env.createProduct(t, owner, map[string]any{"name": "Pan", "presentations": []any{posPresentation("Unidad", "1", 50_000)}})
	env.cash(t, http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(), "session_id": session,
		"items":    []any{map[string]any{"presentation_id": plain.Presentations[0].ID, "quantity": "1.5"}},
		"payments": []any{map[string]any{"method": "nequi", "amount_cents": 75_000}},
	}, owner, http.StatusCreated, nil)
	strict := env.createProduct(t, owner, map[string]any{"name": "Sal", "allow_negative_stock": false})

	// Availability must list unexpired lots in the exact FEFO order a sale takes them.
	var suggestion struct {
		Picks []struct {
			BatchID   uuid.UUID `json:"batch_id"`
			LotCode   string    `json:"lot_code"`
			ExpiresOn string    `json:"expires_on"`
			Quantity  string    `json:"quantity"`
		} `json:"picks"`
	}
	env.cash(t, http.MethodGet, "/products/"+lotted.ID.String()+"/batch-suggestion?quantity=9", nil, owner, http.StatusOK, &suggestion)
	wantLots := make([]POSLotBody, len(suggestion.Picks))
	for i, pick := range suggestion.Picks {
		wantLots[i] = POSLotBody{BatchID: pick.BatchID, LotCode: pick.LotCode, ExpiresOn: pick.ExpiresOn, Quantity: pick.Quantity}
	}
	if len(wantLots) != 3 || wantLots[0].LotCode != "TODAY" {
		t.Fatalf("unexpected FEFO suggestion: %+v", wantLots)
	}

	// Ask with repeated and comma-separated values, in an order of our own.
	unknown := uuid.New()
	path := "/pos/availability?session_id=" + session.String() +
		"&product_ids=" + plain.ID.String() + "," + unknown.String() +
		"&product_ids=" + lotted.ID.String() + "&product_ids=" + strict.ID.String() +
		"&product_ids=" + plain.ID.String()
	for _, role := range []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier} {
		var got posAvailabilityResponse
		raw := env.cash(t, http.MethodGet, path, nil, cookies[role], http.StatusOK, &got)
		if strings.Contains(raw, "cost") || strings.Contains(raw, batch["OLD"].String()) || strings.Contains(raw, batch["EMPTY"].String()) {
			t.Errorf("%s availability leaks: %s", role, raw)
		}
		want := []POSAvailabilityItemBody{
			{ProductID: plain.ID, IsActive: true, AllowNegativeStock: true, SellableQuantity: "-1.500", ExpiredQuantity: "0.000", Lots: []POSLotBody{}},
			{ProductID: lotted.ID, IsActive: true, RequiresLot: true, SellableQuantity: "9.000", ExpiredQuantity: "5.000", Lots: wantLots},
			{ProductID: strict.ID, IsActive: true, SellableQuantity: "0.000", ExpiredQuantity: "0.000", Lots: []POSLotBody{}},
		}
		wantJSON, err := json.Marshal(posAvailabilityResponse{LocationID: location, Items: want})
		if err != nil {
			t.Fatal(err)
		}
		gotJSON, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotJSON) != string(wantJSON) || !strings.Contains(raw, `"lots":[]`) {
			t.Errorf("%s availability =\n%s\nwant\n%s", role, raw, wantJSON)
		}
	}
	env.cash(t, http.MethodGet, path, nil, cookies[auth.RoleWarehouse], http.StatusForbidden, nil)

	// Tenant B cannot use A's session, nor see A's products through its own.
	env.cash(t, http.MethodGet, path, nil, cookieB, http.StatusNotFound, nil)
	tenantB := env.me(t, cookieB).TenantID
	if err := database.WithTenant(env.ctx, env.tx, tenantB, func(tx pgx.Tx) error {
		_, err := store.New(tx).CreateLocation(env.ctx, store.CreateLocationParams{TenantID: tenantB, Name: "B"})
		return err
	}); err != nil {
		t.Fatalf("create location B: %v", err)
	}
	_, registerB := env.openRegister(t, "CAJA-B", cookieB)
	raw := env.cash(t, http.MethodGet, "/pos/availability?session_id="+registerB.OpenSession.ID.String()+
		"&product_ids="+lotted.ID.String()+","+plain.ID.String(), nil, cookieB, http.StatusOK, nil)
	if !strings.Contains(raw, `"items":[]`) {
		t.Errorf("tenant B availability = %s, want no items", raw)
	}

	ids := func(n int) string {
		all := make([]string, n)
		for i := range all {
			all[i] = uuid.NewString()
		}
		return strings.Join(all, ",")
	}
	base := "/pos/availability?session_id=" + session.String()
	env.cash(t, http.MethodGet, base+"&product_ids="+ids(50), nil, owner, http.StatusOK, nil)
	for name, query := range map[string]string{
		"missing":  base,
		"empty":    base + "&product_ids=",
		"invalid":  base + "&product_ids=nope",
		"trailing": base + "&product_ids=" + lotted.ID.String() + ",",
		"51":       base + "&product_ids=" + ids(51),
		"session":  "/pos/availability?session_id=nope&product_ids=" + ids(1),
		"nosess":   "/pos/availability?product_ids=" + ids(1),
	} {
		rec := env.do(http.MethodGet, query, owner, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d, want 422; body=%s", name, rec.Code, rec.Body.String())
		}
	}
	env.cash(t, http.MethodGet, "/pos/availability?session_id="+uuid.NewString()+"&product_ids="+ids(1), nil, owner, http.StatusNotFound, nil)
}

func TestSaleErrorsPointToTheirLine(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	s := env.seedLots(t, owner)
	var lotted PresentationBody
	env.cash(t, http.MethodPost, "/products/"+s.product.String()+"/presentations",
		posPresentation("Unidad", "1", 100_000), owner, http.StatusCreated, &lotted)
	_, register := env.openRegister(t, "CAJA-1", owner)
	plain := env.createProduct(t, owner, map[string]any{"name": "Pan", "presentations": []any{posPresentation("Unidad", "1", 100_000)}})
	inactive := env.createProduct(t, owner, map[string]any{"name": "Sal", "presentations": []any{posPresentation("Unidad", "1", 100_000)}})
	env.cash(t, http.MethodPut, "/products/"+inactive.ID.String(), map[string]any{
		"category_id": nil, "name": "Sal", "base_unit": "unit", "min_stock": "0",
		"allow_negative_stock": nil, "is_active": false,
	}, owner, http.StatusOK, nil)

	type problem struct {
		Errors []struct {
			Location string         `json:"location"`
			Message  string         `json:"message"`
			Value    map[string]any `json:"value"`
		} `json:"errors"`
	}
	sell := func(id uuid.UUID, want int, second map[string]any) (p problem, body string) {
		t.Helper()
		body = env.cash(t, http.MethodPost, "/sales", map[string]any{
			"client_sale_id": id, "session_id": register.OpenSession.ID,
			"items":    []any{map[string]any{"presentation_id": plain.Presentations[0].ID, "quantity": "1"}, second},
			"payments": []any{map[string]any{"method": "nequi", "amount_cents": 200_000}},
		}, cookies[auth.RoleCashier], want, nil)
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		return p, body
	}
	requireError := func(p problem, body, location, message string) {
		t.Helper()
		if len(p.Errors) != 1 || p.Errors[0].Location != location || p.Errors[0].Message != message {
			t.Errorf("error = %s, want %q at %s", body, message, location)
		}
	}

	p, body := sell(uuid.New(), http.StatusConflict, map[string]any{"presentation_id": inactive.Presentations[0].ID, "quantity": "1"})
	requireError(p, body, "body.items[1].presentation_id", "presentation or product is inactive")

	p, body = sell(uuid.New(), http.StatusConflict, map[string]any{
		"presentation_id": lotted.ID, "quantity": "1",
		"picks": []any{map[string]any{"batch_id": s.expired, "quantity": "1"}},
	})
	requireError(p, body, "body.items[1].picks[0].batch_id", "lot is expired")

	p, body = sell(uuid.New(), http.StatusConflict, map[string]any{
		"presentation_id": lotted.ID, "quantity": "1",
		"picks": []any{
			map[string]any{"batch_id": s.soon, "quantity": "0.5"},
			map[string]any{"batch_id": s.expired, "quantity": "0.5"},
		},
	})
	requireError(p, body, "body.items[1].picks[1].batch_id", "lot is expired")

	// An expired batch with no balance at this location must still point to its pick.
	var emptyExpired uuid.UUID
	ownerMe := env.me(t, owner)
	if err := database.WithTenant(env.ctx, env.tx, ownerMe.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(env.ctx,
			`INSERT INTO inventory_batches (tenant_id, product_id, lot_code, expires_on, created_by)
			 VALUES ($1, $2, 'EXP-ZERO', business_date(now()) - 1, $3) RETURNING id`,
			ownerMe.TenantID, s.product, ownerMe.UserID,
		).Scan(&emptyExpired)
	}); err != nil {
		t.Fatalf("create empty expired batch: %v", err)
	}
	p, body = sell(uuid.New(), http.StatusConflict, map[string]any{
		"presentation_id": lotted.ID, "quantity": "1",
		"picks": []any{map[string]any{"batch_id": emptyExpired, "quantity": "1"}},
	})
	requireError(p, body, "body.items[1].picks[0].batch_id", "lot is expired")

	clientSaleID := uuid.New()
	second := map[string]any{"presentation_id": plain.Presentations[0].ID, "quantity": "1"}
	_, created := sell(clientSaleID, http.StatusCreated, second)
	var sale SaleDetailBody
	if err := json.Unmarshal([]byte(created), &sale); err != nil {
		t.Fatal(err)
	}
	second["quantity"] = "1.000"
	sell(clientSaleID, http.StatusOK, second)
	second["presentation_id"] = lotted.ID
	p, body = sell(clientSaleID, http.StatusConflict, second)
	requireError(p, body, "body.client_sale_id", "client_sale_id already used with a different request")
	value := p.Errors[0].Value
	if len(value) != 2 || value["sale_id"] != sale.ID.String() || value["sale_number"] != float64(sale.SaleNumber) {
		t.Errorf("conflict value = %v, want sale %s number %d", value, sale.ID, sale.SaleNumber)
	}
}
