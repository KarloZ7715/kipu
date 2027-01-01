package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/customers"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

// customersPath is the prefix of every operation about customers. Personal data
// travels only in request bodies: never add a path or query parameter that holds
// it, because URLs end up in proxy logs and browser history.
const customersPath = "/customers"

// CustomerBody identifies a customer at the counter. Every role that sells sees
// it, so it says whether there is an email without giving it.
type CustomerBody struct {
	ID             uuid.UUID  `json:"id" doc:"Customer ID."`
	DocumentType   string     `json:"document_type" enum:"cc,ce,nit,passport,pep,ppt" doc:"Document type."`
	DocumentNumber string     `json:"document_number" doc:"Document number without separators or check digit."`
	Name           string     `json:"name" doc:"Name or legal name."`
	HasEmail       bool       `json:"has_email" doc:"Whether an email is on record."`
	DataBasis      string     `json:"data_basis" enum:"consent,legal_obligation" doc:"Why the business may hold the data."`
	DataPurpose    string     `json:"data_purpose" enum:"invoicing,credit,requested" doc:"Latest purpose recorded."`
	ConsentAt      *time.Time `json:"consent_at" doc:"When the customer authorized, or null without consent."`
}

// CustomerSummaryBody is a customer with every purpose recorded for them.
type CustomerSummaryBody struct {
	CustomerBody
	Purposes []string `json:"purposes" nullable:"false" doc:"Purposes ever recorded for the customer."`
}

// CustomerEventBody is one entry of the history of a customer's data.
type CustomerEventBody struct {
	ID            uuid.UUID `json:"id" doc:"Event ID."`
	Kind          string    `json:"kind" enum:"authorized,legal_basis,corrected,exported,suppressed" doc:"What was done."`
	DataBasis     *string   `json:"data_basis" doc:"Basis recorded, for authorizations."`
	DataPurpose   *string   `json:"data_purpose" doc:"Purpose recorded, for authorizations."`
	PolicyVersion *string   `json:"policy_version" doc:"Privacy notice version the customer saw."`
	ChangedFields []string  `json:"changed_fields" doc:"Names of the corrected fields."`
	Reason        *string   `json:"reason" doc:"Why the data was suppressed."`
	CreatedByName string    `json:"created_by_name" doc:"User that did it."`
	CreatedAt     time.Time `json:"created_at" doc:"When it was done."`
}

// CustomerProfileBody is everything the business holds about a customer.
type CustomerProfileBody struct {
	CustomerSummaryBody
	Email                *string             `json:"email" doc:"Email, or null."`
	ConsentPolicyVersion *string             `json:"consent_policy_version" doc:"Privacy notice version of the latest consent."`
	CreatedAt            time.Time           `json:"created_at" doc:"When the customer was recorded."`
	UpdatedAt            time.Time           `json:"updated_at" doc:"Latest change."`
	SaleCount            int64               `json:"sale_count" doc:"Sales attached to the customer."`
	History              []CustomerEventBody `json:"history" nullable:"false" doc:"Newest first."`
}

type customerSummaryOutput struct {
	Body CustomerSummaryBody
}

type customerProfileOutput struct {
	Body CustomerProfileBody
}

type customerLookupInput struct {
	Body struct {
		DocumentType   string `json:"document_type" enum:"cc,ce,nit,passport,pep,ppt" doc:"Document type."`
		DocumentNumber string `json:"document_number" minLength:"1" maxLength:"32" doc:"Document number; dots, spaces, and a NIT check digit are ignored."`
	}
}

// CustomerAuthorizationFields is what the customer authorized at the counter.
type CustomerAuthorizationFields struct {
	DataBasis     string `json:"data_basis" enum:"consent" doc:"Why the business may hold the data."`
	DataPurpose   string `json:"data_purpose" enum:"invoicing,requested" doc:"What the customer authorized."`
	PolicyVersion string `json:"policy_version" minLength:"1" maxLength:"32" doc:"Version of the privacy notice the customer saw."`
}

func (f CustomerAuthorizationFields) authorization() customers.Authorization {
	return customers.Authorization{DataBasis: f.DataBasis, DataPurpose: f.DataPurpose, PolicyVersion: f.PolicyVersion}
}

