package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/customers"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
)

// staff is a shop with one signed-in user of each role.
type staff struct {
	shop
	owner, admin, cashier, warehouse *http.Cookie
}

func seedStaff(ctx context.Context, t *testing.T, tx pgx.Tx, h http.Handler) staff {
	t.Helper()

	s := staff{shop: seedShop(ctx, t, tx)}
	admin := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleAdmin, "Dora Gil", "")
	warehouse := seedUserInTenant(ctx, t, tx, s.tenantID, auth.RoleWarehouse, "Elias Mora", "")
	s.owner = login(t, h, s.email, s.password)
	s.admin = login(t, h, admin.email, cashierPassword)
	s.cashier = login(t, h, s.shop.cashier.email, cashierPassword)
	s.warehouse = login(t, h, warehouse.email, cashierPassword)
	return s
}

type idBody struct {
	ID uuid.UUID `json:"id"`
}

func request(t *testing.T, h http.Handler, session *http.Cookie, method, path string, body any, want int) []byte {
	t.Helper()
	rec := doJSON(t, h, method, path, body, []*http.Cookie{session}, nil)
	if rec.Code != want {
		t.Fatalf("%s %s = %d, want %d (body=%s)", method, path, rec.Code, want, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func customerBody() map[string]any {
	return map[string]any{
		"document_type": "cc", "document_number": "1.012.345.678", "name": "Test Buyer",
		"email": "buyer@example.com", "data_basis": "consent", "data_purpose": "invoicing",
		"policy_version": customers.CurrentCustomerNoticeVersion,
	}
}

func requireNoStore(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q on a %d answer, want no-store", got, rec.Code)
	}
}

// Nobody gets further than their role, and no answer about customers is cached.
func TestCustomerOperationsByRole(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		h := newDeviceAPI(tx)
		s := seedStaff(ctx, t, tx, h)
		missing := "/customers/" + uuid.NewString()
		all := []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier}
		managers := []string{auth.RoleOwner, auth.RoleAdmin}
		authorization := map[string]any{
			"data_basis": "consent", "data_purpose": "requested", "policy_version": customers.CurrentCustomerNoticeVersion,
		}
		lookup := map[string]any{"document_type": "cc", "document_number": "99999999"}

		// Each request is harmless: want is the answer to an allowed role.
		operations := []struct {
			method, path string
			body         any
			roles        []string
			want         int
		}{
			{http.MethodPost, "/customers", customerBody(), all, http.StatusConflict}, // No privacy contact yet.
			{http.MethodPost, "/customers/lookup", lookup, all, http.StatusNotFound},
			{http.MethodPost, missing + "/authorizations", authorization, all, http.StatusNotFound},
			{http.MethodGet, "/customers/privacy-notice", nil, all, http.StatusOK},
			{http.MethodPost, "/customers/search", map[string]any{}, managers, http.StatusOK},
			{http.MethodGet, missing, nil, managers, http.StatusNotFound},
			{http.MethodPatch, missing, map[string]any{"name": "Someone"}, managers, http.StatusNotFound},
			{http.MethodPost, missing + "/export", nil, managers, http.StatusNotFound},
			{http.MethodPost, missing + "/suppress", map[string]any{"reason": "requested", "confirm": false},
				managers, http.StatusUnprocessableEntity},
		}
		sessions := map[string]*http.Cookie{
			auth.RoleOwner: s.owner, auth.RoleAdmin: s.admin, auth.RoleCashier: s.cashier, auth.RoleWarehouse: s.warehouse,
		}
		for _, op := range operations {
			for role, session := range sessions {
				want := http.StatusForbidden
				if slices.Contains(op.roles, role) {
					want = op.want
				}
				rec := doJSON(t, h, op.method, op.path, op.body, []*http.Cookie{session}, nil)
				if rec.Code != want {
					t.Errorf("%s %s as %s = %d, want %d (body=%s)", op.method, op.path, role, rec.Code, want, rec.Body.String())
				}
				requireNoStore(t, rec)
			}
		}

		contact := map[string]any{"privacy_contact": " privacy@example.com "}
		for _, session := range []*http.Cookie{s.admin, s.cashier, s.warehouse} {
			request(t, h, session, http.MethodPut, "/tenant/privacy-contact", contact, http.StatusForbidden)
		}
		request(t, h, s.owner, http.MethodPut, "/tenant/privacy-contact",
			map[string]any{"privacy_contact": "   "}, http.StatusUnprocessableEntity)
		request(t, h, s.owner, http.MethodPut, "/tenant/privacy-contact", contact, http.StatusOK)

		notice := decodeInto[struct {
			Version        string  `json:"version"`
			BusinessName   string  `json:"business_name"`
			PrivacyContact *string `json:"privacy_contact"`
			Notices        []struct {
				Purpose string `json:"purpose"`
				Text    string `json:"text"`
			} `json:"notices"`
		}](t, doJSON(t, h, http.MethodGet, "/customers/privacy-notice?purpose=requested", nil, []*http.Cookie{s.cashier}, nil))
		if notice.Version != customers.CurrentCustomerNoticeVersion || notice.BusinessName != s.businessName ||
			notice.PrivacyContact == nil || *notice.PrivacyContact != "privacy@example.com" ||
			len(notice.Notices) != 1 || notice.Notices[0].Purpose != "requested" {
			t.Errorf("notice = %+v", notice)
		}
		for _, n := range notice.Notices {
			if strings.ContainsAny(n.Text, "{}") {
				t.Errorf("notice text keeps a placeholder: %s", n.Text)
			}
		}

		outdated := customerBody()
		outdated["policy_version"] = "2000-01-v1"
		request(t, h, s.cashier, http.MethodPost, "/customers", outdated, http.StatusConflict)
		minor := customerBody()
		minor["document_type"] = "ti"
		request(t, h, s.cashier, http.MethodPost, "/customers", minor, http.StatusUnprocessableEntity)
		legal := customerBody()
		legal["data_basis"] = "legal_obligation"
		request(t, h, s.cashier, http.MethodPost, "/customers", legal, http.StatusUnprocessableEntity)

		created := decodeInto[map[string]any](t,
			doJSON(t, h, http.MethodPost, "/customers", customerBody(), []*http.Cookie{s.cashier}, nil))
		if created["document_number"] != "1012345678" || created["has_email"] != true {
			t.Errorf("created customer = %v, want a normalized document and has_email", created)
		}
		if _, ok := created["email"]; ok {
			t.Error("the answer to a cashier has the customer's email")
		}
		request(t, h, s.cashier, http.MethodPost, "/customers", customerBody(), http.StatusConflict)
		request(t, h, s.cashier, http.MethodPost, "/customers/lookup",
			map[string]any{"document_type": "cc", "document_number": "1012345678"}, http.StatusOK)
	})
}

