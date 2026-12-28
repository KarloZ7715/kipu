package fiscal

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const maxReason = 240

var (
	// ErrProfileNotFound is returned when the profile to correct does not
	// exist in the principal's tenant.
	ErrProfileNotFound = errors.New("fiscal: profile not found")
	// ErrProfileSuperseded is returned when the profile to correct already has
	// a newer revision, so the caller was looking at old data.
	ErrProfileSuperseded = errors.New("fiscal: profile was already corrected")
	// ErrIdentityLocked is returned when the document and person type can no
	// longer be corrected because the tenant issues documents through DIAN.
	ErrIdentityLocked = errors.New("fiscal: identity is locked after issuing through DIAN")
)

// documentNumbers is the accepted shape of each document type.
var documentNumbers = map[string]*regexp.Regexp{
	documentNIT: regexp.MustCompile(`^[0-9]{5,15}$`),
	"cc":        regexp.MustCompile(`^[0-9]{3,15}$`),
	"ce":        regexp.MustCompile(`^[A-Z0-9]{3,20}$`),
	"passport":  regexp.MustCompile(`^[A-Z0-9]{3,20}$`),
	"pep":       regexp.MustCompile(`^[A-Z0-9]{3,20}$`),
	"ppt":       regexp.MustCompile(`^[A-Z0-9]{3,20}$`),
}

// Identity is who the tenant is before DIAN. It is the same in every profile.
type Identity struct {
	PersonType     string
	DocumentType   string
	DocumentNumber string
	// VerificationDigit is the DV printed on the RUT. A NIT requires it, so a
	// mistyped number does not go through.
	VerificationDigit *int16
}

func (id Identity) validate() error {
	if !slices.Contains(personTypes, id.PersonType) {
		return &ValidationError{Field: "person_type", Message: "must be natural or legal"}
	}
	return validateDocument(id.DocumentType, id.DocumentNumber, id.VerificationDigit)
}

func validateDocument(documentType, documentNumber string, verificationDigit *int16) error {
	number, ok := documentNumbers[documentType]
	if !ok {
		return &ValidationError{Field: "document_type", Message: "is not a known document type"}
	}
	if !number.MatchString(documentNumber) {
		return &ValidationError{Field: "document_number", Message: "is not valid for its document type"}
	}
	if documentType != documentNIT {
		if verificationDigit != nil {
			return &ValidationError{Field: "verification_digit", Message: "only a NIT has a check digit"}
		}
		return nil
	}
	if want, _ := CheckDigit(documentNumber); verificationDigit == nil || *verificationDigit != want {
		return &ValidationError{Field: "verification_digit", Message: "does not match the NIT"}
	}
	return nil
}

func (id Identity) matches(p Profile) bool {
	return equalPtr(p.PersonType, &id.PersonType) && p.DocumentType == id.DocumentType &&
		p.DocumentNumber == id.DocumentNumber && equalPtr(p.VerificationDigit, id.VerificationDigit)
}

