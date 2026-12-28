package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
)

// FiscalProfileBody is one revision of the tenant's fiscal situation from
// valid_from on.
type FiscalProfileBody struct {
	ID                  uuid.UUID `json:"id" doc:"Fiscal profile ID."`
	ValidFrom           string    `json:"valid_from" doc:"First day in force (YYYY-MM-DD, Colombian date)."`
	Revision            int32     `json:"revision" doc:"1 for the original, and one more for each correction of the same date."`
	PersonType          *string   `json:"person_type" enum:"natural,legal" doc:"Person type, or null when not confirmed yet."`
	DocumentType        string    `json:"document_type" enum:"nit,cc,ce,passport,pep,ppt" doc:"Document type."`
	DocumentNumber      string    `json:"document_number" doc:"Document number without check digit."`
	VerificationDigit   *int16    `json:"verification_digit" doc:"NIT check digit (DV)."`
	LegalName           string    `json:"legal_name" doc:"Legal name."`
	TaxRegime           string    `json:"tax_regime" enum:"responsable_iva,no_responsable" doc:"IVA regime."`
	IsSimpleRegime      bool      `json:"is_simple_regime" doc:"Whether the tenant is in the SIMPLE regime."`
	RUTResponsibilities []string  `json:"rut_responsibilities" nullable:"false" doc:"Two-digit responsibility codes on the RUT."`
	InvoicingObligation string    `json:"invoicing_obligation" enum:"unknown,not_obligated,voluntary,obligated" doc:"Obligation to issue electronic invoices."`
	IssuanceMode        string    `json:"issuance_mode" enum:"internal,external,dian" doc:"How sales documents are issued."`
	CorrectionReason    *string   `json:"correction_reason" doc:"Why the document or person type was corrected in this revision."`
	CreatedByName       *string   `json:"created_by_name" doc:"User that registered this revision, or null for the initial profile."`
	CreatedAt           time.Time `json:"created_at" doc:"Registration timestamp."`
}

// FiscalHistoryOutput wraps the tenant's fiscal history.
type FiscalHistoryOutput struct {
	Body struct {
		CurrentID *uuid.UUID          `json:"current_id" doc:"ID of the profile in force today in Colombia."`
		Items     []FiscalProfileBody `json:"items" nullable:"false" doc:"One profile per start date, in its revision in force, newest start date first."`
		// Superseded keeps corrected revisions apart, so items has no repeated dates.
		Superseded []FiscalProfileBody `json:"superseded" nullable:"false" doc:"Revisions replaced by a correction, newest start date and revision first."`
	}
}

// FiscalSituationFields is the data that can change over time.
type FiscalSituationFields struct {
	LegalName           string   `json:"legal_name" minLength:"1" maxLength:"240" doc:"Legal name."`
	TaxRegime           string   `json:"tax_regime" enum:"responsable_iva,no_responsable" doc:"IVA regime."`
	IsSimpleRegime      bool     `json:"is_simple_regime" doc:"Whether the tenant is in the SIMPLE regime."`
	RUTResponsibilities []string `json:"rut_responsibilities" nullable:"false" maxItems:"30" uniqueItems:"true" pattern:"^[0-9]{2}$" doc:"Two-digit responsibility codes on the RUT, such as 48."`
	InvoicingObligation string   `json:"invoicing_obligation" enum:"unknown,not_obligated,voluntary,obligated" doc:"Obligation to issue electronic invoices."`
	IssuanceMode        string   `json:"issuance_mode" enum:"internal,external" doc:"How sales documents are issued. dian is not available until Kipu can issue electronic documents."`
}

type fiscalChangeInput struct {
	Body struct {
		ValidFrom string `json:"valid_from" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"First day in force (YYYY-MM-DD). It must be free, after the first profile, and within one year from today."`
		FiscalSituationFields
	}
}

type fiscalCorrectionInput struct {
	ID   uuid.UUID `path:"id" doc:"ID of the profile to correct, in its revision in force."`
	Body struct {
		PersonType string `json:"person_type" enum:"natural,legal" doc:"Person type. It must match the confirmed one, if any."`
		FiscalSituationFields
	}
}

type fiscalIdentityInput struct {
	Body struct {
		PersonType        string `json:"person_type" enum:"natural,legal" doc:"Person type."`
		DocumentType      string `json:"document_type" enum:"nit,cc,ce,passport,pep,ppt" doc:"Document type."`
		DocumentNumber    string `json:"document_number" minLength:"3" maxLength:"20" pattern:"^[A-Z0-9]+$" doc:"Document number without dots, spaces, or check digit."`
		VerificationDigit *int16 `json:"verification_digit,omitempty" minimum:"0" maximum:"9" doc:"Check digit (DV) printed on the RUT. Required for a NIT and only valid for one."`
		Reason            string `json:"reason" minLength:"1" maxLength:"240" doc:"Why the identity was wrong."`
	}
}

