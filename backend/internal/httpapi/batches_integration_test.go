package httpapi

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
)

var allRoles = []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier, auth.RoleWarehouse}

func (e *catalogTestEnv) setLots(t *testing.T, enabled bool) {
	t.Helper()
	if _, err := signup.SetModule(e.ctx, e.tx, e.tenantA, inventory.ModuleLots, enabled); err != nil {
		t.Fatalf("set lots module: %v", err)
	}
}

func (e *catalogTestEnv) createProduct(t *testing.T, owner *http.Cookie, fields map[string]any) ProductDetailBody {
	t.Helper()
	body := map[string]any{"name": "Dolex", "base_unit": "unit"}
	maps.Copy(body, fields)
	var product ProductDetailBody
	e.cash(t, http.MethodPost, "/products", body, owner, http.StatusCreated, &product)
	return product
}

// adjust changes the stock of a product, outside any lot.
func (e *catalogTestEnv) adjust(t *testing.T, product, location uuid.UUID, qtyMilli, costMicros int64) {
	t.Helper()
	ctx := auth.WithPrincipal(e.ctx, auth.Principal{TenantID: e.tenantA, UserID: e.ownerAID, Role: auth.RoleOwner})
	source := inventory.Source{Type: inventory.SourceAdjustment}
	m := inventory.Movement{LocationID: location, ProductID: product, QtyMilli: qtyMilli}
	reason := "conteo"
	if qtyMilli < 0 {
		m.Type, m.Reason = inventory.MovementAdjustmentOut, &reason
	} else {
		id := uuid.New()
		m.Type, m.UnitCostMicros, source = inventory.MovementPurchaseIn, &costMicros, inventory.Source{Type: inventory.SourcePurchase, ID: &id}
	}
	if err := database.WithTenant(ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		_, err := inventory.ApplyMovements(ctx, tx, source, []inventory.Movement{m})
		return err
	}); err != nil {
		t.Fatalf("adjust stock: %v", err)
	}
}

// businessDay is some days from today, by the database's clock.
func (e *catalogTestEnv) businessDay(t *testing.T, days int) string {
	t.Helper()
	var day time.Time
	if err := e.tx.QueryRow(e.ctx, "SELECT business_date(now()) + $1::integer", days).Scan(&day); err != nil {
		t.Fatal(err)
	}
	return day.Format(time.DateOnly)
}

type lotStock struct {
	product, location       uuid.UUID
	expired, soon, later    uuid.UUID
	expiredOn, soonOn, last string
}

// seedLots creates a product at 100 pesos with 5 units of OLD, which expired
// yesterday, 10 of SOON, and 20 of LATER.
func (e *catalogTestEnv) seedLots(t *testing.T, owner *http.Cookie) lotStock {
	t.Helper()
	e.setLots(t, true)
	s := lotStock{
		location: e.addLocation(t, "Main"), product: e.createProduct(t, owner, nil).ID,
		expiredOn: e.businessDay(t, -1), soonOn: e.businessDay(t, 30), last: e.businessDay(t, 200),
	}
	e.adjust(t, s.product, s.location, 35_000, 100*inventory.CostScale)
	assign := func(code, day, qty string) map[string]any {
		return map[string]any{"location_id": s.location, "lot_code": code, "expires_on": day, "quantity": qty}
	}
	path := "/products/" + s.product.String()
	var tracking LotTrackingBody
	e.cash(t, http.MethodPut, path+"/lot-tracking", map[string]any{
		"requires_lot": true, "is_medicine": true,
		"assignments": []any{assign("later", s.last, "20"), assign("old", s.expiredOn, "5"), assign("soon", s.soonOn, "10.000")},
	}, owner, http.StatusOK, &tracking)
	if !tracking.RequiresLot || !tracking.IsMedicine {
		t.Fatalf("lot tracking = %+v", tracking)
	}
	for _, b := range e.batches(t, owner, s.product).Batches {
		switch *b.LotCode {
		case "OLD":
			s.expired = *b.BatchID
		case "SOON":
			s.soon = *b.BatchID
		case "LATER":
			s.later = *b.BatchID
		}
	}
	return s
}