type customerCreateInput struct {
	Body struct {
		DocumentType   string  `json:"document_type" enum:"cc,ce,nit,passport,pep,ppt" doc:"Document type."`
		DocumentNumber string  `json:"document_number" minLength:"1" maxLength:"32" doc:"Document number; dots, spaces, and a NIT check digit are ignored."`
		Name           string  `json:"name" minLength:"1" maxLength:"200" doc:"Name or legal name."`
		Email          *string `json:"email,omitempty" maxLength:"254" doc:"Optional email for the receipt."`
		CustomerAuthorizationFields
	}
}

type customerAuthorizationInput struct {
	ID   uuid.UUID `path:"id" doc:"Customer ID."`
	Body struct {
		CustomerAuthorizationFields
	}
}

type customerSearchInput struct {
	Body struct {
		Query  string `json:"q,omitempty" maxLength:"100" doc:"Words of the name, or part of the document number. Empty lists every customer."`
		Limit  int32  `json:"limit,omitempty" minimum:"1" maximum:"100" default:"20" doc:"Page size."`
		Offset int32  `json:"offset,omitempty" minimum:"0" doc:"Customers to skip."`
	}
}

type customerSearchOutput struct {
	Body struct {
		Items []CustomerBody `json:"items" nullable:"false" doc:"Active customers, by name."`
		Total int64          `json:"total" doc:"Customers that match."`
	}
}

type customerUpdateInput struct {
	ID   uuid.UUID `path:"id" doc:"Customer ID."`
	Body struct {
		DocumentType   *string `json:"document_type,omitempty" enum:"cc,ce,nit,passport,pep,ppt" doc:"Corrected document type."`
		DocumentNumber *string `json:"document_number,omitempty" minLength:"1" maxLength:"32" doc:"Corrected document number."`
		Name           *string `json:"name,omitempty" minLength:"1" maxLength:"200" doc:"Corrected name."`
		Email          *string `json:"email,omitempty" maxLength:"254" doc:"Corrected email. Empty removes it."`
	}
}

type customerExportOutput struct {
	ContentDisposition string `header:"Content-Disposition"`
	Body               customers.Export
}

type customerSuppressInput struct {
	ID   uuid.UUID `path:"id" doc:"Customer ID."`
	Body struct {
		Reason  string `json:"reason" enum:"requested,revoked" doc:"The customer asked for deletion, or revoked their authorization."`
		Confirm bool   `json:"confirm" doc:"Must be true: suppression cannot be undone."`
	}
}

type customerNoticeInput struct {
	Purpose string `query:"purpose" enum:"invoicing,requested" doc:"Only the notice for this purpose."`
}

// CustomerNoticeTextBody is the privacy notice for one purpose.
type CustomerNoticeTextBody struct {
	Purpose string `json:"purpose" enum:"invoicing,requested" doc:"Purpose the text asks to authorize."`
	Text    string `json:"text" doc:"Notice in Spanish, to show to the customer."`
}

type customerNoticeOutput struct {
	Body struct {
		Version        string                   `json:"version" doc:"Version to send back with the authorization."`
		BusinessName   string                   `json:"business_name" doc:"Business responsible for the data."`
		PrivacyContact *string                  `json:"privacy_contact" doc:"Where customers send requests. Null until the owner sets it, and then no customer can be recorded."`
		Notices        []CustomerNoticeTextBody `json:"notices" nullable:"false" doc:"One text per purpose."`
	}
}

// PrivacyContactBody is where the customers of a business send their requests.
type PrivacyContactBody struct {
	PrivacyContact string `json:"privacy_contact" minLength:"1" maxLength:"200" doc:"An email, phone number, or address."`
}

type privacyContactInput struct {
	Body PrivacyContactBody
}

type privacyContactOutput struct {
	Body PrivacyContactBody
}

