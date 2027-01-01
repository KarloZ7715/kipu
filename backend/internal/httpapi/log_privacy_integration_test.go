package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/customers"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
)

// faultyDB fails like a broken database whose errors quote row values.
type faultyDB struct {
	auth.DB
	// allow is how many transactions still open once fault is set.
	allow int
	fault string // "", "error", or "panic"
}

func (db *faultyDB) Begin(ctx context.Context) (pgx.Tx, error) {
	if db.fault != "" {
		if db.allow == 0 {
			if db.fault == "panic" {
				panic(allMarkers)
			}
			return nil, errors.New(allMarkers)
		}
		db.allow--
	}
	return db.DB.Begin(ctx)
}

// TestRequestsDoNotLogPersonalData runs the requests that carry personal data
// and purchased products, successful and rejected, and reads every log.
func TestRequestsDoNotLogPersonalData(t *testing.T) {
	pool := appPool(t)
	logs := captureLogs(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		dv, ok := fiscal.CheckDigit(markerDoc)
		if !ok {
			t.Fatalf("no check digit for %q", markerDoc)
		}
		business, err := signup.CreateBusiness(ctx, tx, signup.Input{
			Fiscal: fiscal.FirstProfile{
				DocumentType:      "nit",
				DocumentNumber:    markerDoc,
				VerificationDigit: &dv,
				LegalName:         markerName + " SAS",
				TaxRegime:         "no_responsable",
			},
			OwnerName:  markerName,
			OwnerEmail: markerEmail,
		})
		if err != nil {
			t.Fatalf("create business: %v", err)
		}

		db := &faultyDB{DB: tx}
		srv := logServer(t, httpapi.New(db, auth.NewSessionManager(scs.New().Store, false)))
		client := srv.Client()
		client.Jar, err = cookiejar.New(nil)
		if err != nil {
			t.Fatalf("cookie jar: %v", err)
		}

		// call sends body as JSON, checks the status, and decodes the response
		// into out when it is not nil.
		call := func(method, path string, body any, want int, out any) {
			t.Helper()
			var encoded []byte
			if body != nil {
				if encoded, err = json.Marshal(body); err != nil {
					t.Fatalf("encode body: %v", err)
				}
			}
			status, data := send(t, client, method, srv.URL+path, string(encoded))
			if status != want {
				t.Fatalf("%s %s = %d, want %d (body=%s)", method, path, status, want, data)
			}
			if out != nil {
				if err := json.Unmarshal([]byte(data), out); err != nil {
					t.Fatalf("decode %s %s: %v", method, path, err)
				}
			}
		}
		type object = map[string]any

		password := markerSecret + "-password"
		call(http.MethodPost, "/auth/password-setup",
			object{"email": markerEmail, "token": business.Setup.Token, "password": password}, http.StatusNoContent, nil)
		call(http.MethodPost, "/auth/login",
			object{"email": "unknown-" + markerEmail, "password": password}, http.StatusUnauthorized, nil)
		call(http.MethodPost, "/auth/login",
			object{"email": markerEmail, "password": markerSecret}, http.StatusUnauthorized, nil)
		call(http.MethodPost, "/auth/login",
			object{"email": markerEmail, "password": password}, http.StatusOK, nil)

		supplier := object{
			"name": markerName, "nit": markerDoc, "contact_name": markerName,
			"email": markerEmail, "phone": markerDoc, "address": markerName,
		}
		call(http.MethodPost, "/suppliers", supplier, http.StatusCreated, nil)
		call(http.MethodPost, "/suppliers", supplier, http.StatusConflict, nil)
		for _, marker := range []string{markerName, markerDoc, markerEmail} {
			call(http.MethodGet, "/suppliers?q="+marker, nil, http.StatusOK, nil)
		}

		var product struct {
			Presentations []struct {
				ID uuid.UUID `json:"id"`
			} `json:"presentations"`
		}
		productBody := object{
			"name": markerProduct, "base_unit": "unit", "allow_negative_stock": true,
			"presentations": []object{{
				"name": markerProduct, "conversion_factor": "1", "barcode": markerDoc,
				"sale_price_cents": 200_000, "tax_type": "excluido", "tax_rate": "0",
			}},
		}
		call(http.MethodPost, "/products", productBody, http.StatusCreated, &product)
		call(http.MethodPost, "/products", productBody, http.StatusConflict, nil)
		call(http.MethodGet, "/products?q="+markerProduct, nil, http.StatusOK, nil)
		call(http.MethodGet, "/catalog/search?q="+markerProduct, nil, http.StatusOK, nil)

		var registers struct {
			Items []struct {
				ID          uuid.UUID `json:"id"`
				OpenSession *struct {
					ID uuid.UUID `json:"id"`
				} `json:"open_session"`
			} `json:"items"`
		}
		call(http.MethodGet, "/cash-registers", nil, http.StatusOK, &registers)
		registerID := registers.Items[0].ID
		call(http.MethodPost, "/cash-registers/"+registerID.String()+"/sessions",
			object{"opening_cash_cents": 0}, http.StatusCreated, nil)
		call(http.MethodGet, "/cash-registers", nil, http.StatusOK, &registers)

		person := func(docType, version string) object {
			return object{
				"document_type": docType, "document_number": markerDoc, "name": markerName, "email": markerEmail,
				"data_basis": "consent", "data_purpose": "invoicing", "policy_version": version,
			}
		}
		version := customers.CurrentCustomerNoticeVersion
		call(http.MethodPost, "/customers", person("cc", version), http.StatusConflict, nil)
		call(http.MethodPut, "/tenant/privacy-contact", object{"privacy_contact": markerEmail}, http.StatusOK, nil)
		call(http.MethodGet, "/customers/privacy-notice", nil, http.StatusOK, nil)
		var customer struct {
			ID uuid.UUID `json:"id"`
		}
		call(http.MethodPost, "/customers", person("cc", version), http.StatusCreated, &customer)
		call(http.MethodPost, "/customers", person("cc", version), http.StatusConflict, nil)
		call(http.MethodPost, "/customers", person("cc", "2000-01-v1"), http.StatusConflict, nil)
		call(http.MethodPost, "/customers", person(markerName, version), http.StatusUnprocessableEntity, nil)
		customerPath := "/customers/" + customer.ID.String()
		call(http.MethodPost, "/customers/lookup",
			object{"document_type": "cc", "document_number": markerDoc}, http.StatusOK, nil)
		call(http.MethodPost, "/customers/lookup",
			object{"document_type": "ce", "document_number": markerDoc}, http.StatusNotFound, nil)
		call(http.MethodPost, "/customers/lookup",
			object{"document_type": "cc", "document_number": markerName + "!"}, http.StatusUnprocessableEntity, nil)
		for _, marker := range []string{markerName, markerDoc} {
			call(http.MethodPost, "/customers/search", object{"q": marker}, http.StatusOK, nil)
		}
		call(http.MethodPatch, customerPath, object{"name": markerName + " " + markerName}, http.StatusOK, nil)
		call(http.MethodPatch, customerPath, object{"email": markerName}, http.StatusUnprocessableEntity, nil)
		call(http.MethodGet, customerPath, nil, http.StatusOK, nil)

		sale := func(clientSaleID uuid.UUID, paid int) object {
			return object{
				"client_sale_id": clientSaleID,
				"session_id":     registers.Items[0].OpenSession.ID,
				"customer_id":    customer.ID,
				"items":          []object{{"presentation_id": product.Presentations[0].ID, "quantity": "1"}},
				"payments":       []object{{"method": "nequi", "amount_cents": paid, "reference_code": markerDoc}},
			}
		}
		saleID := uuid.New()
		var created struct {
			ID uuid.UUID `json:"id"`
		}
		call(http.MethodPost, "/sales", sale(saleID, 200_000), http.StatusCreated, &created)
		// The same ID with another payload, then payments that do not add up.
		call(http.MethodPost, "/sales", sale(saleID, 100_000), http.StatusConflict, nil)
		call(http.MethodPost, "/sales", sale(uuid.New(), 100_000), http.StatusUnprocessableEntity, nil)
		call(http.MethodGet, "/sales/"+created.ID.String(), nil, http.StatusOK, nil)
		call(http.MethodPost, customerPath+"/export", nil, http.StatusOK, nil)
		call(http.MethodPost, "/suppliers",
			object{"name": strings.Repeat(markerName, 20)}, http.StatusUnprocessableEntity, nil)
		call(http.MethodGet, "/suppliers?limit="+markerDoc, nil, http.StatusUnprocessableEntity, nil)

		// The session check opens the one transaction each request is allowed.
		db.fault, db.allow = "error", 1
		call(http.MethodGet, "/suppliers?q="+markerName, nil, http.StatusInternalServerError, nil)
		db.allow = 1
		call(http.MethodPost, "/sales", sale(uuid.New(), 200_000), http.StatusInternalServerError, nil)
		db.allow = 1
		call(http.MethodPost, "/customers", person("ce", version), http.StatusInternalServerError, nil)
		db.allow = 1
		call(http.MethodPost, customerPath+"/export", nil, http.StatusInternalServerError, nil)
		db.fault = ""
		call(http.MethodPost, customerPath+"/suppress",
			object{"reason": "requested", "confirm": true}, http.StatusNoContent, nil)
		call(http.MethodGet, customerPath, nil, http.StatusNotFound, nil)
		db.fault, db.allow = "panic", 1
		if status, _ := send(t, client, http.MethodGet, srv.URL+"/suppliers?q="+markerName, ""); status != 0 {
			t.Fatalf("status of a panicking request = %d, want a closed connection", status)
		}
		srv.Close()
	})

	got := logs()
	if !strings.Contains(got, "http handler panicked") {
		t.Errorf("logs do not report the panic:\n%s", got)
	}
	assertNoMarkers(t, got)
}