func equalPtr[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// checkPersonType rejects a person type other than the confirmed one.
func checkPersonType(profiles []Profile, personType string) error {
	for _, p := range profiles {
		if p.PersonType != nil && *p.PersonType != personType {
			return &ValidationError{
				Field:   "person_type",
				Message: "differs from the confirmed one; correct it together with the document",
			}
		}
	}
	return nil
}

// CorrectProfile confirms or corrects the profile profileID with a new revision
// on its same start date. personType must match the confirmed one, if any. The
// first confirmation of the person type also
// revises the other profiles that do not have it, because it applies to the
// whole history. Sending the values already in force changes nothing.
func CorrectProfile(ctx context.Context, db database.Beginner, profileID uuid.UUID, personType string, in Situation) (History, error) {
	if !slices.Contains(personTypes, personType) {
		return History{}, &ValidationError{Field: "person_type", Message: "must be natural or legal"}
	}
	if err := in.normalize(); err != nil {
		return History{}, err
	}

	return writeProfiles(ctx, db, func(q *store.Queries, principal auth.Principal, before History) error {
		isTarget := func(p Profile) bool { return p.ID == profileID }
		if slices.ContainsFunc(before.Superseded, isTarget) {
			return ErrProfileSuperseded
		}
		if !slices.ContainsFunc(before.Profiles, isTarget) {
			return ErrProfileNotFound
		}
		if err := checkPersonType(before.Profiles, personType); err != nil {
			return err
		}

		for _, p := range before.Profiles {
			next := p
			next.PersonType = &personType
			if isTarget(p) {
				next.VerificationDigit = verificationDigit(p)
				next.LegalName = in.LegalName
				next.TaxRegime = in.TaxRegime
				next.IsSimpleRegime = in.IsSimpleRegime
				next.RutResponsibilities = in.RUTResponsibilities
				next.InvoicingObligation = in.InvoicingObligation
				next.IssuanceMode = in.IssuanceMode
			}
			if sameSituation(p, next) {
				continue
			}
			if err := revise(ctx, q, principal, next, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

func sameSituation(a, b Profile) bool {
	return equalPtr(a.PersonType, b.PersonType) && a.LegalName == b.LegalName && a.TaxRegime == b.TaxRegime &&
		a.IsSimpleRegime == b.IsSimpleRegime && slices.Equal(a.RutResponsibilities, b.RutResponsibilities) &&
		a.InvoicingObligation == b.InvoicingObligation && a.IssuanceMode == b.IssuanceMode
}

// CorrectIdentity fixes a mistyped document or person type in every profile,
// with the reason. It is not for a business that became another legal entity:
// that is a different NIT and a different tenant. Sending the identity already
// in force changes nothing.
func CorrectIdentity(ctx context.Context, db database.Beginner, in Identity, reason string) (History, error) {
	if err := in.validate(); err != nil {
		return History{}, err
	}
	reason, err := normalizeText("reason", reason, maxReason)
	if err != nil {
		return History{}, err
	}

	return writeProfiles(ctx, db, func(q *store.Queries, principal auth.Principal, before History) error {
		// Documents sent to DIAN carry the NIT. Until they have their own table
		// (KIP-56), having chosen the dian mode is the closest sign of them.
		usesDIAN := func(p Profile) bool { return p.IssuanceMode == issuanceDIAN }
		if slices.ContainsFunc(before.Profiles, usesDIAN) || slices.ContainsFunc(before.Superseded, usesDIAN) {
			return ErrIdentityLocked
		}
		for _, p := range before.Profiles {
			if in.matches(p) {
				continue
			}
			p.PersonType = &in.PersonType
			p.DocumentType = in.DocumentType
			p.DocumentNumber = in.DocumentNumber
			p.VerificationDigit = in.VerificationDigit
			if err := revise(ctx, q, principal, p, &reason); err != nil {
				return err
			}
		}
		return nil
	})
}

// revise saves p, already changed, as the next revision of its start date. The
// caller holds LockTenant and p is the revision in force.
func revise(ctx context.Context, q *store.Queries, principal auth.Principal, p Profile, reason *string) error {
	if err := q.CreateFiscalProfileRevision(ctx, store.CreateFiscalProfileRevisionParams{
		TenantID:            principal.TenantID,
		ValidFrom:           p.ValidFrom,
		Revision:            p.Revision + 1,
		PersonType:          p.PersonType,
		DocumentType:        p.DocumentType,
		DocumentNumber:      p.DocumentNumber,
		VerificationDigit:   p.VerificationDigit,
		LegalName:           p.LegalName,
		TaxRegime:           p.TaxRegime,
		IsSimpleRegime:      p.IsSimpleRegime,
		RutResponsibilities: p.RutResponsibilities,
		InvoicingObligation: p.InvoicingObligation,
		IssuanceMode:        p.IssuanceMode,
		CorrectionReason:    reason,
		CreatedBy:           &principal.UserID,
	}); err != nil {
		return fmt.Errorf("fiscal: create revision: %w", err)
	}
	return nil
}
