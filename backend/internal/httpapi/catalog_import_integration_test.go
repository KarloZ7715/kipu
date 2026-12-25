package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalogimport"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func seedDefaultLocation(t *testing.T, tx pgx.Tx, tenantID uuid.UUID) {
	t.Helper()
	err := database.WithTenant(t.Context(), tx, tenantID, func(inner pgx.Tx) error {
		_, err := store.New(inner).CreateLocation(t.Context(), store.CreateLocationParams{
			TenantID: tenantID,
			Name:     "Sede Principal",
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed location: %v", err)
	}
}

func multipartUploadRequest(t *testing.T, path, filename string, payload []byte, cookie *http.Cookie) *http.Request {
	t.Helper()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return req
}

func TestCatalogImportRoleMatrixAndTemplates(t *testing.T) {
	env, cookiesA, _ := setupCatalogTest(t)

	// Template downloads for owner and admin succeed; cashier/warehouse/anon rejected.
	for _, tc := range []struct {
		name   string
		cookie *http.Cookie
		want   int
	}{
		{"unauthenticated", nil, http.StatusUnauthorized},
		{"cashier", cookiesA[auth.RoleCashier], http.StatusForbidden},
		{"warehouse", cookiesA[auth.RoleWarehouse], http.StatusForbidden},
		{"admin", cookiesA[auth.RoleAdmin], http.StatusOK},
		{"owner", cookiesA[auth.RoleOwner], http.StatusOK},
	} {
		t.Run("template_"+tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/catalog/import/template?format=xlsx", nil)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			env.handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusOK {
				if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "spreadsheetml.sheet") {
					t.Fatalf("Content-Type = %q", ct)
				}
				if !bytes.HasPrefix(rec.Body.Bytes(), []byte{0x50, 0x4B, 0x03, 0x04}) {
					t.Fatal("response body is not a valid XLSX ZIP archive")
				}
			}
		})
	}

	// CSV template check.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/catalog/import/template?format=csv", nil)
	req.AddCookie(cookiesA[auth.RoleOwner])
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("CSV template status = %d, want 200", rec.Code)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("CSV template missing UTF-8 BOM")
	}

	// Cashier cannot call validate or commit.
	sampleCSV := []byte("Nombre;Unidad base;Precio venta;IVA\nTest;unit;1000;Excluido\n")
	for _, path := range []string{"/catalog/import/validate", "/catalog/import"} {
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, multipartUploadRequest(t, path, "test.csv", sampleCSV, cookiesA[auth.RoleCashier]))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("cashier %s status = %d, want 403", path, rec.Code)
		}
	}
}

func TestCatalogImportValidateCommitAndConflict(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)
	seedDefaultLocation(t, env.tx, env.tenantA)

	validCSV := []byte(
		"Nombre;Categoría;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial\n" +
			"Leche Entera 1L;Lácteos;unit;Unidad;1;7702000000001;4.200;Exento;3.100;20\n",
	)

	// 1. Validate returns 200 and valid=true.
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, multipartUploadRequest(t, "/catalog/import/validate", "cat.csv", validCSV, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusOK {
		t.Fatalf("validate status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var report ImportValidationBody
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if !report.Valid || report.Summary.Products != 1 || report.Summary.ProductsWithStock != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}

	// 2. Commit returns 201 and creates records.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, multipartUploadRequest(t, "/catalog/import", "cat.csv", validCSV, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusCreated {
		t.Fatalf("commit status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var commitRes ImportCommitBody
	if err := json.Unmarshal(rec.Body.Bytes(), &commitRes); err != nil {
		t.Fatalf("decode commit: %v", err)
	}
	if commitRes.CategoriesCreated != 1 || commitRes.ProductsCreated != 1 || commitRes.PresentationsCreated != 1 || commitRes.MovementsCreated != 1 || commitRes.BalancesCreated != 1 {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}

	// 3. Re-committing the same file returns 409 Conflict (idempotency guard).
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, multipartUploadRequest(t, "/catalog/import", "cat.csv", validCSV, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate commit status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	// 4. Tenant B has no stock location yet, so importing a file without stock succeeds
	//    even with the exact same barcode (proving tenant isolation).
	noStockCSV := []byte(
		"Nombre;Categoría;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial\n" +
			"Leche Entera 1L;Lácteos;unit;Unidad;1;7702000000001;4.200;Exento;;\n",
	)
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, multipartUploadRequest(t, "/catalog/import", "cat.csv", noStockCSV, cookieB))
	if rec.Code != http.StatusCreated {
		t.Fatalf("tenant B commit status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}

	// 5. Missing required headers returns 422.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, multipartUploadRequest(t, "/catalog/import/validate", "bad.csv", []byte("Nombre\nSolo\n"), cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing headers status = %d, want 422", rec.Code)
	}

	// 6. Oversized upload (> 5 MB) returns 413.
	tooBig := bytes.Repeat([]byte("a"), catalogimport.MaxFileSizeBytes+10)
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, multipartUploadRequest(t, "/catalog/import/validate", "big.csv", tooBig, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status = %d, want 413 (body=%s)", rec.Code, rec.Body.String())
	}
}
