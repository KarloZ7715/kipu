package fiscal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	documentNIT       = "nit"
	obligationUnknown = "unknown"
	issuanceDIAN      = "dian"

	pgUniqueViolation   = "23505"
	constraintValidFrom = "tenant_fiscal_profiles_valid_from_key"
)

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
	h := History{Profiles: profiles}
	current, err := ProfileOn(ctx, tx, tenantID, DateOf(time.Now()))
	switch {
	case errors.Is(err, ErrNoProfile):
	case err != nil:
		return History{}, err
	default:
		h.CurrentID = &current.ID
	}
	return h, nil
}

// RegisterChange adds a profile for the principal's tenant and returns the
// updated history. Existing profiles are never modified.
func RegisterChange(ctx context.Context, db database.Beginner, in Change) (History, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return History{}, ErrNoPrincipal
	}

	start, err := time.Parse(time.DateOnly, in.ValidFrom)
	if err != nil {
		return History{}, &ValidationError{Field: "valid_from", Message: "must be a valid date (YYYY-MM-DD)"}
	}
	in.LegalName = strings.TrimSpace(in.LegalName)
	if in.LegalName == "" {
		return History{}, &ValidationError{Field: "legal_name", Message: "must not be blank"}
	}
	if in.IssuanceMode == issuanceDIAN && in.InvoicingObligation == obligationUnknown {
		return History{}, &ValidationError{Field: "issuance_mode", Message: "dian requires a confirmed invoicing obligation"}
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
