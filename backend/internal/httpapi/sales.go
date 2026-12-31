package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
)

// SaleBuyerInputBody is an optional buyer snapshot submitted with a sale.
type SaleBuyerInputBody struct {
	IDType   string  `json:"id_type" enum:"cc,ce,nit,ti,passport,pep,ppt" doc:"Buyer document type."`
	IDNumber string  `json:"id_number" minLength:"1" maxLength:"32" doc:"Buyer document number."`
	Name     string  `json:"name" minLength:"1" maxLength:"200" doc:"Buyer full name or business name."`
	Email    *string `json:"email,omitempty" maxLength:"254" doc:"Optional buyer email."`
}

// SaleBatchPickInputBody selects a quantity in base units from a specific lot.
type SaleBatchPickInputBody struct {
	BatchID  uuid.UUID `json:"batch_id" doc:"Lot ID."`
	Quantity string    `json:"quantity" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Quantity to take from this lot in base units (3-decimal string)."`
}

// SaleItemInputBody is one line of a POST /sales request.
type SaleItemInputBody struct {
	PresentationID  uuid.UUID                `json:"presentation_id" doc:"Active presentation ID."`
	Quantity        string                   `json:"quantity" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Positive quantity in presentations (up to 3 decimals)."`
	DiscountCents   int64                    `json:"discount_cents,omitempty" minimum:"0" maximum:"9007199254740991" doc:"Line-level discount in minor units (cents)."`
	DiscountPercent *string                  `json:"discount_percent,omitempty" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"Line-level discount as a percentage of the line, from 0 to 100, instead of discount_cents."`
	Picks           []SaleBatchPickInputBody `json:"picks,omitempty" maxItems:"100" doc:"Optional manual lot picks in base units. Omit for automatic FEFO allocation."`
}

// SalePaymentInputBody is one payment entry of a POST /sales request.
type SalePaymentInputBody struct {
	Method        string  `json:"method" enum:"cash,nequi,daviplata,bre_b,bank_transfer,debit_card,credit_card,store_credit,on_account" doc:"Payment method."`
	AmountCents   int64   `json:"amount_cents" minimum:"1" maximum:"9007199254740991" doc:"Amount applied to the sale in minor units (cents)."`
	TenderedCents *int64  `json:"tendered_cents,omitempty" minimum:"1" maximum:"9007199254740991" doc:"Cash tendered in minor units (required for cash, omitted for non-cash)."`
	ReferenceCode *string `json:"reference_code,omitempty" maxLength:"100" doc:"Optional payment reference or voucher code."`
}

type createSaleInput struct {
	Body struct {
		ClientSaleID    uuid.UUID              `json:"client_sale_id" doc:"Client-generated UUID for idempotent retries."`
		SessionID       uuid.UUID              `json:"session_id" doc:"Open cash register session ID."`
		OccurredAt      *time.Time             `json:"occurred_at,omitempty" doc:"Optional sale timestamp (RFC 3339). Defaults to server time."`
		CustomerID      *uuid.UUID             `json:"customer_id,omitempty" doc:"Optional active customer ID. Required for store_credit or on_account payments."`
		Buyer           *SaleBuyerInputBody    `json:"buyer,omitempty" doc:"Optional buyer identification snapshot."`
		DiscountCents   int64                  `json:"discount_cents,omitempty" minimum:"0" maximum:"9007199254740991" doc:"Sale-level discount in minor units (cents), distributed proportionally across lines."`
		DiscountPercent *string                `json:"discount_percent,omitempty" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"Sale-level discount as a percentage, from 0 to 100, instead of discount_cents. It applies after the discounts of the lines."`
		TotalCents      *int64                 `json:"total_cents,omitempty" minimum:"0" maximum:"9007199254740991" doc:"Total the client showed, before cash rounding. When sent, a sale with another total returns 409 with the right one. Not included in idempotency hash."`
		Items           []SaleItemInputBody    `json:"items" nullable:"false" minItems:"1" maxItems:"200" doc:"Sale lines."`
		Payments        []SalePaymentInputBody `json:"payments" nullable:"false" minItems:"0" maxItems:"20" doc:"Payments covering total_cents + cash_rounding_cents."`
		Approval        *SupervisorPINBody     `json:"approval,omitempty" doc:"Optional supervisor PIN approval. Not included in idempotency hash."`
	}
}

