package fiscal

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func TestDateOfUsesColombianCalendar(t *testing.T) {
	tests := map[string]string{
		"2026-12-26T04:59:59Z":      "2026-12-25",
		"2026-12-26T05:00:00Z":      "2026-12-26",
		"2027-01-01T03:00:00Z":      "2026-12-31",
		"2026-12-26T00:00:00-05:00": "2026-12-26",
	}
	for instant, want := range tests {
		at, err := time.Parse(time.RFC3339, instant)
		if err != nil {
			t.Fatal(err)
		}
		got := DateOf(at)
		if !got.Valid || got.Time.Format(time.DateOnly) != want {
			t.Errorf("DateOf(%s) = %v, want %s", instant, got, want)
		}
	}
}

func TestProfileOnRequiresFiniteDate(t *testing.T) {
	for name, d := range map[string]pgtype.Date{
		"null":     {},
		"infinity": {InfinityModifier: pgtype.Infinity, Valid: true},
	} {
		// A nil tx proves the date is rejected before any query runs.
		if _, err := ProfileOn(t.Context(), nil, uuid.New(), d); err == nil {
			t.Errorf("%s date accepted, want an error", name)
		}
	}
}

func TestCheckDigit(t *testing.T) {
	// Public NITs: Bancolombia, DIAN, Ecopetrol, Banco de Bogotá.
	for nit, want := range map[string]int16{
		"890903938": 8, "800197268": 4, "899999068": 1, "860002964": 4,
		// Remainders 0, 1, and 2, where the rule changes.
		"0": 0, "4": 1, "8": 9,
	} {
		if got, ok := CheckDigit(nit); !ok || got != want {
			t.Errorf("CheckDigit(%s) = %d, %t; want %d", nit, got, ok, want)
		}
	}
	for _, nit := range []string{"", "X-12", "900.123", "1234567890123456"} {
		if got, ok := CheckDigit(nit); ok {
			t.Errorf("CheckDigit(%q) = %d, want it rejected", nit, got)
		}
	}
}

func day(t *testing.T, s string) pgtype.Date {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return pgtype.Date{Time: d, Valid: true}
}

func TestChangeValidation(t *testing.T) {
	today := day(t, "2026-12-26")
	tests := []struct {
		name   string
		mutate func(c *Change)
		field  string
	}{
		{"valid", func(*Change) {}, ""},
		{"in the past", func(c *Change) { c.ValidFrom = "2020-01-01" }, ""},
		{"one year ahead", func(c *Change) { c.ValidFrom = "2027-12-26" }, ""},
		{"no responsibilities", func(c *Change) { c.RUTResponsibilities = nil }, ""},
		{"longest name", func(c *Change) { c.LegalName = strings.Repeat("ñ", 240) }, ""},
		{"over one year ahead", func(c *Change) { c.ValidFrom = "2027-12-27" }, "valid_from"},
		{"impossible date", func(c *Change) { c.ValidFrom = "2026-02-30" }, "valid_from"},
		{"blank name", func(c *Change) { c.LegalName = " " }, "legal_name"},
		{"long name", func(c *Change) { c.LegalName = strings.Repeat("ñ", 241) }, "legal_name"},
		{"NUL in name", func(c *Change) { c.LegalName = "a\x00b" }, "legal_name"},
		{"invalid UTF-8 in name", func(c *Change) { c.LegalName = "a\xff" }, "legal_name"},
		{"unknown person type", func(c *Change) { c.PersonType = "other" }, "person_type"},
		{"unknown regime", func(c *Change) { c.TaxRegime = "" }, "tax_regime"},
		{"unknown obligation", func(c *Change) { c.InvoicingObligation = "maybe" }, "invoicing_obligation"},
		{"dian mode", func(c *Change) { c.IssuanceMode = "dian" }, "issuance_mode"},
		{"invoice-form code", func(c *Change) { c.RUTResponsibilities = []string{"O-48"} }, "rut_responsibilities"},
		{"repeated code", func(c *Change) { c.RUTResponsibilities = []string{"48", "48"} }, "rut_responsibilities"},
		{"too many codes", func(c *Change) { c.RUTResponsibilities = make([]string, 31) }, "rut_responsibilities"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Change{
				ValidFrom: "2026-12-26", PersonType: "legal", LegalName: "Farmacia SAS", TaxRegime: "responsable_iva",
				RUTResponsibilities: []string{"13", "48"}, InvoicingObligation: "obligated", IssuanceMode: "internal",
			}
			tt.mutate(&c)
			_, err := c.validate(today)
			var ve *ValidationError
			switch {
			case tt.field == "" && err != nil:
				t.Fatalf("error = %v, want none", err)
			case tt.field != "" && (!errors.As(err, &ve) || ve.Field != tt.field):
				t.Fatalf("error = %v, want one at %s", err, tt.field)
			}
		})
	}
}

func TestCurrentID(t *testing.T) {
	profiles := []store.ListFiscalProfilesRow{
		{ID: uuid.New(), ValidFrom: day(t, "2027-01-01")},
		{ID: uuid.New(), ValidFrom: day(t, "2026-06-01")},
		{ID: uuid.New(), ValidFrom: day(t, "2026-03-01")},
	}
	for today, want := range map[string]int{"2027-01-01": 0, "2026-12-31": 1, "2026-06-01": 1, "2026-05-31": 2, "2025-01-01": 2} {
		if got := currentID(profiles, day(t, today)); got == nil || *got != profiles[want].ID {
			t.Errorf("currentID(%s) = %v, want profile %d", today, got, want)
		}
	}
	if got := currentID(nil, day(t, "2026-01-01")); got != nil {
		t.Errorf("currentID(no profiles) = %v, want nil", got)
	}
}