func (e *catalogTestEnv) batches(t *testing.T, cookie *http.Cookie, product uuid.UUID) (body productBatches) {
	t.Helper()
	e.cash(t, http.MethodGet, "/products/"+product.String()+"/batches", nil, cookie, http.StatusOK, &body)
	return body
}

type productBatches struct {
	ProductName string             `json:"product_name"`
	RequiresLot bool               `json:"requires_lot"`
	OnHand      string             `json:"on_hand"`
	Sellable    string             `json:"sellable"`
	Expired     string             `json:"expired"`
	AvgCost     *string            `json:"avg_cost"`
	Batches     []ProductBatchBody `json:"batches"`
}

func TestCreateProductLotFlags(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]

	if got := env.createProduct(t, owner, nil); got.RequiresLot || got.IsMedicine {
		t.Errorf("defaults = %+v, want no lots", got)
	}
	medicine := map[string]any{"name": "M", "base_unit": "unit", "is_medicine": true, "requires_lot": true}
	env.cash(t, http.MethodPost, "/products", medicine, owner, http.StatusForbidden, nil)
	body := env.cash(t, http.MethodPost, "/products", map[string]any{"name": "M", "base_unit": "unit", "is_medicine": true},
		owner, http.StatusUnprocessableEntity, nil)
	if !strings.Contains(body, "body.requires_lot") {
		t.Errorf("medicine without lots = %s, want an error at body.requires_lot", body)
	}

	env.setLots(t, true)
	medicine["presentations"] = []map[string]any{
		{"name": "Caja", "conversion_factor": "1", "barcode": "7701", "sale_price_cents": 100, "tax_type": "excluido", "tax_rate": "0"},
	}
	created := env.createProduct(t, owner, medicine)
	if !created.RequiresLot || !created.IsMedicine {
		t.Fatalf("created = %+v, want a medicine", created)
	}

	// A full replace by a client that does not know the flags keeps them.
	path := "/products/" + created.ID.String()
	update := map[string]any{
		"category_id": nil, "name": "M2", "base_unit": "unit", "min_stock": "3", "allow_negative_stock": nil, "is_active": true,
	}
	var updated ProductBody
	env.cash(t, http.MethodPut, path, update, owner, http.StatusOK, &updated)
	if updated.Name != "M2" || !updated.RequiresLot || !updated.IsMedicine {
		t.Errorf("updated = %+v, want the flags kept", updated)
	}
	update["requires_lot"] = false
	env.cash(t, http.MethodPut, path, update, owner, http.StatusUnprocessableEntity, nil)

	var found LookupResultBody
	env.cash(t, http.MethodGet, "/catalog/barcode?code=7701", nil, owner, http.StatusOK, &found)
	if !found.RequiresLot || !found.IsMedicine {
		t.Errorf("lookup = %+v, want the flags", found)
	}
	if body := env.cash(t, http.MethodGet, "/catalog/search?q=M2", nil, owner, http.StatusOK, nil); !strings.Contains(body, `"is_medicine":true`) {
		t.Errorf("search = %s, want the flags", body)
	}
}

func TestEnabledModulesInPrincipal(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	if got := env.me(t, cookies[auth.RoleCashier]).EnabledModules; got == nil || len(got) != 0 {
		t.Errorf("modules = %#v, want an empty list", got)
	}
	env.setLots(t, true)
	env.setLots(t, true)
	if got := env.me(t, cookies[auth.RoleCashier]).EnabledModules; !slices.Equal(got, []string{"lots"}) {
		t.Errorf("modules = %v, want lots once", got)
	}

	var other savedUser
	env.cash(t, http.MethodPost, "/users", userBody(auth.RoleCashier, "4821"), cookies[auth.RoleOwner], http.StatusCreated, &other)
	var next PrincipalBody
	env.cash(t, http.MethodPost, "/auth/pin-switch", map[string]any{"user_id": other.User.ID, "pin": "4821"},
		cookies[auth.RoleCashier], http.StatusOK, &next)
	if !slices.Equal(next.EnabledModules, []string{"lots"}) {
		t.Errorf("modules after a PIN switch = %v, want lots", next.EnabledModules)
	}

	env.setLots(t, false)
	if got := env.me(t, cookies[auth.RoleOwner]).EnabledModules; len(got) != 0 {
		t.Errorf("modules = %v, want none after disabling", got)
	}
}

