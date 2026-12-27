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
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

type fiscalHistory struct {
	CurrentID  *uuid.UUID          `json:"current_id"`
	Items      []FiscalProfileBody `json:"items"`
	Superseded []FiscalProfileBody `json:"superseded"`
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

// fiscalCorrection returns fiscalChange's data with a person type instead of a
// start date.
func fiscalCorrection(overrides map[string]any) map[string]any {
	body := fiscalChange("", map[string]any{"person_type": "legal"})
	delete(body, "valid_from")
	maps.Copy(body, overrides)
	for k, v := range overrides {
		if v == nil {
			delete(body, k)
		}
	}
	return body
}

// confirmFiscal confirms the only profile of the cookie's tenant, keeping its
// other data, so changes can be registered.
func (e *catalogTestEnv) confirmFiscal(t *testing.T, personType string, cookie *http.Cookie) FiscalProfileBody {
	t.Helper()
	h, _ := e.fiscal(t, http.MethodGet, nil, cookie, http.StatusOK)
	p := h.Items[0]
	h, _ = e.fiscalAt(t, http.MethodPost, "/"+p.ID.String()+"/corrections", map[string]any{
		"person_type": personType, "legal_name": p.LegalName, "tax_regime": p.TaxRegime,
		"is_simple_regime": p.IsSimpleRegime, "rut_responsibilities": p.RUTResponsibilities,
		"invoicing_obligation": p.InvoicingObligation, "issuance_mode": p.IssuanceMode,
	}, cookie, http.StatusCreated)
	return h.Items[0]
}

func fiscalIdentity(overrides map[string]any) map[string]any {
	body := map[string]any{
		"person_type": "legal", "document_type": "nit", "document_number": "800197268", "verification_digit": 4,
		"reason": "Mistyped at signup",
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
	return e.fiscalAt(t, method, "", payload, cookie, want)
}

func (e *catalogTestEnv) fiscalAt(t *testing.T, method, subpath string, payload any, cookie *http.Cookie, want int) (fiscalHistory, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, jsonRequest(t, method, "/fiscal-profiles"+subpath, payload, cookie))
	if rec.Code != want {
		t.Fatalf("%s /fiscal-profiles%s = %d, want %d; body=%s", method, subpath, rec.Code, want, rec.Body.String())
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
	env.fiscalAt(t, http.MethodPost, "/"+uuid.NewString()+"/corrections", fiscalCorrection(nil), nil, http.StatusUnauthorized)
	env.fiscalAt(t, http.MethodPost, "/identity-corrections", fiscalIdentity(nil), nil, http.StatusUnauthorized)
	for _, role := range []string{auth.RoleAdmin, auth.RoleCashier, auth.RoleWarehouse} {
		env.fiscal(t, http.MethodGet, nil, cookies[role], http.StatusForbidden)
		env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(0), nil), cookies[role], http.StatusForbidden)
		env.fiscalAt(t, http.MethodPost, "/"+uuid.NewString()+"/corrections", fiscalCorrection(nil), cookies[role], http.StatusForbidden)
		env.fiscalAt(t, http.MethodPost, "/identity-corrections", fiscalIdentity(nil), cookies[role], http.StatusForbidden)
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

	// Changes wait until the person type is confirmed.
	env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(1), nil), owner, http.StatusConflict)
	first = env.confirmFiscal(t, "legal", owner)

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
	if last := today.Items[2]; last.ID != first.ID || last.TaxRegime != "no_responsable" {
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
	env.confirmFiscal(t, "legal", owner)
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
		{"a person type", "2026-07-01", map[string]any{"person_type": "natural"}, http.StatusUnprocessableEntity, "person_type"},
		{"mistyped year", "2207-01-01", nil, http.StatusUnprocessableEntity, "body.valid_from"},
		{"dian is not available yet", "2026-07-01", map[string]any{"issuance_mode": "dian"}, http.StatusUnprocessableEntity, "body.issuance_mode"},
		{"NUL in the legal name", "2026-07-01", map[string]any{"legal_name": "Farmacia\x00"}, http.StatusUnprocessableEntity, "body.legal_name"},
		{"blank legal name", "2026-07-01", map[string]any{"legal_name": "  "}, http.StatusUnprocessableEntity, "body.legal_name"},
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

func TestCorrectFiscalProfile(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	initial, _ := env.fiscal(t, http.MethodGet, nil, owner, http.StatusOK)
	first := initial.Items[0]
	if first.Revision != 1 || len(initial.Superseded) != 0 {
		t.Fatalf("initial history = %+v, want one original profile", initial)
	}
	correct := func(id uuid.UUID, overrides map[string]any, cookie *http.Cookie, want int) fiscalHistory {
		h, _ := env.fiscalAt(t, http.MethodPost, "/"+id.String()+"/corrections", fiscalCorrection(overrides), cookie, want)
		return h
	}

	// The first confirmation keeps the start date and the document.
	confirmed := correct(first.ID, nil, owner, http.StatusCreated)
	got := confirmed.Items[0]
	if len(confirmed.Items) != 1 || got.Revision != 2 || got.ValidFrom != first.ValidFrom || got.PersonType == nil ||
		*got.PersonType != "legal" || got.TaxRegime != "responsable_iva" || got.DocumentNumber != first.DocumentNumber ||
		got.VerificationDigit == nil || *got.VerificationDigit != 8 || got.CreatedByName == nil || got.CorrectionReason != nil ||
		*confirmed.CurrentID != got.ID {
		t.Fatalf("confirmed history = %+v, want revision 2 of the first profile in force", confirmed)
	}
	if len(confirmed.Superseded) != 1 || confirmed.Superseded[0].ID != first.ID || confirmed.Superseded[0].TaxRegime != "no_responsable" {
		t.Errorf("superseded = %+v, want the original unchanged", confirmed.Superseded)
	}

	// A scheduled profile can be corrected without touching the current one.
	scheduled, _ := env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(30), nil), owner, http.StatusCreated)
	fixed := correct(scheduled.Items[0].ID, map[string]any{"legal_name": "Fixed SAS", "rut_responsibilities": []string{}}, owner, http.StatusCreated)
	if len(fixed.Items) != 2 || fixed.Items[0].Revision != 2 || fixed.Items[0].LegalName != "Fixed SAS" ||
		fixed.Items[0].ValidFrom != fiscalDay(30) || fixed.Items[1].ID != got.ID || *fixed.CurrentID != got.ID {
		t.Fatalf("history = %+v, want only the scheduled profile revised", fixed)
	}

	// Repeating the same correction changes nothing; old revisions are stale.
	repeated := correct(fixed.Items[0].ID, map[string]any{"legal_name": "Fixed SAS", "rut_responsibilities": []string{}}, owner, http.StatusCreated)
	if repeated.Items[0].ID != fixed.Items[0].ID || len(repeated.Superseded) != len(fixed.Superseded) {
		t.Errorf("history = %+v, want it unchanged", repeated)
	}
	correct(first.ID, nil, owner, http.StatusConflict)
	correct(uuid.New(), nil, owner, http.StatusNotFound)
	correct(got.ID, nil, cookieB, http.StatusNotFound)
	correct(got.ID, map[string]any{"person_type": "natural"}, owner, http.StatusUnprocessableEntity)
	correct(got.ID, map[string]any{"person_type": nil}, owner, http.StatusUnprocessableEntity)
	correct(got.ID, map[string]any{"valid_from": fiscalDay(1)}, owner, http.StatusUnprocessableEntity)

	// The date is still taken for a new change.
	env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(30), nil), owner, http.StatusConflict)
}