// SaleItemTaxBody is one tax row recorded on a sale item.
type SaleItemTaxBody struct {
	ID               uuid.UUID `json:"id" doc:"Sale item tax ID."`
	TaxCode          string    `json:"tax_code" enum:"iva,inc,inc_bolsas" doc:"Tax code."`
	BaseCents        *int64    `json:"base_cents" doc:"Tax base in minor units (cents), or null for fixed taxes."`
	Rate             *string   `json:"rate" doc:"Tax rate percentage (3-decimal string), or null for fixed taxes."`
	FixedAmountCents *int64    `json:"fixed_amount_cents" doc:"Fixed tax per base unit in cents, or null for percentage taxes."`
	AmountCents      int64     `json:"amount_cents" doc:"Tax amount in minor units (cents)."`
}

// SaleItemAllocationBody is one stock allocation recorded on a sale item.
type SaleItemAllocationBody struct {
	ID           uuid.UUID  `json:"id" doc:"Allocation ID."`
	ProductID    uuid.UUID  `json:"product_id" doc:"Product ID."`
	BatchID      *uuid.UUID `json:"batch_id" doc:"Lot ID, or null when the product is not tracked by lot."`
	MovementID   uuid.UUID  `json:"movement_id" doc:"Linked sale_out kardex movement ID."`
	BaseQuantity string     `json:"base_quantity" doc:"Quantity deducted from this balance in base units (3-decimal string)."`
	CogsCents    *int64     `json:"cogs_cents,omitempty" required:"false" doc:"Cost of goods sold in minor units (cents), omitted for cashiers."`
}

// SaleItemBody is one line of a stored sale.
type SaleItemBody struct {
	ID                uuid.UUID                `json:"id" doc:"Sale item ID."`
	LineNumber        int32                    `json:"line_number" doc:"1-based line order."`
	ProductID         uuid.UUID                `json:"product_id" doc:"Product ID."`
	PresentationID    uuid.UUID                `json:"presentation_id" doc:"Presentation ID."`
	ProductName       string                   `json:"product_name" doc:"Snapshot of product name."`
	PresentationName  string                   `json:"presentation_name" doc:"Snapshot of presentation name."`
	ConversionFactor  string                   `json:"conversion_factor" doc:"Snapshot of base units per presentation (3-decimal string)."`
	Quantity          string                   `json:"quantity" doc:"Sold quantity in presentations (3-decimal string)."`
	BaseQuantity      string                   `json:"base_quantity" doc:"Sold quantity in base units (3-decimal string)."`
	ListPriceCents    int64                    `json:"list_price_cents" doc:"Catalog list price per presentation in cents."`
	PriceIncludesTax  bool                     `json:"price_includes_tax" doc:"Whether list_price_cents includes tax."`
	DiscountCents     int64                    `json:"discount_cents" doc:"Line-level discount in cents."`
	SaleDiscountCents int64                    `json:"sale_discount_cents" doc:"Line's share of sale-level discount in cents."`
	TaxType           string                   `json:"tax_type" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Line tax classification."`
	TaxBaseCents      int64                    `json:"tax_base_cents" doc:"Taxable base after discounts in cents."`
	TaxAmountCents    int64                    `json:"tax_amount_cents" doc:"Total tax charged on the line in cents."`
	LineTotalCents    int64                    `json:"line_total_cents" doc:"Line total (tax_base_cents + tax_amount_cents) in cents."`
	CogsCents         *int64                   `json:"cogs_cents,omitempty" required:"false" doc:"Total COGS for this line in cents, omitted for cashiers."`
	CreatedAt         time.Time                `json:"created_at" doc:"Creation timestamp."`
	Taxes             []SaleItemTaxBody        `json:"taxes" nullable:"false" doc:"Taxes charged on this line."`
	Allocations       []SaleItemAllocationBody `json:"allocations" nullable:"false" doc:"Kardex stock allocations for this line."`
}