func TestBatchEndpointRoles(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	s := env.seedLots(t, cookies[auth.RoleOwner])
	product := "/products/" + s.product.String()
	tracking := map[string]any{"requires_lot": true, "is_medicine": true}

	for _, tt := range []struct {
		method, path string
		body         any
		// want by role, in the order of allRoles, and for the other tenant.
		want  [4]int
		other int
	}{
		{http.MethodGet, product + "/batches", nil, [4]int{200, 200, 403, 200}, 404},
		{http.MethodGet, "/inventory/expiring-batches", nil, [4]int{200, 200, 403, 200}, 200},
		{http.MethodGet, product + "/batch-suggestion?quantity=1&location_id=" + s.location.String(), nil, [4]int{200, 200, 200, 200}, 422},
		{http.MethodPut, product + "/lot-tracking", tracking, [4]int{200, 200, 403, 403}, 404},
		// Allowed for every role, but the approval is wrong.
		{http.MethodPost, "/inventory/batch-disposals", s.disposal(uuid.New(), nil), [4]int{403, 403, 403, 403}, 422},
		{http.MethodGet, "/auth/supervisors", nil, [4]int{200, 200, 200, 200}, 200},
	} {
		for i, role := range allRoles {
			env.cash(t, tt.method, tt.path, tt.body, cookies[role], tt.want[i], nil)
		}
		env.cash(t, tt.method, tt.path, tt.body, cookieB, tt.other, nil)
		env.cash(t, tt.method, tt.path, tt.body, nil, http.StatusUnauthorized, nil)
	}
}

func TestProductBatches(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	s := env.seedLots(t, cookies[auth.RoleOwner])

	got := env.batches(t, cookies[auth.RoleAdmin], s.product)
	if got.ProductName != "Dolex" || !got.RequiresLot || got.OnHand != "35.000" || got.Sellable != "30.000" || got.Expired != "5.000" ||
		got.AvgCost == nil || *got.AvgCost != "100.000000" || len(got.Batches) != 3 {
		t.Fatalf("batches = %+v", got)
	}
	if b := got.Batches[0]; *b.BatchID != s.expired || !b.IsExpired || *b.ExpiresOn != s.expiredOn || b.Quantity != "5.000" || *b.AvgCost != "100.000000" {
		t.Errorf("first batch = %+v, want the expired one", b)
	}
	body := env.cash(t, http.MethodGet, "/products/"+s.product.String()+"/batches", nil, cookies[auth.RoleWarehouse], http.StatusOK, nil)
	if strings.Contains(body, "cost") || !strings.Contains(body, `"on_hand":"35.000"`) {
		t.Errorf("warehouse body = %s, want stock without costs", body)
	}

	// The assignment shows up in the kardex.
	body = env.cash(t, http.MethodGet, "/products/"+s.product.String()+"/movements", nil, cookies[auth.RoleOwner], http.StatusOK, nil)
	if !strings.Contains(body, `"type":"lot_assignment"`) {
		t.Errorf("kardex = %s, want lot_assignment movements", body)
	}
}

func TestExpiringBatches(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	warehouse := cookies[auth.RoleWarehouse]
	s := env.seedLots(t, cookies[auth.RoleOwner])

	for query, want := range map[string][]string{
		"":                                      {"OLD", "SOON"},
		"?within_days=0":                        {"OLD"},
		"?within_days=0&include_expired=false":  {},
		"?within_days=30&include_expired=false": {"SOON"},
		"?within_days=3650":                     {"OLD", "SOON", "LATER"},
		"?within_days=3650&limit=1&offset=1":    {"SOON"},
		"?location_id=" + s.location.String():   {"OLD", "SOON"},
		"?location_id=" + uuid.NewString():      {},
	} {
		var page struct {
			Items []ExpiringBatchBody `json:"items"`
			Total int                 `json:"total"`
		}
		body := env.cash(t, http.MethodGet, "/inventory/expiring-batches"+query, nil, warehouse, http.StatusOK, &page)
		got := make([]string, len(page.Items))
		for i, b := range page.Items {
			got[i] = b.LotCode
		}
		wantTotal := len(want)
		if strings.Contains(query, "limit") {
			wantTotal = 3
		}
		if !slices.Equal(got, want) || page.Total != wantTotal {
			t.Errorf("%q = %v of %d, want %v of %d", query, got, page.Total, want, wantTotal)
		}
		if strings.Contains(body, "cost") {
			t.Errorf("%q = %s, want no costs", query, body)
		}
	}
	for _, query := range []string{"?within_days=-1", "?within_days=3651", "?limit=201", "?location_id=x"} {
		env.cash(t, http.MethodGet, "/inventory/expiring-batches"+query, nil, warehouse, http.StatusUnprocessableEntity, nil)
	}
}