func TestConfirmingPersonTypeAppliesToTheWholeHistory(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	// The API no longer creates several unconfirmed profiles, but they may exist.
	if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(env.ctx, `INSERT INTO tenant_fiscal_profiles (tenant_id, valid_from, document_type, document_number, legal_name, tax_regime)
			VALUES ($1, '2026-06-01', 'nit', '890903938', 'Second', 'no_responsable')`, env.tenantA)
		return err
	}); err != nil {
		t.Fatalf("insert profile: %v", err)
	}
	h, _ := env.fiscal(t, http.MethodGet, nil, owner, http.StatusOK)

	h, _ = env.fiscalAt(t, http.MethodPost, "/"+h.Items[0].ID.String()+"/corrections",
		fiscalCorrection(map[string]any{"legal_name": "Other SAS"}), owner, http.StatusCreated)
	first := h.Items[1]
	if first.PersonType == nil || *first.PersonType != "legal" || first.Revision != 2 ||
		first.LegalName != "Tenant A SAS" || first.TaxRegime != "no_responsable" {
		t.Errorf("first profile = %+v, want only its person type filled in", first)
	}
}

func TestCorrectFiscalIdentity(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	env.confirmFiscal(t, "natural", owner)
	env.fiscal(t, http.MethodPost, fiscalChange("2026-06-01", nil), owner, http.StatusCreated)
	before, _ := env.fiscal(t, http.MethodPost, fiscalChange(fiscalDay(30), nil), owner, http.StatusCreated)

	correct := func(overrides map[string]any, want int, location string) fiscalHistory {
		t.Helper()
		h, body := env.fiscalAt(t, http.MethodPost, "/identity-corrections", fiscalIdentity(overrides), owner, want)
		if !strings.Contains(body, location) {
			t.Errorf("body = %s, want an error at %s", body, location)
		}
		return h
	}
	correct(map[string]any{"verification_digit": 5}, http.StatusUnprocessableEntity, "body.verification_digit")
	correct(map[string]any{"verification_digit": nil}, http.StatusUnprocessableEntity, "body.verification_digit")
	correct(map[string]any{"document_type": "cc"}, http.StatusUnprocessableEntity, "body.verification_digit")
	correct(map[string]any{"document_number": "800.197.268"}, http.StatusUnprocessableEntity, "body.document_number")
	correct(map[string]any{"reason": "  "}, http.StatusUnprocessableEntity, "body.reason")
	correct(map[string]any{"reason": nil}, http.StatusUnprocessableEntity, "reason")

	// Every profile, past, current, and scheduled, gets the new identity only.
	after := correct(nil, http.StatusCreated, "")
	if len(after.Items) != 3 || len(after.Superseded) != len(before.Superseded)+3 {
		t.Fatalf("history = %+v, want three profiles and three more superseded", after)
	}
	for i, p := range after.Items {
		old := before.Items[i]
		if p.Revision != old.Revision+1 || p.DocumentNumber != "800197268" || *p.VerificationDigit != 4 || *p.PersonType != "legal" ||
			p.CorrectionReason == nil || *p.CorrectionReason != "Mistyped at signup" {
			t.Errorf("profile = %+v, want the corrected identity and its reason", p)
		}
		if p.ValidFrom != old.ValidFrom || p.LegalName != old.LegalName || p.TaxRegime != old.TaxRegime ||
			p.InvoicingObligation != old.InvoicingObligation || p.IssuanceMode != old.IssuanceMode ||
			strings.Join(p.RUTResponsibilities, ",") != strings.Join(old.RUTResponsibilities, ",") {
			t.Errorf("profile = %+v, want the rest as in %+v", p, old)
		}
	}
	if again := correct(nil, http.StatusCreated, ""); len(again.Superseded) != len(after.Superseded) {
		t.Errorf("superseded after repeating = %d, want %d", len(again.Superseded), len(after.Superseded))
	}

	// A cédula replaces the NIT and drops its check digit.
	cc := correct(map[string]any{"person_type": "natural", "document_type": "cc", "document_number": "1020304050", "verification_digit": nil}, http.StatusCreated, "")
	if p := cc.Items[0]; p.DocumentType != "cc" || p.VerificationDigit != nil || p.Revision != 3 {
		t.Errorf("profile = %+v, want a cc without check digit", p)
	}

	if other, _ := env.fiscal(t, http.MethodGet, nil, cookieB, http.StatusOK); other.Items[0].Revision != 1 {
		t.Errorf("tenant B profile = %+v, want it untouched", other.Items[0])
	}
}
