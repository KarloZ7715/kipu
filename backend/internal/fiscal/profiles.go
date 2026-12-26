package fiscal

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	documentNIT = "nit"

	maxLegalName        = 240
	maxResponsibilities = 30

	pgUniqueViolation   = "23505"
	constraintValidFrom = "tenant_fiscal_profiles_valid_from_key"
)

// rutCode is a responsibility as printed on the RUT, such as 48. The O-48 form
// belongs to the electronic invoice XML and is built when issuing it.
var rutCode = regexp.MustCompile(`^[0-9]{2}$`)

var (
	// ErrNoPrincipal is returned when the context has no authenticated user.
	ErrNoPrincipal = errors.New("fiscal: no authenticated user in context")
	// ErrDuplicateStart is returned when a profile already starts on that date.
	ErrDuplicateStart = errors.New("fiscal: a profile already starts on that date")
)

// ValidationError reports an input field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "fiscal: " + e.Field + ": " + e.Message }

// History is every profile of a tenant, newest start date first.
type History struct {
	Profiles []store.ListFiscalProfilesRow
	// CurrentID is the profile in force today, or nil without profiles.
	CurrentID *uuid.UUID
}

// Change is a new fiscal situation. It has no document: a different NIT is a
// different business, so the document always comes from the existing profiles.
type Change struct {
	ValidFrom           string // YYYY-MM-DD
	PersonType          string
	LegalName           string
	TaxRegime           string
	IsSimpleRegime      bool
	RUTResponsibilities []string
	InvoicingObligation string
	IssuanceMode        string
}

// validate normalizes the change and returns its start date. It checks every
// rule that does not need the existing profiles, so callers other than the
// HTTP API get the same errors.
func (c *Change) validate(today pgtype.Date) (time.Time, error) {
	start, err := time.Parse(time.DateOnly, c.ValidFrom)
	if err != nil {
		return time.Time{}, &ValidationError{Field: "valid_from", Message: "must be a valid date (YYYY-MM-DD)"}
	}
	// Profiles cannot be deleted, so a mistyped year would stay forever.
	if start.After(today.Time.AddDate(1, 0, 0)) {
		return time.Time{}, &ValidationError{Field: "valid_from", Message: "must be within one year from today"}
	}

	c.LegalName = strings.TrimSpace(c.LegalName)
	switch {
	case c.LegalName == "":
		return time.Time{}, &ValidationError{Field: "legal_name", Message: "must not be blank"}
	case utf8.RuneCountInString(c.LegalName) > maxLegalName:
		return time.Time{}, &ValidationError{Field: "legal_name", Message: fmt.Sprintf("must have at most %d characters", maxLegalName)}
	case !utf8.ValidString(c.LegalName) || strings.ContainsFunc(c.LegalName, unicode.IsControl):
		return time.Time{}, &ValidationError{Field: "legal_name", Message: "must not contain control characters"}
	}

	for _, f := range []struct {
		field, value string
		allowed      []string
	}{
		{"person_type", c.PersonType, []string{"natural", "legal"}},
		{"tax_regime", c.TaxRegime, []string{"responsable_iva", "no_responsable"}},
		{"invoicing_obligation", c.InvoicingObligation, []string{"unknown", "not_obligated", "voluntary", "obligated"}},
		// Kipu cannot issue DIAN documents yet, so nobody can choose dian.
		{"issuance_mode", c.IssuanceMode, []string{"internal", "external"}},
	} {
		if !slices.Contains(f.allowed, f.value) {
			return time.Time{}, &ValidationError{Field: f.field, Message: "must be one of: " + strings.Join(f.allowed, ", ")}
		}
	}

	if len(c.RUTResponsibilities) > maxResponsibilities {
		return time.Time{}, &ValidationError{Field: "rut_responsibilities", Message: fmt.Sprintf("must have at most %d codes", maxResponsibilities)}
	}
	seen := make(map[string]bool, len(c.RUTResponsibilities))
	for _, code := range c.RUTResponsibilities {
		if !rutCode.MatchString(code) || seen[code] {
			return time.Time{}, &ValidationError{Field: "rut_responsibilities", Message: "must be distinct two-digit RUT codes"}
		}
		seen[code] = true
	}
	return start, nil
}

// ListProfiles returns the fiscal history of tenantID.
func ListProfiles(ctx context.Context, db database.Beginner, tenantID uuid.UUID) (History, error) {
	var h History
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		h, err = loadHistory(ctx, tx, tenantID)
		return err
	})
	return h, err
}