// SalePaymentBody is one payment recorded on a sale.
type SalePaymentBody struct {
	ID            uuid.UUID `json:"id" doc:"Payment ID."`
	Method        string    `json:"method" enum:"cash,nequi,daviplata,bre_b,bank_transfer,debit_card,credit_card,store_credit,on_account" doc:"Payment method."`
	AmountCents   int64     `json:"amount_cents" doc:"Amount applied to the sale in cents."`
	TenderedCents *int64    `json:"tendered_cents" doc:"Cash tendered in cents, or null for non-cash."`
	ChangeCents   *int64    `json:"change_cents" doc:"Cash change returned in cents, or null for non-cash."`
	ReferenceCode *string   `json:"reference_code" doc:"Optional payment reference code."`
	CreatedAt     time.Time `json:"created_at" doc:"Creation timestamp."`
}

// SaleSellerBody is the business as it was registered when it made the sale.
type SaleSellerBody struct {
	LegalName         string `json:"legal_name" doc:"Legal name."`
	DocumentType      string `json:"document_type" enum:"nit,cc,ce,passport,pep,ppt" doc:"Document type."`
	DocumentNumber    string `json:"document_number" doc:"Document number, without the check digit."`
	VerificationDigit *int16 `json:"verification_digit" doc:"Check digit, or null when the document is not a NIT."`
	TaxRegime         string `json:"tax_regime" enum:"responsable_iva,no_responsable" doc:"IVA regime."`
	IsSimpleRegime    bool   `json:"is_simple_regime" doc:"Whether the business was in the simple regime."`
}

// SaleDetailBody is a complete persisted sale with its items and payments.
type SaleDetailBody struct {
	ID                uuid.UUID         `json:"id" doc:"Sale ID."`
	ClientSaleID      uuid.UUID         `json:"client_sale_id" doc:"Client-generated idempotency UUID."`
	SaleNumber        int64             `json:"sale_number" doc:"Sequential internal sale number per business."`
	LocationID        uuid.UUID         `json:"location_id" doc:"Location ID from the session's cash register."`
	RegisterID        uuid.UUID         `json:"register_id" doc:"Cash register ID."`
	SessionID         uuid.UUID         `json:"session_id" doc:"Cash register session ID."`
	FiscalProfileID   uuid.UUID         `json:"fiscal_profile_id" doc:"Fiscal profile revision in force on occurred_at."`
	CustomerID        *uuid.UUID        `json:"customer_id" doc:"Customer ID, or null."`
	BuyerIDType       *string           `json:"buyer_id_type" doc:"Buyer document type, or null."`
	BuyerIDNumber     *string           `json:"buyer_id_number" doc:"Buyer document number, or null."`
	BuyerName         *string           `json:"buyer_name" doc:"Buyer name, or null."`
	BuyerEmail        *string           `json:"buyer_email" doc:"Buyer email, or null."`
	SubtotalCents     int64             `json:"subtotal_cents" doc:"Sum of line tax bases in cents."`
	TaxTotalCents     int64             `json:"tax_total_cents" doc:"Sum of line taxes in cents."`
	TotalCents        int64             `json:"total_cents" doc:"Sale total (subtotal_cents + tax_total_cents) in cents."`
	DiscountCents     int64             `json:"discount_cents" doc:"Sale-level discount in cents."`
	CashRoundingCents int64             `json:"cash_rounding_cents" doc:"Signed $50 COP rounding applied to the cash portion in cents."`
	LineCount         int32             `json:"line_count" doc:"Number of lines in the sale."`
	OccurredAt        time.Time         `json:"occurred_at" doc:"Timestamp when the sale occurred."`
	ReceivedAt        time.Time         `json:"received_at" doc:"Timestamp when the server persisted the sale."`
	CreatedBy         uuid.UUID         `json:"created_by" doc:"User ID that recorded the sale."`
	AuthorizedBy      *uuid.UUID        `json:"authorized_by" doc:"Supervisor that approved the sale, or null."`
	CashierName       string            `json:"cashier_name" doc:"Name of the user that recorded the sale, as it was then."`
	RegisterCode      string            `json:"register_code" doc:"Code of the cash register, as it was then."`
	Seller            SaleSellerBody    `json:"seller" doc:"The business as it was registered then."`
	Items             []SaleItemBody    `json:"items" nullable:"false" doc:"Sale lines ordered by line_number."`
	Payments          []SalePaymentBody `json:"payments" nullable:"false" doc:"Payments applied to this sale."`
}

