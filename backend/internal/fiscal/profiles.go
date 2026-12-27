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
	documentNIT  = "nit"
	issuanceDIAN = "dian"

	maxLegalName        = 240
	maxResponsibilities = 30

	pgUniqueViolation  = "23505"
	constraintRevision = "tenant_fiscal_profiles_revision_key"
)

// rutCode is a responsibility as printed on the RUT, such as 48. The O-48 form
// belongs to the electronic invoice XML and is built when issuing it.
var rutCode = regexp.MustCompile(`^[0-9]{2}$`)

var (
	personTypes = []string{"natural", "legal"}
	taxRegimes  = []string{"responsable_iva", "no_responsable"}
)

var (
	// ErrNoPrincipal is returned when the context has no authenticated user.
	ErrNoPrincipal = errors.New("fiscal: no authenticated user in context")
	// ErrNotConfirmed is returned when registering a change before confirming
	// the person type, which is done by correcting a profile.
	ErrNotConfirmed = errors.New("fiscal: the person type is not confirmed yet")
	// ErrDuplicateStart is returned when a profile already starts on that date.
	ErrDuplicateStart = errors.New("fiscal: a profile already starts on that date")
)

// ValidationError reports an input field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "fiscal: " + e.Field + ": " + e.Message }

// Profile is one revision of a fiscal profile, with its author's name.
type Profile = store.ListFiscalProfilesRow

// History is every profile of a tenant, newest start date first.
type History struct {
	// Profiles has one entry per start date: its revision in force.
	Profiles []Profile
	// Superseded has the revisions replaced by a correction.
	Superseded []Profile
	// CurrentID is the profile in force today, or nil without profiles.
	CurrentID *uuid.UUID
}

// Situation is the fiscal data that can change over time. The document and the
// person type are not part of it: they are the same in the whole history.
type Situation struct {
	LegalName           string
	TaxRegime           string
	IsSimpleRegime      bool
	RUTResponsibilities []string
	InvoicingObligation string
	IssuanceMode        string
}

// FirstProfile is what a new business tells us before its owner confirms the
// rest: the person type and the invoicing obligation start unknown.
type FirstProfile struct {
	DocumentType      string
	DocumentNumber    string
	VerificationDigit *int16
	LegalName         string
	TaxRegime         string
}

// CreateFirstProfile adds the profile every new business starts with, from
// today in Colombia. It runs in the signup transaction, which must be scoped to
// tenantID.
func CreateFirstProfile(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in FirstProfile) error {
	name, err := normalizeText("legal_name", in.LegalName, maxLegalName)
	if err != nil {
		return err
	}
	if err := validateDocument(in.DocumentType, in.DocumentNumber, in.VerificationDigit); err != nil {
		return err
	}
	if !slices.Contains(taxRegimes, in.TaxRegime) {
		return &ValidationError{Field: "tax_regime", Message: "must be one of: " + strings.Join(taxRegimes, ", ")}
	}

	if _, err := store.New(tx).CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
		TenantID:            tenantID,
		ValidFrom:           DateOf(time.Now()),
		DocumentType:        in.DocumentType,
		DocumentNumber:      in.DocumentNumber,
		VerificationDigit:   in.VerificationDigit,
		LegalName:           name,
		TaxRegime:           in.TaxRegime,
		RutResponsibilities: []string{},
		InvoicingObligation: "unknown",
		IssuanceMode:        "internal",
	}); err != nil {
		return fmt.Errorf("fiscal: create first profile: %w", err)
	}
	return nil
}

// parseStart returns the start date of a change. Profiles cannot be deleted,
// so a mistyped year would stay forever.
func parseStart(raw string, today pgtype.Date) (time.Time, error) {
	start, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, &ValidationError{Field: "valid_from", Message: "must be a valid date (YYYY-MM-DD)"}
	}
	if start.After(today.Time.AddDate(1, 0, 0)) {
		return time.Time{}, &ValidationError{Field: "valid_from", Message: "must be within one year from today"}
	}
	return start, nil
}

// normalizeText trims a required text and rejects what PostgreSQL or an
// invoice could not hold.
func normalizeText(field, raw string, maxLen int) (string, error) {
	text := strings.TrimSpace(raw)
	switch {
	case text == "":
		return "", &ValidationError{Field: field, Message: "must not be blank"}
	case utf8.RuneCountInString(text) > maxLen:
		return "", &ValidationError{Field: field, Message: fmt.Sprintf("must have at most %d characters", maxLen)}
	case !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl):
		return "", &ValidationError{Field: field, Message: "must not contain control characters"}
	}
	return text, nil
}