func TestBatchSuggestion(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cashier := cookies[auth.RoleCashier]
	s := env.seedLots(t, cookies[auth.RoleOwner])
	path := "/products/" + s.product.String() + "/batch-suggestion?quantity="

	var got struct {
		Picks   []BatchPickBody `json:"picks"`
		Missing string          `json:"missing_quantity"`
	}
	env.cash(t, http.MethodGet, path+"32.5", nil, cashier, http.StatusOK, &got)
	want := []BatchPickBody{
		{BatchID: s.soon, LotCode: "SOON", ExpiresOn: s.soonOn, Quantity: "10.000"},
		{BatchID: s.later, LotCode: "LATER", ExpiresOn: s.last, Quantity: "20.000"},
	}
	if !slices.Equal(got.Picks, want) || got.Missing != "2.500" {
		t.Errorf("suggestion = %+v, want %+v and 2.500 missing", got, want)
	}
	for _, bad := range []string{"", "0", "-1", "1.0001", "1e3", "1&location_id=" + uuid.NewString()} {
		env.cash(t, http.MethodGet, path+bad, nil, cashier, http.StatusUnprocessableEntity, nil)
	}
	env.cash(t, http.MethodGet, "/products/"+uuid.NewString()+"/batch-suggestion?quantity=1", nil, cashier, http.StatusNotFound, nil)
	untracked := env.createProduct(t, cookies[auth.RoleOwner], nil)
	env.cash(t, http.MethodGet, "/products/"+untracked.ID.String()+"/batch-suggestion?quantity=1", nil, cashier, http.StatusConflict, nil)

	env.addLocation(t, "Second")
	body := env.cash(t, http.MethodGet, path+"1", nil, cashier, http.StatusUnprocessableEntity, nil)
	if !strings.Contains(body, "query.location_id") {
		t.Errorf("two locations = %s, want an error at query.location_id", body)
	}
}