// CreateSaleOutput wraps SaleDetailBody with 201 Created for new sales and
// 200 OK for idempotent replays.
type CreateSaleOutput struct {
	Status int
	Body   SaleDetailBody
}

// SaleDetailOutput wraps SaleDetailBody for GET /sales/{id}.
type SaleDetailOutput struct {
	Body SaleDetailBody
}

type listSalesInput struct {
	SaleNumber int64  `query:"sale_number" minimum:"1" doc:"Exact internal sale number."`
	DateFrom   string `query:"date_from" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"First day of occurred_at in Colombia, YYYY-MM-DD."`
	DateTo     string `query:"date_to" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Last day of occurred_at in Colombia, YYYY-MM-DD."`
	Limit      int32  `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset     int32  `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

// SaleSummaryBody is one sale of the history.
type SaleSummaryBody struct {
	ID           uuid.UUID `json:"id" doc:"Sale ID."`
	SaleNumber   int64     `json:"sale_number" doc:"Sequential internal sale number per business."`
	OccurredAt   time.Time `json:"occurred_at" doc:"Timestamp when the sale occurred."`
	CashierName  string    `json:"cashier_name" doc:"Name of the user that recorded the sale, as it was then."`
	RegisterCode string    `json:"register_code" doc:"Code of the cash register, as it was then."`
	LineCount    int32     `json:"line_count" doc:"Number of lines in the sale."`
	TotalCents   *int64    `json:"total_cents,omitempty" required:"false" doc:"Sale total in cents, omitted for cashiers."`
}

// SaleListOutput is a page of the sales history.
type SaleListOutput struct {
	Body struct {
		Items []SaleSummaryBody `json:"items" nullable:"false" doc:"Sales, newest first."`
		Total int64             `json:"total" doc:"Sales that match the filters."`
	}
}

func registerSales(api huma.API, db database.Beginner) {
	posStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier)
	tags := []string{"Sales"}

	saleDetailSchema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[SaleDetailBody](), true, "")
	errModelSchema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")

	huma.Register(api, huma.Operation{
		OperationID: "create-sale",
		Method:      http.MethodPost,
		Path:        "/sales",
		Summary:     "Register a POS sale atomically",
		Description: fmt.Sprintf(
			"Computes pricing, taxes, and $50 COP cash rounding server-side, deducts stock from the kardex (FEFO or manual picks), and records the sale in one transaction. Returns 201 on creation and 200 on an idempotent replay with the same client_sale_id and payload, or 409 if client_sale_id was reused with a different payload, with that sale's sale_id and sale_number in the error's value. COGS fields are omitted for cashiers. Supervisor PIN approval returns 403 on wrong PIN and 429 after %d failed attempts.",
			auth.PINMaxAttempts,
		),
		Tags:          tags,
		Security:      posStaff,
		DefaultStatus: http.StatusCreated,
		Responses: map[string]*huma.Response{
			"200": {
				Description: "Existing sale returned for an idempotent replay",
				Content: map[string]*huma.MediaType{
					"application/json": {Schema: saleDetailSchema},
				},
			},
			"default": {
				Description: "Error",
				Content: map[string]*huma.MediaType{
					"application/problem+json": {Schema: errModelSchema},
				},
			},
		},
	}, func(ctx context.Context, input *createSaleInput) (*CreateSaleOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}

		var buyer *sales.BuyerInput
		if input.Body.Buyer != nil {
			buyer = &sales.BuyerInput{
				IDType:   input.Body.Buyer.IDType,
				IDNumber: input.Body.Buyer.IDNumber,
				Name:     input.Body.Buyer.Name,
				Email:    input.Body.Buyer.Email,
			}
		}

		items := make([]sales.SaleItemInput, len(input.Body.Items))
		for i, it := range input.Body.Items {
			var picks []sales.BatchPickInput
			if len(it.Picks) > 0 {
				picks = make([]sales.BatchPickInput, len(it.Picks))
				for j, pk := range it.Picks {
					picks[j] = sales.BatchPickInput{BatchID: pk.BatchID, Quantity: pk.Quantity}
				}
			}
			items[i] = sales.SaleItemInput{
				PresentationID:  it.PresentationID,
				Quantity:        it.Quantity,
				DiscountCents:   it.DiscountCents,
				DiscountPercent: it.DiscountPercent,
				Picks:           picks,
			}
		}

		payments := make([]sales.PaymentInput, len(input.Body.Payments))
		for i, pay := range input.Body.Payments {
			payments[i] = sales.PaymentInput{
				Method:        pos.PaymentMethod(pay.Method),
				AmountCents:   pay.AmountCents,
				TenderedCents: pay.TenderedCents,
				ReferenceCode: pay.ReferenceCode,
			}
		}

		var approval *sales.SupervisorPIN
		if input.Body.Approval != nil {
			approval = &sales.SupervisorPIN{
				UserID: input.Body.Approval.UserID,
				PIN:    input.Body.Approval.PIN,
			}
		}

		detail, created, err := sales.CreateSale(ctx, db, sales.CreateSaleInput{
			ClientSaleID:    input.Body.ClientSaleID,
			SessionID:       input.Body.SessionID,
			OccurredAt:      input.Body.OccurredAt,
			CustomerID:      input.Body.CustomerID,
			Buyer:           buyer,
			DiscountCents:   input.Body.DiscountCents,
			DiscountPercent: input.Body.DiscountPercent,
			TotalCents:      input.Body.TotalCents,
			Items:           items,
			Payments:        payments,
			Approval:        approval,
		})
		if err != nil {
			return nil, mapSalesError(err)
		}

		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		includeCosts := auth.HasRole(p.Role, auth.RoleOwner, auth.RoleAdmin)
		return &CreateSaleOutput{
			Status: status,
			Body:   saleDetailToBody(detail, includeCosts),
		}, nil
	})

	registerReturns(api, db)

	huma.Register(api, huma.Operation{
		OperationID: "list-sales",
		Method:      http.MethodGet,
		Path:        "/sales",
		Summary:     "List sales, newest first",
		Description: "Finds past sales to reprint their receipts. A cashier gets only the sales they recorded, without totals, so the list does not show other users' sales or add a shift up at a glance.",
		Tags:        tags,
		Security:    posStaff,
	}, func(ctx context.Context, input *listSalesInput) (*SaleListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		filter := sales.ListSalesFilter{
			CreatedBy: ownSalesOnly(p),
			DateFrom:  input.DateFrom,
			DateTo:    input.DateTo,
			Limit:     input.Limit,
			Offset:    input.Offset,
		}
		if input.SaleNumber > 0 {
			filter.SaleNumber = &input.SaleNumber
		}
		page, err := sales.ListSales(ctx, db, p.TenantID, filter)
		if err != nil {
			var ve *sales.ValidationError
			if errors.As(err, &ve) {
				return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
					Location: "query." + ve.Field,
					Message:  ve.Message,
				})
			}
			return nil, mapSalesError(err)
		}
		includeTotals := auth.HasRole(p.Role, auth.RoleOwner, auth.RoleAdmin)
		out := &SaleListOutput{}
		out.Body.Total = page.Total
		out.Body.Items = make([]SaleSummaryBody, len(page.Items))
		for i, s := range page.Items {
			out.Body.Items[i] = SaleSummaryBody{
				ID:           s.ID,
				SaleNumber:   s.SaleNumber,
				OccurredAt:   s.OccurredAt,
				CashierName:  s.CashierName,
				RegisterCode: s.RegisterCode,
				LineCount:    s.LineCount,
			}
			if includeTotals {
				total := s.TotalCents
				out.Body.Items[i].TotalCents = &total
			}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-sale",
		Method:      http.MethodGet,
		Path:        "/sales/{id}",
		Summary:     "Get a sale by ID",
		Description: "Returns the sale header, lines, taxes, stock allocations, payments, and the seller, cashier, and register as they were then: everything its receipt prints. A cashier can open only the sales they recorded, and gets 404 for any other. COGS fields are omitted for cashiers.",
		Tags:        tags,
		Security:    posStaff,
	}, func(ctx context.Context, input *idPathInput) (*SaleDetailOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		detail, err := sales.GetSale(ctx, db, p.TenantID, input.ID, ownSalesOnly(p))
		if err != nil {
			return nil, mapSalesError(err)
		}
		includeCosts := auth.HasRole(p.Role, auth.RoleOwner, auth.RoleAdmin)
		return &SaleDetailOutput{Body: saleDetailToBody(detail, includeCosts)}, nil
	})
}