func registerFiscal(api huma.API, db database.Beginner) {
	ownerOnly := requireRoles(auth.RoleOwner)

	huma.Register(api, huma.Operation{
		OperationID: "list-fiscal-profiles",
		Method:      http.MethodGet,
		Path:        "/fiscal-profiles",
		Summary:     "List the business's fiscal history",
		Tags:        []string{"Fiscal"},
		Security:    ownerOnly,
	}, func(ctx context.Context, _ *struct{}) (*FiscalHistoryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		h, err := fiscal.ListProfiles(ctx, db, p.TenantID)
		if err != nil {
			return nil, mapFiscalError(err)
		}
		return fiscalHistoryOutput(h), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-fiscal-profile",
		Method:        http.MethodPost,
		Path:          "/fiscal-profiles",
		Summary:       "Register a fiscal change from a date",
		Description:   "Adds a profile with a new start date; existing ones are never edited. Correct a profile instead when its data was wrong from the start, and to confirm the person type, which a change needs.",
		Tags:          []string{"Fiscal"},
		Security:      ownerOnly,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *fiscalChangeInput) (*FiscalHistoryOutput, error) {
		if _, err := mustPrincipal(ctx); err != nil {
			return nil, err
		}
		h, err := fiscal.RegisterChange(ctx, db, input.Body.ValidFrom, fiscal.Situation(input.Body.FiscalSituationFields))
		if err != nil {
			return nil, mapFiscalError(err)
		}
		return fiscalHistoryOutput(h), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "correct-fiscal-profile",
		Method:        http.MethodPost,
		Path:          "/fiscal-profiles/{id}/corrections",
		Summary:       "Confirm or correct a fiscal profile",
		Description:   "Adds a revision on the same start date. Use it for data that was always so; register a change when something changed on a date.",
		Tags:          []string{"Fiscal"},
		Security:      ownerOnly,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *fiscalCorrectionInput) (*FiscalHistoryOutput, error) {
		if _, err := mustPrincipal(ctx); err != nil {
			return nil, err
		}
		h, err := fiscal.CorrectProfile(ctx, db, input.ID, input.Body.PersonType, fiscal.Situation(input.Body.FiscalSituationFields))
		if err != nil {
			return nil, mapFiscalError(err)
		}
		return fiscalHistoryOutput(h), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "correct-fiscal-identity",
		Method:        http.MethodPost,
		Path:          "/fiscal-profiles/identity-corrections",
		Summary:       "Correct a mistyped document or person type",
		Description:   "Adds a revision to every profile, because the identity is the same in the whole history. A business that became another legal entity needs a new business instead.",
		Tags:          []string{"Fiscal"},
		Security:      ownerOnly,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *fiscalIdentityInput) (*FiscalHistoryOutput, error) {
		if _, err := mustPrincipal(ctx); err != nil {
			return nil, err
		}
		h, err := fiscal.CorrectIdentity(ctx, db, fiscal.Identity{
			PersonType:        input.Body.PersonType,
			DocumentType:      input.Body.DocumentType,
			DocumentNumber:    input.Body.DocumentNumber,
			VerificationDigit: input.Body.VerificationDigit,
		}, input.Body.Reason)
		if err != nil {
			return nil, mapFiscalError(err)
		}
		return fiscalHistoryOutput(h), nil
	})
}

func fiscalHistoryOutput(h fiscal.History) *FiscalHistoryOutput {
	out := &FiscalHistoryOutput{}
	out.Body.CurrentID = h.CurrentID
	out.Body.Items = fiscalProfileBodies(h.Profiles)
	out.Body.Superseded = fiscalProfileBodies(h.Superseded)
	return out
}

func fiscalProfileBodies(profiles []fiscal.Profile) []FiscalProfileBody {
	bodies := make([]FiscalProfileBody, len(profiles))
	for i, p := range profiles {
		bodies[i] = FiscalProfileBody{
			ID:                  p.ID,
			ValidFrom:           p.ValidFrom.Time.Format(time.DateOnly),
			Revision:            p.Revision,
			PersonType:          p.PersonType,
			DocumentType:        p.DocumentType,
			DocumentNumber:      p.DocumentNumber,
			VerificationDigit:   p.VerificationDigit,
			LegalName:           p.LegalName,
			TaxRegime:           p.TaxRegime,
			IsSimpleRegime:      p.IsSimpleRegime,
			RUTResponsibilities: p.RutResponsibilities,
			InvoicingObligation: p.InvoicingObligation,
			IssuanceMode:        p.IssuanceMode,
			CorrectionReason:    p.CorrectionReason,
			CreatedByName:       p.CreatedByName,
			CreatedAt:           p.CreatedAt,
		}
	}
	return bodies
}

func mapFiscalError(err error) error {
	var ve *fiscal.ValidationError
	switch {
	case errors.As(err, &ve):
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: "body." + ve.Field,
			Message:  ve.Message,
		})
	case errors.Is(err, fiscal.ErrDuplicateStart):
		const msg = "a fiscal profile already starts on that date"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.valid_from", Message: msg})
	case errors.Is(err, fiscal.ErrNotConfirmed):
		return huma.Error409Conflict("the person type is not confirmed yet; correct the current profile first")
	case errors.Is(err, fiscal.ErrProfileNotFound):
		return huma.Error404NotFound("fiscal profile not found")
	case errors.Is(err, fiscal.ErrProfileSuperseded):
		return huma.Error409Conflict("the fiscal profile was already corrected; reload it")
	case errors.Is(err, fiscal.ErrIdentityLocked):
		return huma.Error409Conflict("the document cannot be corrected after issuing through DIAN")
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}