func registerCustomers(api huma.API, db database.Beginner) {
	counterRoles := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier)
	managerRoles := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	tags := []string{"Customers"}

	huma.Register(api, huma.Operation{
		OperationID: "lookup-customer",
		Method:      http.MethodPost,
		Path:        customersPath + "/lookup",
		Summary:     "Find a customer by document",
		Description: "A POST so the document stays out of URLs. It does not return the email.",
		Tags:        tags,
		Security:    counterRoles,
		Errors:      []int{http.StatusNotFound},
	}, func(ctx context.Context, input *customerLookupInput) (*customerSummaryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := customers.LookupByDocument(ctx, db, p.TenantID, input.Body.DocumentType, input.Body.DocumentNumber)
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &customerSummaryOutput{Body: customerSummaryBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-customer",
		Method:        http.MethodPost,
		Path:          customersPath,
		Summary:       "Record a customer with their authorization",
		Description:   "Needs the privacy contact of the business, and consent to the current privacy notice.",
		Tags:          tags,
		Security:      counterRoles,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusConflict},
	}, func(ctx context.Context, input *customerCreateInput) (*customerSummaryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := customers.CreateCustomer(ctx, db, p, customers.CreateInput{
			DocumentType:   input.Body.DocumentType,
			DocumentNumber: input.Body.DocumentNumber,
			Name:           input.Body.Name,
			Email:          input.Body.Email,
			Authorization:  input.Body.authorization(),
		})
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &customerSummaryOutput{Body: customerSummaryBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "authorize-customer",
		Method:      http.MethodPost,
		Path:        customersPath + "/{id}/authorizations",
		Summary:     "Record a new authorization of a customer",
		Description: "For a new purpose, or a new version of the privacy notice.",
		Tags:        tags,
		Security:    counterRoles,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *customerAuthorizationInput) (*customerSummaryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := customers.RecordAuthorization(ctx, db, p, input.ID, input.Body.authorization())
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &customerSummaryOutput{Body: customerSummaryBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search-customers",
		Method:      http.MethodPost,
		Path:        customersPath + "/search",
		Summary:     "Search customers",
		Description: "A POST so names and documents stay out of URLs. It ignores accents.",
		Tags:        tags,
		Security:    managerRoles,
	}, func(ctx context.Context, input *customerSearchInput) (*customerSearchOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		page, err := customers.SearchCustomers(ctx, db, p.TenantID, customers.SearchInput{
			Query: input.Body.Query, Limit: input.Body.Limit, Offset: input.Body.Offset,
		})
		if err != nil {
			return nil, mapCustomerError(err)
		}
		out := &customerSearchOutput{}
		out.Body.Total = page.Total
		out.Body.Items = make([]CustomerBody, len(page.Items))
		for i, c := range page.Items {
			out.Body.Items[i] = customerBody(c)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-customer",
		Method:      http.MethodGet,
		Path:        customersPath + "/{id}",
		Summary:     "Get a customer",
		Tags:        tags,
		Security:    managerRoles,
		Errors:      []int{http.StatusNotFound},
	}, func(ctx context.Context, input *idPathInput) (*customerProfileOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := customers.GetCustomer(ctx, db, p.TenantID, input.ID)
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &customerProfileOutput{Body: customerProfileBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-customer",
		Method:      http.MethodPatch,
		Path:        customersPath + "/{id}",
		Summary:     "Correct a customer",
		Description: "Past sales keep the buyer their receipts printed.",
		Tags:        tags,
		Security:    managerRoles,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *customerUpdateInput) (*customerProfileOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := customers.UpdateCustomer(ctx, db, p, input.ID, customers.UpdateInput{
			DocumentType:   input.Body.DocumentType,
			DocumentNumber: input.Body.DocumentNumber,
			Name:           input.Body.Name,
			Email:          input.Body.Email,
		})
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &customerProfileOutput{Body: customerProfileBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "export-customer",
		Method:      http.MethodPost,
		Path:        customersPath + "/{id}/export",
		Summary:     "Export a customer's data",
		Description: "The copy a customer can ask for, without costs or data about staff. Every call is recorded.",
		Tags:        tags,
		Security:    managerRoles,
		Errors:      []int{http.StatusNotFound},
	}, func(ctx context.Context, input *idPathInput) (*customerExportOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		export, err := customers.ExportCustomer(ctx, db, p, input.ID)
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &customerExportOutput{
			ContentDisposition: `attachment; filename="cliente-` + input.ID.String() + `.json"`,
			Body:               export,
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "suppress-customer",
		Method:        http.MethodPost,
		Path:          customersPath + "/{id}/suppress",
		Summary:       "Suppress a customer's data",
		Description:   "Erases their identity and the buyer on their sales. Sales and their amounts stay. It cannot be undone.",
		Tags:          tags,
		Security:      managerRoles,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *customerSuppressInput) (*struct{}, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if !input.Body.Confirm {
			return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
				Location: "body.confirm", Message: "must be true to suppress the customer",
			})
		}
		if err := customers.SuppressCustomer(ctx, db, p, input.ID, input.Body.Reason); err != nil {
			return nil, mapCustomerError(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-customer-privacy-notice",
		Method:      http.MethodGet,
		Path:        customersPath + "/privacy-notice",
		Summary:     "Get the privacy notice for customers",
		Tags:        tags,
		Security:    counterRoles,
	}, func(ctx context.Context, input *customerNoticeInput) (*customerNoticeOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		notice, err := customers.PrivacyNotice(ctx, db, p.TenantID, input.Purpose)
		if err != nil {
			return nil, mapCustomerError(err)
		}
		out := &customerNoticeOutput{}
		out.Body.Version = notice.Version
		out.Body.BusinessName = notice.BusinessName
		out.Body.PrivacyContact = notice.PrivacyContact
		out.Body.Notices = make([]CustomerNoticeTextBody, len(notice.Texts))
		for i, t := range notice.Texts {
			out.Body.Notices[i] = CustomerNoticeTextBody(t)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-privacy-contact",
		Method:      http.MethodPut,
		Path:        "/tenant/privacy-contact",
		Summary:     "Set where customers send privacy requests",
		Tags:        tags,
		Security:    requireRoles(auth.RoleOwner),
	}, func(ctx context.Context, input *privacyContactInput) (*privacyContactOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		contact, err := customers.SetPrivacyContact(ctx, db, p.TenantID, input.Body.PrivacyContact)
		if err != nil {
			return nil, mapCustomerError(err)
		}
		return &privacyContactOutput{Body: PrivacyContactBody{PrivacyContact: contact}}, nil
	})
}

func customerBody(c customers.Identity) CustomerBody {
	return CustomerBody(c)
}

func customerSummaryBody(c customers.Summary) CustomerSummaryBody {
	return CustomerSummaryBody{CustomerBody: customerBody(c.Identity), Purposes: c.Purposes}
}

func customerProfileBody(c customers.Profile) CustomerProfileBody {
	history := make([]CustomerEventBody, len(c.History))
	for i, e := range c.History {
		history[i] = CustomerEventBody(e)
	}
	return CustomerProfileBody{
		CustomerSummaryBody:  customerSummaryBody(c.Summary),
		Email:                c.Email,
		ConsentPolicyVersion: c.ConsentPolicyVersion,
		CreatedAt:            c.CreatedAt,
		UpdatedAt:            c.UpdatedAt,
		SaleCount:            c.SaleCount,
		History:              history,
	}
}

func mapCustomerError(err error) error {
	var ve *customers.ValidationError
	switch {
	case errors.As(err, &ve):
		location := "body." + ve.Field
		if ve.Field == "purpose" {
			location = "query.purpose"
		}
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: location, Message: ve.Message,
		})
	case errors.Is(err, customers.ErrNotFound):
		return huma.Error404NotFound("customer not found")
	case errors.Is(err, customers.ErrDuplicateDocument):
		const msg = "a customer already has that document"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.document_number", Message: msg})
	case errors.Is(err, customers.ErrPrivacyContactRequired):
		return huma.Error409Conflict("the owner has to set the privacy contact of the business first")
	case errors.Is(err, customers.ErrOutdatedNotice):
		const msg = "the privacy notice changed; show the current one again"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.policy_version", Message: msg})
	case errors.Is(err, customers.ErrHasBalance):
		return huma.Error409Conflict("the customer has an unpaid balance")
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}
