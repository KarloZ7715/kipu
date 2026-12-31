package httpapi

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

// reportSale sells one line at a moment, paid with a single method.
func (e *catalogTestEnv) reportSale(t *testing.T, owner *http.Cookie, session uuid.UUID, at, method string, paid int64, items ...map[string]any) SaleDetailBody {
	t.Helper()
	payment := map[string]any{"method": method, "amount_cents": paid}
	if method == "cash" {
		payment["tendered_cents"] = paid
	}
	body := map[string]any{
		"client_sale_id": uuid.New(), "session_id": session, "items": items, "payments": []map[string]any{payment},
	}
	if at != "" {
		body["occurred_at"] = at
	}
	var sale SaleDetailBody
	e.cash(t, http.MethodPost, "/sales", body, owner, http.StatusCreated, &sale)
	return sale
}

func TestReports(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	session := env.openSession(t, owner)
	var location uuid.UUID
	if err := env.tx.QueryRow(env.ctx, "SELECT set_config('app.current_tenant_id', $1, true)::uuid", env.tenantA.String()).Scan(&location); err != nil {
		t.Fatal(err)
	}
	if err := env.tx.QueryRow(env.ctx, "SELECT location_id FROM cash_register_sessions AS s JOIN cash_registers AS r ON r.id = s.register_id WHERE s.id = $1", session).Scan(&location); err != nil {
		t.Fatal(err)
	}

	product := func(name, tax, rate string, cents, stockMilli, costMicros int64) (id uuid.UUID, line func(quantity string) map[string]any) {
		p := env.createProduct(t, owner, map[string]any{
			"name": name, "min_stock": "0", "allow_negative_stock": true,
			"presentations": []map[string]any{{
				"name": "Unit", "conversion_factor": "1", "sale_price_cents": cents, "price_includes_tax": true, "tax_type": tax, "tax_rate": rate,
			}},
		})
		env.adjust(t, p.ID, location, stockMilli, costMicros)
		return p.ID, func(quantity string) map[string]any {
			return map[string]any{"presentation_id": p.Presentations[0].ID, "quantity": quantity}
		}
	}
	// Soap costs $60 and sells for $100 plus 8% INC; salt is sold at a loss.
	soapID, soap := product("Soap", "inc", "8", 10_800, 100_000, 60_000_000)
	saltID, salt := product("=Salt", "excluido", "0", 2_000, 10_000, 25_000_000)
	idleID, _ := product("Idle", "excluido", "0", 20_000, 4_000, 100_000_000)
	oldID, old := product("Old", "excluido", "0", 5_000, 5_000, 10_000_000)
	ghostID, ghost := product("Ghost", "excluido", "0", 5_000, 1_000, 10_000_000)

	d0, d1, d2, d20 := env.businessDay(t, 0), env.businessDay(t, -1), env.businessDay(t, -2), env.businessDay(t, -20)
	oldSale := env.reportSale(t, owner, session, d20+"T10:00:00-05:00", "nequi", 20_000, old("1"), ghost("3"))
	// Recorded after oldSale but made before it, as a sale synced late is.
	env.reportSale(t, owner, session, env.businessDay(t, -25)+"T10:00:00-05:00", "nequi", 5_000, old("1"))
	// The last second of a day and the first of the next one, in Colombia.
	env.reportSale(t, owner, session, d2+"T23:59:59-05:00", "cash", 5_000, salt("1"))
	yesterday := env.reportSale(t, owner, session, d1+"T00:00:00-05:00", "nequi", 54_000, soap("5"))
	env.reportSale(t, owner, session, "", "cash", 15_000, salt("2"), soap("1"))
	allocation := yesterday.Items[0].Allocations[0].ID
	env.cash(t, http.MethodPost, "/sales/"+yesterday.ID.String()+"/returns", map[string]any{
		"id": uuid.New(), "session_id": session, "kind": "return", "reason": "Damaged",
		"items": []map[string]any{
			{"allocation_id": allocation, "quantity": "1", "destination": "restock"},
			{"allocation_id": allocation, "quantity": "1", "destination": "writeoff"},
		},
		"refunds": []map[string]any{{"method": "nequi", "amount_cents": 21_600}},
	}, owner, http.StatusCreated, nil)

	// A day apart from the period, for products that sell out, so they add nothing
	// to the stock: gum sells the most units, ink the most money, and jam leaves
	// the most profit.
	gumID, gum := product("Gum", "excluido", "0", 1_000, 6_000, 9_000_000)
	inkID, ink := product("Ink", "excluido", "0", 10_000, 2_000, 90_000_000)
	jamID, jam := product("Jam", "excluido", "0", 3_000, 4_000, 5_000_000)
	d10 := env.businessDay(t, -10)
	env.reportSale(t, owner, session, d10+"T10:00:00-05:00", "nequi", 38_000, gum("6"), ink("2"), jam("4"))

	period := "?date_from=" + d2 + "&date_to=" + d0

	t.Run("sales", func(t *testing.T) {
		var got struct {
			Days     []SalesDayBody
			Totals   SalesFiguresBody
			Payments []PaymentFiguresBody
		}
		env.cash(t, http.MethodGet, "/reports/sales"+period, nil, cookies[auth.RoleAdmin], http.StatusOK, &got)
		wantDays := []SalesDayBody{
			{d2, SalesFiguresBody{SaleCount: 1, SoldCents: 2_000, TotalCents: 2_000, NetCents: 2_000, CostCents: 2_500, ProfitCents: -500, CashRoundingCents: 3_000}},
			{d1, SalesFiguresBody{SaleCount: 1, SoldCents: 54_000, TotalCents: 54_000, NetCents: 50_000, CostCents: 30_000, ProfitCents: 20_000}},
			// The damaged soap stays as a cost; the other one does not.
			{d0, SalesFiguresBody{
				SaleCount: 1, ReturnCount: 1, SoldCents: 14_800, ReturnedCents: 21_600, TotalCents: -6_800,
				NetCents: -6_000, CostCents: 5_000, ProfitCents: -11_000, CashRoundingCents: 200,
			}},
		}
		if !reflect.DeepEqual(got.Days, wantDays) {
			t.Errorf("days = %+v, want %+v", got.Days, wantDays)
		}
		wantTotals := SalesFiguresBody{
			SaleCount: 3, ReturnCount: 1, SoldCents: 70_800, ReturnedCents: 21_600, TotalCents: 49_200,
			NetCents: 46_000, CostCents: 37_500, ProfitCents: 8_500, CashRoundingCents: 3_200,
		}
		if got.Totals != wantTotals {
			t.Errorf("totals = %+v, want %+v", got.Totals, wantTotals)
		}
		wantPayments := map[string]PaymentFiguresBody{
			"cash":  {"cash", 2, 20_000, 0},
			"nequi": {"nequi", 1, 54_000, 21_600},
		}
		var money int64
		for _, p := range got.Payments {
			if p != wantPayments[p.Method] {
				t.Errorf("payments with %s = %+v, want %+v", p.Method, p, wantPayments[p.Method])
			}
			money += p.PaidCents - p.RefundedCents
		}
		if len(got.Payments) != 2 || money != got.Totals.TotalCents+got.Totals.CashRoundingCents {
			t.Errorf("payments = %+v, want them to add up to the total and its rounding", got.Payments)
		}
	})

	t.Run("products", func(t *testing.T) {
		type page struct {
			Items []ProductSalesBody
			Total int64
		}
		soapWant := ProductSalesBody{ReportProductBody{soapID, "Soap", "unit", true}, "4.000", 40_000, 30_000, 10_000, "95.000"}
		saltWant := ProductSalesBody{ReportProductBody{saltID, "=Salt", "unit", true}, "3.000", 6_000, 7_500, -1_500, "7.000"}
		var got page
		env.cash(t, http.MethodGet, "/reports/products"+period, nil, owner, http.StatusOK, &got)
		if want := (page{[]ProductSalesBody{soapWant, saltWant}, 2}); !reflect.DeepEqual(got, want) {
			t.Errorf("products = %+v, want %+v", got, want)
		}

		// Today alone: a soap sold and two back, so salt leads by quantity.
		for sort, first := range map[string]uuid.UUID{"quantity": saltID, "net": saltID, "profit": saltID} {
			env.cash(t, http.MethodGet, "/reports/products?date_from="+d0+"&date_to="+d0+"&sort="+sort, nil, owner, http.StatusOK, &got)
			if len(got.Items) != 2 || got.Items[0].ProductID != first || got.Items[1].Quantity != "-1.000" {
				t.Errorf("products by %s today = %+v", sort, got.Items)
			}
		}

		env.cash(t, http.MethodGet, "/reports/products"+period+"&limit=1&offset=1", nil, owner, http.StatusOK, &got)
		if len(got.Items) != 1 || got.Items[0].ProductID != saltID || got.Total != 2 {
			t.Errorf("second page = %+v", got)
		}
		env.cash(t, http.MethodGet, "/reports/products"+period+"&offset=50", nil, owner, http.StatusOK, &got)
		if len(got.Items) != 0 || got.Total != 2 {
			t.Errorf("past the last page = %+v, want no items of 2", got)
		}
	})

	t.Run("product order", func(t *testing.T) {
		for sort, want := range map[string][]uuid.UUID{
			"quantity": {gumID, jamID, inkID},
			"net":      {inkID, jamID, gumID},
			"profit":   {jamID, inkID, gumID},
		} {
			var got struct{ Items []ProductSalesBody }
			env.cash(t, http.MethodGet, "/reports/products?date_from="+d10+"&date_to="+d10+"&sort="+sort, nil, owner, http.StatusOK, &got)
			ids := make([]uuid.UUID, len(got.Items))
			for i, item := range got.Items {
				ids[i] = item.ProductID
			}
			if !slices.Equal(ids, want) {
				t.Errorf("products by %s = %+v, want %v", sort, got.Items, want)
			}
		}
	})

	t.Run("unsold products", func(t *testing.T) {
		var got struct {
			Items []UnsoldProductBody
			Total int64
		}
		env.cash(t, http.MethodGet, "/reports/unsold-products"+period, nil, owner, http.StatusOK, &got)
		// Ghost was not sold either, but it has no stock.
		if got.Total != 2 || len(got.Items) != 2 {
			t.Fatalf("unsold = %+v, want 2", got)
		}
		if i := got.Items[0]; i.ProductID != idleID || i.OnHand != "4.000" || i.ValueCents != 40_000 || i.LastSoldAt != nil {
			t.Errorf("first = %+v, want Idle, never sold", i)
		}
		if i := got.Items[1]; i.ProductID != oldID || i.OnHand != "3.000" || i.ValueCents != 3_000 || i.LastSoldAt == nil || !i.LastSoldAt.Equal(oldSale.OccurredAt) {
			t.Errorf("second = %+v, want Old, sold at %s", i, oldSale.OccurredAt)
		}
	})

	t.Run("stock value", func(t *testing.T) {
		var got struct {
			Items  []ProductStockBody
			Total  int64
			Totals StockFiguresBody
		}
		env.cash(t, http.MethodGet, "/reports/stock-value?limit=1&offset=4", nil, owner, http.StatusOK, &got)
		if got.Total != 5 || got.Totals != (StockFiguresBody{ValueCents: 630_500, NegativeCents: -2_000}) {
			t.Errorf("stock = %+v, want 630,500 and 2,000 below zero over 5 products", got)
		}
		if len(got.Items) != 1 || got.Items[0].ProductID != ghostID || got.Items[0].OnHand != "-2.000" || got.Items[0].NegativeCents != -2_000 {
			t.Errorf("last product = %+v, want Ghost", got.Items)
		}
	})

	t.Run("files", func(t *testing.T) {
		bom := string([]byte{0xEF, 0xBB, 0xBF})
		for path, want := range map[string]string{
			"/reports/sales.csv" + period: "Fecha;Ventas;Devoluciones;Vendido;Devuelto;Total;Total sin impuestos;Costo;Utilidad bruta;Redondeo de efectivo;Efectivo;Nequi\r\n" +
				d2 + ";1;0;20;0;20;20;25;-5;30;50;0\r\n" +
				d1 + ";1;0;540;0;540;500;300;200;0;0;540\r\n" +
				d0 + ";1;1;148;216;-68;-60;50;-110;2;150;-216\r\n" +
				"Total;3;1;708;216;492;460;375;85;32;200;324\r\n",
			"/reports/products.csv" + period + "&sort=profit": "Producto;Unidad base;Cantidad vendida;Total sin impuestos;Costo;Utilidad bruta;Existencias hoy\r\n" + //nolint:misspell // Spanish file.
				"Soap;Unidad;4;400;300;100;95\r\n'=Salt;Unidad;3;60;75;-15;7\r\n",
			"/reports/unsold-products.csv" + period: "Producto;Unidad base;Existencias hoy;Valor al costo;Última venta\r\n" + //nolint:misspell // Spanish file.
				"Idle;Unidad;4;400;Nunca\r\nOld;Unidad;3;30;" + d20 + "\r\n",
			"/reports/stock-value.csv": "Producto;Unidad base;Existencias;Valor al costo;Valor vencido;Costo de existencias negativas\r\n" + //nolint:misspell // Spanish file.
				"Soap;Unidad;95;5700;0;0\r\nIdle;Unidad;4;400;0;0\r\n'=Salt;Unidad;7;175;0;0\r\nOld;Unidad;3;30;0;0\r\nGhost;Unidad;-2;0;0;-20\r\n" +
				"Total;;;6305;0;-20\r\n",
		} {
			rec := env.do(http.MethodGet, path, owner, nil)
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment; filename=\"kipu-") {
				t.Errorf("%s = %d %v", path, rec.Code, rec.Header())
			}
			if rec.Body.String() != bom+want {
				t.Errorf("%s =\n%s\nwant\n%s", path, rec.Body.String(), want)
			}
		}
	})

	paths := []string{"/reports/sales", "/reports/products", "/reports/unsold-products", "/reports/stock-value"}
	t.Run("only owners and admins", func(t *testing.T) {
		for _, path := range paths {
			for _, p := range []string{path + period, path + ".csv" + period} {
				env.cash(t, http.MethodGet, p, nil, nil, http.StatusUnauthorized, nil)
				env.cash(t, http.MethodGet, p, nil, cookies[auth.RoleCashier], http.StatusForbidden, nil)
				env.cash(t, http.MethodGet, p, nil, cookies[auth.RoleWarehouse], http.StatusForbidden, nil)
			}
		}
	})
	t.Run("another business sees nothing", func(t *testing.T) {
		for _, path := range paths {
			if body := env.cash(t, http.MethodGet, path+period, nil, cookieB, http.StatusOK, nil); strings.Contains(body, "Soap") || strings.Contains(body, "54000") {
				t.Errorf("%s = %s, want no data of the other business", path, body)
			}
		}
	})
	t.Run("invalid periods", func(t *testing.T) {
		for query, field := range map[string]string{
			"?date_to=" + d0: "query.date_from",
			"?date_from=2026-02-30&date_to=2026-03-01": "query.date_from",
			"?date_from=" + d0 + "&date_to=" + d1:      "query.date_from",
			"?date_from=2025-01-01&date_to=2026-01-02": "query.date_to",
		} {
			for _, path := range paths[:3] {
				if body := env.cash(t, http.MethodGet, path+query, nil, owner, http.StatusUnprocessableEntity, nil); !strings.Contains(body, field) {
					t.Errorf("%s%s = %s, want an error at %s", path, query, body, field)
				}
			}
		}
		env.cash(t, http.MethodGet, "/reports/sales?date_from=2025-01-01&date_to=2026-01-01", nil, owner, http.StatusOK, nil)
	})
}