func TestLotTracking(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	location := env.addLocation(t, "Main")
	product := env.createProduct(t, owner, nil).ID
	path := "/products/" + product.String() + "/lot-tracking"
	day := env.businessDay(t, 30)
	turnOn := func(quantity string, fields map[string]any) map[string]any {
		assignment := map[string]any{"location_id": location, "lot_code": "A", "expires_on": day, "quantity": quantity}
		maps.Copy(assignment, fields)
		return map[string]any{"requires_lot": true, "is_medicine": false, "assignments": []any{assignment}}
	}
	turnOff := map[string]any{"requires_lot": false, "is_medicine": false}
	reject := func(name string, body map[string]any, status int, want string) {
		t.Helper()
		if got := env.cash(t, http.MethodPut, path, body, owner, status, nil); !strings.Contains(got, want) {
			t.Errorf("%s = %s, want %q", name, got, want)
		}
	}

	reject("module disabled", map[string]any{"requires_lot": true, "is_medicine": false}, http.StatusForbidden, "module")
	env.setLots(t, true)
	reject("nothing to assign", turnOn("1", nil), http.StatusConflict, "body.assignments")
	env.adjust(t, product, location, -2_000, 0)
	reject("negative stock", map[string]any{"requires_lot": true, "is_medicine": false}, http.StatusConflict, `"quantity":"-2.000"`)
	env.adjust(t, product, location, 12_000, 250*inventory.CostScale)
	reject("mismatch", turnOn("9", nil), http.StatusConflict, `"quantity":"10.000"`)
	reject("medicine without lots", map[string]any{"requires_lot": false, "is_medicine": true}, http.StatusUnprocessableEntity, "body.requires_lot")
	reject("impossible date", turnOn("10", map[string]any{"expires_on": "2027-02-30"}), http.StatusUnprocessableEntity, "body.assignments[0].expires_on")
	reject("bad lot", turnOn("10", map[string]any{"lot_code": "L#1"}), http.StatusUnprocessableEntity, "body.assignments[0].lot_code")
	reject("zero quantity", turnOn("0", nil), http.StatusUnprocessableEntity, "body.assignments[0].quantity")

	env.cash(t, http.MethodPut, path, turnOn("10", nil), owner, http.StatusOK, nil)
	got := env.batches(t, owner, product)
	if len(got.Batches) != 1 || got.Batches[0].Quantity != "10.000" || *got.Batches[0].AvgCost != "250.000000" {
		t.Fatalf("batches = %+v, want the stock in lot A at its cost", got)
	}
	reject("turn off with stock", turnOff, http.StatusConflict, "body.requires_lot")

	supervisor := env.setSupervisorPIN(t, owner)
	s := lotStock{expired: *got.Batches[0].BatchID}
	env.cash(t, http.MethodPost, "/inventory/batch-disposals", s.disposal(supervisor, map[string]any{"quantity": "10"}), owner, http.StatusCreated, nil)
	env.cash(t, http.MethodPut, path, turnOff, owner, http.StatusOK, nil)

	// Turning it on again finds lot A registered with its first date.
	env.adjust(t, product, location, 1_000, inventory.CostScale)
	reject("another date", turnOn("1", map[string]any{"expires_on": env.businessDay(t, 31)}), http.StatusConflict, day)
	env.cash(t, http.MethodPut, "/products/"+uuid.NewString()+"/lot-tracking", turnOff, owner, http.StatusNotFound, nil)
}

// disposal is a valid request with a new ID for one unit of the expired lot,
// except for the given fields.
func (s lotStock) disposal(supervisor uuid.UUID, fields map[string]any) map[string]any {
	body := map[string]any{
		"id": uuid.New(), "batch_id": s.expired, "kind": "writeoff", "quantity": "1", "reason": " Vencido ",
		"approval": map[string]any{"user_id": supervisor, "pin": supervisorPIN},
	}
	maps.Copy(body, fields)
	return body
}

func TestDisposeBatch(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	s := env.seedLots(t, cookies[auth.RoleOwner])
	supervisor := env.setSupervisorPIN(t, cookies[auth.RoleAdmin])
	const path = "/inventory/batch-disposals"

	left := []string{"4.000", "3.000", "2.000", "1.000"}
	for i, role := range allRoles {
		kind := []string{"writeoff", "supplier_return"}[i%2]
		request := s.disposal(supervisor, map[string]any{"kind": kind})
		var got BatchDisposalBody
		body := env.cash(t, http.MethodPost, path, request, cookies[role], http.StatusCreated, &got)
		if got.ID != request["id"] || got.ProductID != s.product || got.BatchID != s.expired || got.LocationID != s.location ||
			got.Kind != kind || got.Quantity != "1.000" || got.BalanceAfter != left[i] || got.Reason == nil || *got.Reason != "Vencido" ||
			got.AuthorizedBy != supervisor || got.CreatedAt.IsZero() {
			t.Errorf("%s disposal = %+v", role, got)
		}
		if strings.Contains(body, "cost") {
			t.Errorf("%s disposal = %s, want no costs", role, body)
		}
		if body := env.cash(t, http.MethodPost, path, request, cookies[role], http.StatusConflict, nil); !strings.Contains(body, "body.id") {
			t.Errorf("repeated disposal = %s, want an error at body.id", body)
		}
	}
	var kardex struct {
		Items []KardexMovementBody `json:"items"`
	}
	env.cash(t, http.MethodGet, "/products/"+s.product.String()+"/movements?limit=1", nil, cookies[auth.RoleOwner], http.StatusOK, &kardex)
	if m := kardex.Items[0]; m.Type != "adjustment_out" || m.Source.Type != "supplier_return" || m.CreatedBy != env.me(t, cookies[auth.RoleWarehouse]).UserID {
		t.Errorf("last movement = %+v, want a supplier return by the warehouse user", m)
	}

	body := env.cash(t, http.MethodPost, path, s.disposal(supervisor, map[string]any{"quantity": "1.001"}), cookies[auth.RoleOwner], http.StatusConflict, nil)
	if !strings.Contains(body, `"available":"1.000"`) {
		t.Errorf("too much = %s, want what is available", body)
	}
	env.cash(t, http.MethodPost, path, s.disposal(supervisor, map[string]any{"batch_id": uuid.New()}), cookies[auth.RoleOwner], http.StatusNotFound, nil)

	// Another tenant, with its own location and supervisor, cannot reach the lot.
	other := env.setSupervisorPIN(t, cookieB)
	seedDefaultLocation(t, env.tx, env.me(t, cookieB).TenantID)
	env.cash(t, http.MethodPost, path, s.disposal(other, nil), cookieB, http.StatusNotFound, nil)
	env.cash(t, http.MethodPost, path, s.disposal(other, nil), cookies[auth.RoleOwner], http.StatusForbidden, nil)
}

