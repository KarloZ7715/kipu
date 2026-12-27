package fiscal

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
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

func TestParseStart(t *testing.T) {
	today := day(t, "2026-12-26")
	for raw, ok := range map[string]bool{
		"2020-01-01": true, "2027-12-26": true, "2027-12-27": false, "2207-01-01": false, "2026-02-30": false, "": false,
	} {
		_, err := parseStart(raw, today)
		var ve *ValidationError
		if ok != (err == nil) || err != nil && (!errors.As(err, &ve) || ve.Field != "valid_from") {
			t.Errorf("parseStart(%q) error = %v, want ok = %t", raw, err, ok)
		}
	}
}

func TestSituationNormalize(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(s *Situation)
		field  string
	}{
		{"valid", func(*Situation) {}, ""},
		{"no responsibilities", func(s *Situation) { s.RUTResponsibilities = nil }, ""},
		{"longest name", func(s *Situation) { s.LegalName = strings.Repeat("ñ", 240) }, ""},
		{"blank name", func(s *Situation) { s.LegalName = " " }, "legal_name"},
		{"long name", func(s *Situation) { s.LegalName = strings.Repeat("ñ", 241) }, "legal_name"},
		{"NUL in name", func(s *Situation) { s.LegalName = "a\x00b" }, "legal_name"},
		{"invalid UTF-8 in name", func(s *Situation) { s.LegalName = "a\xff" }, "legal_name"},
		{"unknown person type", func(s *Situation) { s.PersonType = "other" }, "person_type"},
		{"unknown regime", func(s *Situation) { s.TaxRegime = "" }, "tax_regime"},
		{"unknown obligation", func(s *Situation) { s.InvoicingObligation = "maybe" }, "invoicing_obligation"},
		{"dian mode", func(s *Situation) { s.IssuanceMode = "dian" }, "issuance_mode"},
		{"invoice-form code", func(s *Situation) { s.RUTResponsibilities = []string{"O-48"} }, "rut_responsibilities"},
		{"repeated code", func(s *Situation) { s.RUTResponsibilities = []string{"48", "48"} }, "rut_responsibilities"},
		{"too many codes", func(s *Situation) { s.RUTResponsibilities = make([]string, 31) }, "rut_responsibilities"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Situation{
				PersonType: "legal", LegalName: "Farmacia SAS", TaxRegime: "responsable_iva",
				RUTResponsibilities: []string{"13", "48"}, InvoicingObligation: "obligated", IssuanceMode: "internal",
			}
			tt.mutate(&s)
			requireField(t, s.normalize(), tt.field)
			if tt.field == "" && s.RUTResponsibilities == nil {
				t.Error("responsibilities = nil, want an empty list")
			}
		})
	}
}

// requireField checks that err is a ValidationError at field, or nil when
// field is empty.
func requireField(t *testing.T, err error, field string) {
	t.Helper()
	var ve *ValidationError
	switch {
	case field == "" && err != nil:
		t.Fatalf("error = %v, want none", err)
	case field != "" && (!errors.As(err, &ve) || ve.Field != field):
		t.Fatalf("error = %v, want one at %s", err, field)
	}
}

func TestIdentityValidate(t *testing.T) {
	dv := func(d int16) *int16 { return &d }
	for name, tt := range map[string]struct {
		id    Identity
		field string
	}{
		"nit":                  {Identity{"legal", "nit", "890903938", dv(8)}, ""},
		"cc":                   {Identity{"natural", "cc", "1020304050", nil}, ""},
		"passport":             {Identity{"natural", "passport", "AB123", nil}, ""},
		"wrong check digit":    {Identity{"legal", "nit", "890903938", dv(7)}, "verification_digit"},
		"missing check digit":  {Identity{"legal", "nit", "890903938", nil}, "verification_digit"},
		"check digit on a cc":  {Identity{"natural", "cc", "1020304050", dv(1)}, "verification_digit"},
		"letters in a nit":     {Identity{"legal", "nit", "89090393A", dv(8)}, "document_number"},
		"check digit attached": {Identity{"legal", "nit", "890903938-8", dv(8)}, "document_number"},
		"nit too long":         {Identity{"legal", "nit", "1234567890123456", dv(8)}, "document_number"},
		"unknown document":     {Identity{"legal", "dni", "890903938", nil}, "document_type"},
		"unknown person type":  {Identity{"", "nit", "890903938", dv(8)}, "person_type"},
	} {
		t.Run(name, func(t *testing.T) { requireField(t, tt.id.validate(), tt.field) })
	}
}

func TestCurrentID(t *testing.T) {
	profiles := []Profile{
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

func TestSplitRevisions(t *testing.T) {
	rev := func(date string, revision int32) Profile {
		return Profile{ValidFrom: day(t, date), Revision: revision}
	}
	inForce, superseded := splitRevisions([]Profile{
		rev("2027-01-01", 1), rev("2026-06-01", 3), rev("2026-06-01", 2), rev("2026-06-01", 1), rev("2026-03-01", 2), rev("2026-03-01", 1),
	})
	describe := func(profiles []Profile) string {
		var parts []string
		for _, p := range profiles {
			parts = append(parts, fmt.Sprintf("%s#%d", p.ValidFrom.Time.Format(time.DateOnly), p.Revision))
		}
		return strings.Join(parts, " ")
	}
	if got, want := describe(inForce), "2027-01-01#1 2026-06-01#3 2026-03-01#2"; got != want {
		t.Errorf("in force = %s, want %s", got, want)
	}
	if got, want := describe(superseded), "2026-06-01#2 2026-06-01#1 2026-03-01#1"; got != want {
		t.Errorf("superseded = %s, want %s", got, want)
	}
}