func loadHistory(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (History, error) {
	profiles, err := store.New(tx).ListFiscalProfiles(ctx, tenantID)
	if err != nil {
		return History{}, fmt.Errorf("fiscal: list profiles: %w", err)
	}
	return History{Profiles: profiles, CurrentID: currentID(profiles, DateOf(time.Now()))}, nil
}

// currentID applies the rule of GetFiscalProfileOn to profiles already loaded
// newest first, so the history and its current profile come from one query.
func currentID(profiles []store.ListFiscalProfilesRow, today pgtype.Date) *uuid.UUID {
	if len(profiles) == 0 {
		return nil
	}
	for _, p := range profiles {
		if !p.ValidFrom.Time.After(today.Time) {
			return &p.ID
		}
	}
	return &profiles[len(profiles)-1].ID
}

// RegisterChange adds a profile for the principal's tenant and returns the
// updated history. Existing profiles are never modified.
func RegisterChange(ctx context.Context, db database.Beginner, in Change) (History, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return History{}, ErrNoPrincipal
	}

	start, err := in.validate(DateOf(time.Now()))
	if err != nil {
		return History{}, err
	}

	var h History
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Two changes at once must not confirm different person types.
		if _, err := q.LockTenant(ctx, principal.TenantID); err != nil {
			return fmt.Errorf("fiscal: lock tenant: %w", err)
		}
		profiles, err := q.ListFiscalProfiles(ctx, principal.TenantID)
		if err != nil {
			return fmt.Errorf("fiscal: list profiles: %w", err)
		}
		if len(profiles) == 0 {
			return ErrNoProfile
		}

		first := profiles[len(profiles)-1]
		if start.Before(first.ValidFrom.Time) {
			return &ValidationError{
				Field:   "valid_from",
				Message: "must be after the first profile, which starts on " + first.ValidFrom.Time.Format(time.DateOnly),
			}
		}
		for _, p := range profiles {
			if p.PersonType != nil && *p.PersonType != in.PersonType {
				return &ValidationError{
					Field:   "person_type",
					Message: "cannot change once confirmed: a different person type is a different NIT and needs a new business",
				}
			}
		}

		latest := profiles[0]
		responsibilities := in.RUTResponsibilities
		if responsibilities == nil {
			responsibilities = []string{}
		}
		if _, err := q.CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
			TenantID:            principal.TenantID,
			ValidFrom:           pgtype.Date{Time: start, Valid: true},
			PersonType:          &in.PersonType,
			DocumentType:        latest.DocumentType,
			DocumentNumber:      latest.DocumentNumber,
			VerificationDigit:   verificationDigit(latest),
			LegalName:           in.LegalName,
			TaxRegime:           in.TaxRegime,
			IsSimpleRegime:      in.IsSimpleRegime,
			RutResponsibilities: responsibilities,
			InvoicingObligation: in.InvoicingObligation,
			IssuanceMode:        in.IssuanceMode,
			CreatedBy:           &principal.UserID,
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == constraintValidFrom {
				return ErrDuplicateStart
			}
			return fmt.Errorf("fiscal: create profile: %w", err)
		}

		h, err = loadHistory(ctx, tx, principal.TenantID)
		return err
	})
	if err != nil {
		return History{}, err
	}
	return h, nil
}

// verificationDigit keeps the recorded check digit, or computes it for a
// numeric NIT that has none.
func verificationDigit(p store.ListFiscalProfilesRow) *int16 {
	if p.VerificationDigit != nil || p.DocumentType != documentNIT {
		return p.VerificationDigit
	}
	dv, ok := CheckDigit(p.DocumentNumber)
	if !ok {
		return nil
	}
	return &dv
}

// checkDigitWeights are DIAN's factors for the check digit, from the rightmost
// digit of the NIT.
var checkDigitWeights = [...]int{3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71}

// CheckDigit returns DIAN's check digit (DV) for a NIT of 1 to 15 digits, and
// false for anything else.
func CheckDigit(nit string) (int16, bool) {
	if nit == "" || len(nit) > len(checkDigitWeights) {
		return 0, false
	}
	sum := 0
	for i := range len(nit) {
		c := nit[len(nit)-1-i]
		if c < '0' || c > '9' {
			return 0, false
		}
		sum += int(c-'0') * checkDigitWeights[i]
	}
	rem := sum % 11
	if rem > 1 {
		rem = 11 - rem
	}
	return int16(rem), true //nolint:gosec // G115: rem is between 0 and 9.
}