// ownSalesOnly returns the user whose sales p is limited to reading, or nil for
// an owner or admin, who read every sale of the business.
func ownSalesOnly(p auth.Principal) *uuid.UUID {
	if auth.HasRole(p.Role, auth.RoleOwner, auth.RoleAdmin) {
		return nil
	}
	return &p.UserID
}

func saleDetailToBody(d sales.SaleDetail, includeCosts bool) SaleDetailBody {
	items := make([]SaleItemBody, len(d.Items))
	for i, it := range d.Items {
		taxes := make([]SaleItemTaxBody, len(it.Taxes))
		for j, t := range it.Taxes {
			taxes[j] = SaleItemTaxBody(t)
		}
		allocs := make([]SaleItemAllocationBody, len(it.Allocations))
		for j, a := range it.Allocations {
			ab := SaleItemAllocationBody{
				ID:           a.ID,
				ProductID:    a.ProductID,
				BatchID:      a.BatchID,
				MovementID:   a.MovementID,
				BaseQuantity: a.BaseQuantity,
			}
			if includeCosts {
				c := a.CogsCents
				ab.CogsCents = &c
			}
			allocs[j] = ab
		}
		ib := SaleItemBody{
			ID:                it.ID,
			LineNumber:        it.LineNumber,
			ProductID:         it.ProductID,
			PresentationID:    it.PresentationID,
			ProductName:       it.ProductName,
			PresentationName:  it.PresentationName,
			ConversionFactor:  it.ConversionFactor,
			Quantity:          it.Quantity,
			BaseQuantity:      it.BaseQuantity,
			ListPriceCents:    it.ListPriceCents,
			PriceIncludesTax:  it.PriceIncludesTax,
			DiscountCents:     it.DiscountCents,
			SaleDiscountCents: it.SaleDiscountCents,
			TaxType:           it.TaxType,
			TaxBaseCents:      it.TaxBaseCents,
			TaxAmountCents:    it.TaxAmountCents,
			LineTotalCents:    it.LineTotalCents,
			CreatedAt:         it.CreatedAt,
			Taxes:             taxes,
			Allocations:       allocs,
		}
		if includeCosts {
			c := it.CogsCents
			ib.CogsCents = &c
		}
		items[i] = ib
	}

	payments := make([]SalePaymentBody, len(d.Payments))
	for i, p := range d.Payments {
		payments[i] = SalePaymentBody(p)
	}

	return SaleDetailBody{
		ID:                d.ID,
		ClientSaleID:      d.ClientSaleID,
		SaleNumber:        d.SaleNumber,
		LocationID:        d.LocationID,
		RegisterID:        d.RegisterID,
		SessionID:         d.SessionID,
		FiscalProfileID:   d.FiscalProfileID,
		CustomerID:        d.CustomerID,
		BuyerIDType:       d.BuyerIDType,
		BuyerIDNumber:     d.BuyerIDNumber,
		BuyerName:         d.BuyerName,
		BuyerEmail:        d.BuyerEmail,
		SubtotalCents:     d.SubtotalCents,
		TaxTotalCents:     d.TaxTotalCents,
		TotalCents:        d.TotalCents,
		DiscountCents:     d.DiscountCents,
		CashRoundingCents: d.CashRoundingCents,
		LineCount:         d.LineCount,
		OccurredAt:        d.OccurredAt,
		ReceivedAt:        d.ReceivedAt,
		CreatedBy:         d.CreatedBy,
		AuthorizedBy:      d.AuthorizedBy,
		CashierName:       d.CashierName,
		RegisterCode:      d.RegisterCode,
		Seller:            SaleSellerBody(d.Seller),
		Items:             items,
		Payments:          payments,
	}
}