// normalize checks every rule that does not need the existing profiles, so
// callers other than the HTTP API get the same errors.
func (c *Situation) normalize() error {
	name, err := normalizeText("legal_name", c.LegalName, maxLegalName)
	if err != nil {
		return err
	}
	c.LegalName = name

	for _, f := range []struct {
		field, value string
		allowed      []string
	}{
		{"tax_regime", c.TaxRegime, taxRegimes},
		{"invoicing_obligation", c.InvoicingObligation, []string{"unknown", "not_obligated", "voluntary", "obligated"}},
		// Kipu cannot issue DIAN documents yet, so nobody can choose dian.
		{"issuance_mode", c.IssuanceMode, []string{"internal", "external"}},
	} {
		if !slices.Contains(f.allowed, f.value) {
			return &ValidationError{Field: f.field, Message: "must be one of: " + strings.Join(f.allowed, ", ")}
		}
	}

	if len(c.RUTResponsibilities) > maxResponsibilities {
		return &ValidationError{Field: "rut_responsibilities", Message: fmt.Sprintf("must have at most %d codes", maxResponsibilities)}
	}
	seen := make(map[string]bool, len(c.RUTResponsibilities))
	for _, code := range c.RUTResponsibilities {
		if !rutCode.MatchString(code) || seen[code] {
			return &ValidationError{Field: "rut_responsibilities", Message: "must be distinct two-digit RUT codes"}
		}
		seen[code] = true
	}
	if c.RUTResponsibilities == nil {
		c.RUTResponsibilities = []string{}
	}
	return nil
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
	revisions, err := store.New(tx).ListFiscalProfiles(ctx, tenantID)
	if err != nil {
		return History{}, fmt.Errorf("fiscal: list profiles: %w", err)
	}
	var h History
	h.Profiles, h.Superseded = splitRevisions(revisions)
	h.CurrentID = currentID(h.Profiles, DateOf(time.Now()))
	return h, nil
}

// splitRevisions separates the revision in force of each start date from the
// ones it replaced. revisions must come in ListFiscalProfiles order.
func splitRevisions(revisions []Profile) (inForce, superseded []Profile) {
	var last pgtype.Date
	for _, p := range revisions {
		if p.ValidFrom == last {
			superseded = append(superseded, p)
			continue
		}
		inForce = append(inForce, p)
		last = p.ValidFrom
	}
	return inForce, superseded
}

// currentID applies the rule of GetFiscalProfileOn to profiles already loaded
// newest first, so the history and its current profile come from one query.
func currentID(profiles []Profile, today pgtype.Date) *uuid.UUID {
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

// writeProfiles runs write with the principal's history while nobody else can
// change it, and returns the resulting one. The history has a profile.
func writeProfiles(ctx context.Context, db database.Beginner,
	write func(q *store.Queries, principal auth.Principal, before History) error,
) (History, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return History{}, ErrNoPrincipal
	}

	var h History
	err := database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Serializes revisions and keeps one identity in the whole history.
		if _, err := q.LockTenant(ctx, principal.TenantID); err != nil {
			return fmt.Errorf("fiscal: lock tenant: %w", err)
		}
		before, err := loadHistory(ctx, tx, principal.TenantID)
		if err != nil {
			return err
		}
		if len(before.Profiles) == 0 {
			return ErrNoProfile
		}
		if err := write(q, principal, before); err != nil {
			return err
		}
		h, err = loadHistory(ctx, tx, principal.TenantID)
		return err
	})
	if err != nil {
		return History{}, err
	}
	return h, nil
}

// RegisterChange adds a profile from a new start date for the principal's
// tenant. Existing profiles are never modified.
func RegisterChange(ctx context.Context, db database.Beginner, validFrom string, in Situation) (History, error) {
	start, err := parseStart(validFrom, DateOf(time.Now()))
	if err != nil {
		return History{}, err
	}
	if err := in.normalize(); err != nil {
		return History{}, err
	}

	return writeProfiles(ctx, db, func(q *store.Queries, principal auth.Principal, before History) error {
		first := before.Profiles[len(before.Profiles)-1]
		if start.Before(first.ValidFrom.Time) {
			return &ValidationError{
				Field:   "valid_from",
				Message: "must be after the first profile, which starts on " + first.ValidFrom.Time.Format(time.DateOnly),
			}
		}
		latest := before.Profiles[0]
		if latest.PersonType == nil {
			return ErrNotConfirmed
		}
		if _, err := q.CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
			TenantID:            principal.TenantID,
			ValidFrom:           pgtype.Date{Time: start, Valid: true},
			PersonType:          latest.PersonType,
			DocumentType:        latest.DocumentType,
			DocumentNumber:      latest.DocumentNumber,
			VerificationDigit:   verificationDigit(latest),
			LegalName:           in.LegalName,
			TaxRegime:           in.TaxRegime,
			IsSimpleRegime:      in.IsSimpleRegime,
			RutResponsibilities: in.RUTResponsibilities,
			InvoicingObligation: in.InvoicingObligation,
			IssuanceMode:        in.IssuanceMode,
			CreatedBy:           &principal.UserID,
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == constraintRevision {
				return ErrDuplicateStart
			}
			return fmt.Errorf("fiscal: create profile: %w", err)
		}
		return nil
	})
}

// verificationDigit keeps the recorded check digit, or computes it for a
// numeric NIT that has none.
func verificationDigit(p Profile) *int16 {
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