func TestDisposalLocksTheSupervisorPIN(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cashier := cookies[auth.RoleCashier]
	s := env.seedLots(t, cookies[auth.RoleOwner])
	supervisor := env.setSupervisorPIN(t, cookies[auth.RoleOwner])
	const path = "/inventory/batch-disposals"
	wrong := map[string]any{"user_id": supervisor, "pin": "000000"}

	for field, value := range map[string]any{
		"id": uuid.Nil, "location_id": uuid.New(), "batch_id": uuid.Nil, "kind": "gift", "quantity": "0", "reason": "  ",
	} {
		body := env.cash(t, http.MethodPost, path, s.disposal(supervisor, map[string]any{"approval": wrong, field: value}),
			cashier, http.StatusUnprocessableEntity, nil)
		if !strings.Contains(body, "body."+field) {
			t.Errorf("bad %s = %s, want an error at body.%s", field, body, field)
		}
	}
	request := s.disposal(supervisor, nil)
	delete(request, "approval")
	env.cash(t, http.MethodPost, path, request, cookies[auth.RoleOwner], http.StatusUnprocessableEntity, nil)

	// None of the above counted, so it takes all the attempts to lock the PIN.
	for range auth.PINMaxAttempts {
		env.cash(t, http.MethodPost, path, s.disposal(supervisor, map[string]any{"approval": wrong}), cashier, http.StatusForbidden, nil)
	}
	env.cash(t, http.MethodPost, path, s.disposal(supervisor, nil), cashier, http.StatusTooManyRequests, nil)
	if got := env.batches(t, cookies[auth.RoleOwner], s.product); got.Expired != "5.000" {
		t.Errorf("expired stock = %s, want it untouched", got.Expired)
	}
}

func TestCatalogImportLotsModule(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	seedDefaultLocation(t, env.tx, env.tenantA)
	data := []byte("Nombre;Unidad base;Precio venta;IVA;Costo inicial;Stock inicial;Lote;Vencimiento\n" +
		"Dolex;unit;1000;Excluido;500;1;L1;31/12/2090\nDolex;unit;1000;Excluido;500;2;L2;31/12/2090\n")
	upload := func(path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, multipartUploadRequest(t, path, "lots.csv", data, cookies[auth.RoleOwner]))
		if rec.Code != want {
			t.Fatalf("%s = %d, want %d; body=%s", path, rec.Code, want, rec.Body.String())
		}
		return rec
	}

	for _, path := range []string{"/catalog/import/validate", "/catalog/import"} {
		if body := upload(path, http.StatusForbidden).Body.String(); !strings.Contains(body, "lots_module_disabled") {
			t.Errorf("%s = %s, want lots_module_disabled", path, body)
		}
	}
	env.setLots(t, true)
	var result ImportCommitBody
	if err := json.Unmarshal(upload("/catalog/import", http.StatusCreated).Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if want := (ImportCommitBody{ProductsCreated: 1, PresentationsCreated: 1, BatchesCreated: 2, MovementsCreated: 2, BalancesCreated: 2}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
}