func mapSalesError(err error) error {
	var (
		ve           *sales.ValidationError
		insufficient *inventory.InsufficientStockError
		mismatch     *sales.TotalMismatchError
		conflict     *sales.IdempotencyConflictError
		inactive     *sales.InactivePresentationError
		expiredPick  *inventory.ExpiredPickError
	)
	switch {
	case errors.As(err, &ve):
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: "body." + ve.Field,
			Message:  ve.Message,
		})
	case errors.Is(err, sales.ErrNotFound):
		return huma.Error404NotFound("sale not found")
	case errors.Is(err, sales.ErrSessionNotFound):
		return huma.Error404NotFound("cash session not found")
	case errors.Is(err, sales.ErrSessionClosed):
		return huma.Error409Conflict("cash session is closed")
	case errors.Is(err, sales.ErrCustomerNotFound):
		return huma.Error404NotFound("customer not found")
	case errors.Is(err, sales.ErrPresentationNotFound):
		return huma.Error404NotFound("presentation not found")
	case errors.As(err, &inactive):
		const msg = "presentation or product is inactive"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{
			Location: fmt.Sprintf("body.items[%d].presentation_id", inactive.Line),
			Message:  msg,
		})
	case errors.As(err, &conflict):
		const msg = "client_sale_id already used with a different request"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{
			Location: "body.client_sale_id",
			Message:  msg,
			Value:    map[string]any{"sale_id": conflict.SaleID, "sale_number": conflict.SaleNumber},
		})
	case errors.Is(err, sales.ErrPaymentMismatch):
		const msg = "payments do not match sale total plus cash rounding"
		return huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{
			Location: "body.payments",
			Message:  msg,
		})
	case errors.As(err, &mismatch):
		const msg = "sale total changed"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{
			Location: "body.total_cents",
			Message:  msg,
			Value:    map[string]int64{"total_cents": mismatch.TotalCents},
		})
	case errors.Is(err, sales.ErrApprovalRequired):
		return huma.Error403Forbidden("supervisor approval required")
	case errors.Is(err, sales.ErrDiscountTooLarge):
		const msg = "discount exceeds the amount it applies to"
		return huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{
			Location: "body.discount_cents",
			Message:  msg,
		})
	case errors.As(err, &insufficient):
		message := "insufficient stock for product"
		value := map[string]string{
			"product_id": insufficient.ProductID.String(),
			"available":  inventory.FormatQuantity(insufficient.AvailableMilli),
			"requested":  inventory.FormatQuantity(insufficient.RequestedMilli),
		}
		if expired := insufficient.ExpiredMilli; expired > 0 {
			value["expired_quantity"] = inventory.FormatQuantity(expired)
			if insufficient.AvailableMilli == 0 || insufficient.AvailableMilli+expired >= insufficient.RequestedMilli {
				message = "insufficient unexpired stock for product; expired lots cannot be sold"
			}
		}
		location := "body.items"
		if insufficient.Line != nil {
			location = fmt.Sprintf("body.items[%d]", *insufficient.Line)
			if insufficient.Pick != nil {
				location += fmt.Sprintf(".picks[%d].batch_id", *insufficient.Pick)
				value["batch_id"] = insufficient.BatchID.String()
			}
		}
		return huma.Error409Conflict("insufficient stock", &huma.ErrorDetail{
			Location: location,
			Message:  message,
			Value:    value,
		})
	case errors.As(err, &expiredPick):
		const msg = "lot is expired"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{
			Location: fmt.Sprintf("body.items[%d].picks[%d].batch_id", expiredPick.Line, expiredPick.Pick),
			Message:  msg,
		})
	case errors.Is(err, inventory.ErrBatchExpired):
		return huma.Error409Conflict("lot is expired")
	case errors.Is(err, inventory.ErrBatchNotAllowed):
		return huma.Error409Conflict("product is not tracked by lot")
	case errors.Is(err, inventory.ErrBatchNotFound):
		return huma.Error404NotFound("lot not found")
	case errors.Is(err, inventory.ErrProductNotFound):
		return huma.Error404NotFound("product not found")
	case errors.Is(err, auth.ErrInvalidPIN):
		return huma.Error403Forbidden("invalid PIN")
	case errors.Is(err, auth.ErrPINLocked):
		return huma.Error429TooManyRequests("too many failed PIN attempts, try again later")
	case errors.Is(err, auth.ErrLoginBusy):
		return errPINBusy()
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}
