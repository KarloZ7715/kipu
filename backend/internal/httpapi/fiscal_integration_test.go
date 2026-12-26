package httpapi

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

type fiscalHistory struct {
	CurrentID *uuid.UUID          `json:"current_id"`
	Items     []FiscalProfileBody `json:"items"`
}

// fiscalDay returns the Colombian date offset days from today.
func fiscalDay(offset int) string {
	return time.Now().In(time.FixedZone("COT", -5*3600)).AddDate(0, 0, offset).Format(time.DateOnly)
}

// fiscalChange returns a valid change with the given overrides; a nil value
// removes the field.
func fiscalChange(validFrom string, overrides map[string]any) map[string]any {
	body := map[string]any{
		"valid_from":           validFrom,
		"person_type":          "legal",
		"legal_name":           "Farmacia Nueva SAS",
		"tax_regime":           "responsable_iva",
		"is_simple_regime":     false,
		"rut_responsibilities": []string{"13", "48"},
		"invoicing_obligation": "obligated",
		"issuance_mode":        "internal",
	}
	maps.Copy(body, overrides)
	for k, v := range overrides {
		if v == nil {
			delete(body, k)
		}
	}
	return body
}

func (e *catalogTestEnv) fiscal(t *testing.T, method string, payload any, cookie *http.Cookie, want int) (fiscalHistory, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, jsonRequest(t, method, "/fiscal-profiles", payload, cookie))
	if rec.Code != want {
		t.Fatalf("%s /fiscal-profiles = %d, want %d; body=%s", method, rec.Code, want, rec.Body.String())
	}
	var h fiscalHistory
	if want < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return h, rec.Body.String()
}

func TestFiscalProfilesAreOwnerOnly(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)

	env.fiscal(t, http.MethodGet, nil, nil, http.StatusUnauthorized)
	env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(0), nil), nil, http.StatusUnauthorized)
	for _, role := range []string{auth.RoleAdmin, auth.RoleCashier, auth.RoleWarehouse} {
		env.fiscal(t, http.MethodGet, nil, cookies[role], http.StatusForbidden)
		env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(0), nil), cookies[role], http.StatusForbidden)
	}
	h, _ := env.fiscal(t, http.MethodGet, nil, cookies[auth.RoleOwner], http.StatusOK)
	if len(h.Items) != 1 {
		t.Fatalf("profiles = %d, want only the initial one", len(h.Items))
	}
}

func TestRegisterFiscalChanges(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]

	initial, _ := env.fiscal(t, http.MethodGet, nil, owner, http.StatusOK)
	first := initial.Items[0]
	if first.PersonType != nil || first.InvoicingObligation != "unknown" || first.CreatedByName != nil ||
		initial.CurrentID == nil || *initial.CurrentID != first.ID {
		t.Fatalf("initial history = %+v, want one unconfirmed current profile", initial)
	}

	// A future change is recorded but does not apply yet.
	future, _ := env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(1), map[string]any{"issuance_mode": "external"}), owner, http.StatusCreated)
	if len(future.Items) != 2 || *future.CurrentID != first.ID {
		t.Fatalf("history after a future change = %+v, want the first profile still current", future)
	}
	got := future.Items[0]
	if got.ValidFrom != fiscalDay(1) || got.PersonType == nil || *got.PersonType != "legal" ||
		got.LegalName != "Farmacia Nueva SAS" || got.TaxRegime != "responsable_iva" || got.IssuanceMode != "external" ||
		strings.Join(got.RUTResponsibilities, ",") != "13,48" || got.CreatedByName == nil {
		t.Errorf("future profile = %+v, want the submitted values and its author", got)
	}
	// The document is carried over, with its check digit computed.
	if got.DocumentNumber != "890903938" || got.VerificationDigit == nil || *got.VerificationDigit != 8 {
		t.Errorf("document = %s-%v, want 890903938-8", got.DocumentNumber, got.VerificationDigit)
	}

	// A change from today applies at once; the earlier profile is untouched.
	today, _ := env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(0), nil), owner, http.StatusCreated)
	if len(today.Items) != 3 || *today.CurrentID != today.Items[1].ID || today.Items[1].ValidFrom != fiscalDay(0) {
		t.Fatalf("history after today's change = %+v, want today's profile current", today)
	}
	if last := today.Items[2]; last.ID != first.ID || last.TaxRegime != "no_responsable" || last.PersonType != nil {
		t.Errorf("first profile = %+v, want it unchanged", last)
	}

	// Another tenant sees only its own history.
	other, _ := env.fiscal(t, http.MethodGet, nil, cookieB, http.StatusOK)
	if len(other.Items) != 1 || other.Items[0].LegalName != "Tenant B SAS" {
		t.Errorf("tenant B history = %+v, want only its own profile", other)
	}
}

func TestRegisterFiscalChangeRejections(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	env.fiscal(t, http.MethodPost, fiscalChange("2026-06-01", nil), owner, http.StatusCreated)

	tests := []struct {
		name      string
		validFrom string
		overrides map[string]any
		status    int
		location  string
	}{
		{"repeated start", "2026-06-01", nil, http.StatusConflict, "body.valid_from"},
		{"first profile's start", "2026-01-01", nil, http.StatusConflict, "body.valid_from"},
		{"before the first profile", "2025-12-31", nil, http.StatusUnprocessableEntity, "body.valid_from"},
		{"impossible date", "2026-02-30", nil, http.StatusUnprocessableEntity, "body.valid_from"},
		{"different person type", "2026-07-01", map[string]any{"person_type": "natural"}, http.StatusUnprocessableEntity, "body.person_type"},
		{"mistyped year", "2207-01-01", nil, http.StatusUnprocessableEntity, "body.valid_from"},
		{"dian is not available yet", "2026-07-01", map[string]any{"issuance_mode": "dian"}, http.StatusUnprocessableEntity, "body.issuance_mode"},
		{"NUL in the legal name", "2026-07-01", map[string]any{"legal_name": "Farmacia\x00"}, http.StatusUnprocessableEntity, "body.legal_name"},
		{"blank legal name", "2026-07-01", map[string]any{"legal_name": "  "}, http.StatusUnprocessableEntity, "body.legal_name"},
		{"missing person type", "2026-07-01", map[string]any{"person_type": nil}, http.StatusUnprocessableEntity, "person_type"},
		{"responsibility in invoice form", "2026-07-01", map[string]any{"rut_responsibilities": []string{"O-13"}}, http.StatusUnprocessableEntity, "rut_responsibilities"},
		{"repeated responsibility", "2026-07-01", map[string]any{"rut_responsibilities": []string{"13", "13"}}, http.StatusUnprocessableEntity, "rut_responsibilities"},
		{"another document", "2026-07-01", map[string]any{"document_number": "1"}, http.StatusUnprocessableEntity, "document_number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, body := env.fiscal(t, http.MethodPost, fiscalChange(tt.validFrom, tt.overrides), owner, tt.status)
			if !strings.Contains(body, tt.location) {
				t.Errorf("body = %s, want an error at %s", body, tt.location)
			}
		})
	}

	h, _ := env.fiscal(t, http.MethodGet, nil, owner, http.StatusOK)
	if len(h.Items) != 2 {
		t.Errorf("profiles after rejections = %d, want 2", len(h.Items))
	}
}