// forbiddenInExport are the parts of a sale a customer has no right to: what it
// cost the business, and who of its staff took part.
var forbiddenInExport = regexp.MustCompile(`(?i)cogs|cost|profit|margin|authorized|hash|cashier`)

// jsonKeys returns every object key in v, at any depth.
func jsonKeys(v any) []string {
	var keys []string
	switch v := v.(type) {
	case map[string]any:
		for k, child := range v {
			keys = append(keys, k)
			keys = append(keys, jsonKeys(child)...)
		}
	case []any:
		for _, child := range v {
			keys = append(keys, jsonKeys(child)...)
		}
	}
	return keys
}

func TestCustomerExportHasNoCostsNorStaffAndCashiersSeeNoEmail(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		h := newDeviceAPI(tx)
		s := seedStaff(ctx, t, tx, h)
		request(t, h, s.owner, http.MethodPut, "/tenant/privacy-contact",
			map[string]any{"privacy_contact": "privacy@example.com"}, http.StatusOK)
		customer := decodeInto[idBody](t,
			doJSON(t, h, http.MethodPost, "/customers", customerBody(), []*http.Cookie{s.cashier}, nil))

		product := decodeInto[struct {
			Presentations []idBody `json:"presentations"`
		}](t, doJSON(t, h, http.MethodPost, "/products", map[string]any{
			"name": "Soap", "base_unit": "unit", "allow_negative_stock": true,
			"presentations": []map[string]any{{
				"name": "Unit", "conversion_factor": "1", "sale_price_cents": 200_000, "tax_type": "excluido", "tax_rate": "0",
			}},
		}, []*http.Cookie{s.owner}, nil))
		session := decodeInto[struct {
			OpenSession idBody `json:"open_session"`
		}](t, doJSON(t, h, http.MethodPost, "/cash-registers/"+s.registerID.String()+"/sessions",
			map[string]any{"opening_cash_cents": 0}, []*http.Cookie{s.owner}, nil))

		// Neither has a ledger yet, so nothing checks what the customer may spend.
		for _, method := range []string{"store_credit", "on_account"} {
			request(t, h, s.cashier, http.MethodPost, "/sales", map[string]any{
				"client_sale_id": uuid.New(), "session_id": session.OpenSession.ID, "customer_id": customer.ID,
				"items":    []map[string]any{{"presentation_id": product.Presentations[0].ID, "quantity": "2"}},
				"payments": []map[string]any{{"method": method, "amount_cents": 400_000}},
			}, http.StatusUnprocessableEntity)
		}

		requireNoStore(t, doJSON(t, h, http.MethodGet, "/sales", nil, []*http.Cookie{s.cashier}, nil))
		requireNoStore(t, doJSON(t, h, http.MethodPost, "/sales", map[string]any{}, []*http.Cookie{s.cashier}, nil))

		sale := decodeInto[struct {
			ID    uuid.UUID `json:"id"`
			Items []struct {
				Allocations []idBody `json:"allocations"`
			} `json:"items"`
		}](t, doJSON(t, h, http.MethodPost, "/sales", map[string]any{
			"client_sale_id": uuid.New(), "session_id": session.OpenSession.ID, "customer_id": customer.ID,
			"items":    []map[string]any{{"presentation_id": product.Presentations[0].ID, "quantity": "2"}},
			"payments": []map[string]any{{"method": "nequi", "amount_cents": 400_000, "reference_code": "N-1"}},
		}, []*http.Cookie{s.cashier}, nil))
		request(t, h, s.owner, http.MethodPost, "/sales/"+sale.ID.String()+"/returns", map[string]any{
			"id": uuid.New(), "session_id": session.OpenSession.ID, "kind": "return", "reason": "Did not like it",
			"items": []map[string]any{{
				"allocation_id": sale.Items[0].Allocations[0].ID, "quantity": "1", "destination": "restock",
			}},
			"refunds": []map[string]any{{"method": "nequi", "amount_cents": 200_000}},
		}, http.StatusCreated)

		rec := doJSON(t, h, http.MethodPost, "/customers/"+customer.ID.String()+"/export", nil, []*http.Cookie{s.admin}, nil)
		wantCode(t, rec, http.StatusOK)
		if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="cliente-`+customer.ID.String()+`.json"` {
			t.Errorf("Content-Disposition = %q", got)
		}
		export := decodeInto[map[string]any](t, rec)
		keys := jsonKeys(export)
		for _, k := range keys {
			if forbiddenInExport.MatchString(k) {
				t.Errorf("export has the key %q", k)
			}
		}
		// The walk only proves something if the export has every part.
		for _, want := range []string{"business", "customer", "history", "sales", "buyer", "items", "payments", "returns", "refunds", "reference"} {
			if !slices.Contains(keys, want) {
				t.Errorf("export lacks %q: %v", want, export)
			}
		}

		for role, cookie := range map[string]*http.Cookie{auth.RoleCashier: s.cashier, auth.RoleOwner: s.owner} {
			rec := doJSON(t, h, http.MethodGet, "/sales/"+sale.ID.String(), nil, []*http.Cookie{cookie}, nil)
			requireNoStore(t, rec)
			got := decodeInto[httpapi.SaleDetailBody](t, rec)
			if got.BuyerName == nil || (got.BuyerEmail == nil) != (role == auth.RoleCashier) || got.BuyerSuppressed {
				t.Errorf("%s: buyer name %v, email %v, suppressed %t", role, got.BuyerName, got.BuyerEmail, got.BuyerSuppressed)
			}
		}

		request(t, h, s.admin, http.MethodPost, "/customers/"+customer.ID.String()+"/suppress",
			map[string]any{"reason": "revoked", "confirm": true}, http.StatusNoContent)
		got := decodeInto[httpapi.SaleDetailBody](t,
			doJSON(t, h, http.MethodGet, "/sales/"+sale.ID.String(), nil, []*http.Cookie{s.owner}, nil))
		if !got.BuyerSuppressed || got.BuyerName != nil || got.BuyerEmail != nil {
			t.Errorf("sale after suppression: name %v, suppressed %t", got.BuyerName, got.BuyerSuppressed)
		}
	})
}