func TestStockValueOfExpiredLots(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	lots := env.seedLots(t, owner)
	var got struct {
		Items  []ProductStockBody
		Totals StockFiguresBody
	}
	env.cash(t, http.MethodGet, "/reports/stock-value", nil, owner, http.StatusOK, &got)
	want := StockFiguresBody{ValueCents: 350_000, ExpiredCents: 50_000}
	if len(got.Items) != 1 || got.Items[0].ProductID != lots.product || got.Totals != want {
		t.Errorf("stock = %+v, want %+v", got, want)
	}
}

// Stock below zero in one place takes from what is on hand, as in the other
// reports, but not from the money held in the stock that is there.
func TestUnsoldProductWithStockBelowZero(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	main, back := env.addLocation(t, "Main"), env.addLocation(t, "Back")
	product := env.createProduct(t, owner, map[string]any{"allow_negative_stock": true}).ID
	env.adjust(t, product, main, 10_000, 100*inventory.CostScale)
	env.adjust(t, product, back, -3_000, 0)

	today := env.businessDay(t, 0)
	var got struct{ Items []UnsoldProductBody }
	env.cash(t, http.MethodGet, "/reports/unsold-products?date_from="+today+"&date_to="+today, nil, owner, http.StatusOK, &got)
	if len(got.Items) != 1 || got.Items[0].OnHand != "7.000" || got.Items[0].ValueCents != 100_000 {
		t.Errorf("unsold = %+v, want 7 on hand worth 100,000", got.Items)
	}
}
