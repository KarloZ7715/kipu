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

// FiscalProfileBody is the tenant's fiscal situation from valid_from on.
type FiscalProfileBody struct {
	ID                  uuid.UUID `json:"id" doc:"Fiscal profile ID."`
	ValidFrom           string    `json:"valid_from" doc:"First day in force (YYYY-MM-DD, Colombian date)."`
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
	CreatedByName       *string   `json:"created_by_name" doc:"User that registered the change, or null for the initial profile."`
	CreatedAt           time.Time `json:"created_at" doc:"Registration timestamp."`
}

// FiscalHistoryOutput wraps the tenant's fiscal history.
type FiscalHistoryOutput struct {
	Body struct {
		CurrentID *uuid.UUID          `json:"current_id" doc:"ID of the profile in force today in Colombia."`
		Items     []FiscalProfileBody `json:"items" nullable:"false" doc:"Profiles, newest start date first."`
	}
}

type fiscalChangeInput struct {
	Body struct {
		ValidFrom           string   `json:"valid_from" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"First day in force (YYYY-MM-DD). It must be free, after the first profile, and within one year from today."`
		PersonType          string   `json:"person_type" enum:"natural,legal" doc:"Person type. It cannot change once confirmed."`
		LegalName           string   `json:"legal_name" minLength:"1" maxLength:"240" doc:"Legal name."`
		TaxRegime           string   `json:"tax_regime" enum:"responsable_iva,no_responsable" doc:"IVA regime."`
		IsSimpleRegime      bool     `json:"is_simple_regime" doc:"Whether the tenant is in the SIMPLE regime."`
		RUTResponsibilities []string `json:"rut_responsibilities" nullable:"false" maxItems:"30" uniqueItems:"true" pattern:"^[0-9]{2}$" doc:"Two-digit responsibility codes on the RUT, such as 48."`
		InvoicingObligation string   `json:"invoicing_obligation" enum:"unknown,not_obligated,voluntary,obligated" doc:"Obligation to issue electronic invoices."`
		IssuanceMode        string   `json:"issuance_mode" enum:"internal,external" doc:"How sales documents are issued. dian is not available until Kipu can issue electronic documents."`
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
		Description:   "Adds a profile; existing ones are never edited. The document cannot change: a different NIT is a different business.",
		Tags:          []string{"Fiscal"},
		Security:      ownerOnly,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *fiscalChangeInput) (*FiscalHistoryOutput, error) {
		if _, err := mustPrincipal(ctx); err != nil {
			return nil, err
		}
		h, err := fiscal.RegisterChange(ctx, db, fiscal.Change(input.Body))
		if err != nil {
			return nil, mapFiscalError(err)
		}
		return fiscalHistoryOutput(h), nil
	})
}

func fiscalHistoryOutput(h fiscal.History) *FiscalHistoryOutput {
	out := &FiscalHistoryOutput{}
	out.Body.CurrentID = h.CurrentID
	out.Body.Items = make([]FiscalProfileBody, len(h.Profiles))
	for i, p := range h.Profiles {
		out.Body.Items[i] = FiscalProfileBody{
			ID:                  p.ID,
			ValidFrom:           p.ValidFrom.Time.Format(time.DateOnly),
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
			CreatedByName:       p.CreatedByName,
			CreatedAt:           p.CreatedAt,
		}
	}
	return out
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
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}
