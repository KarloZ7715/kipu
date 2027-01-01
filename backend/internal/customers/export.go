package customers

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// The types below are the copy of their data that a customer receives. They are
// their own on purpose: never add costs, margins, approvals, or the people who
// worked a sale, which a sale's detail holds.

// Export is everything the business holds about one customer.
type Export struct {
	Business   ExportBusiness   `json:"business" doc:"Who holds the data."`
	ExportedAt time.Time        `json:"exported_at" doc:"When the copy was made."`
	Customer   ExportedCustomer `json:"customer" doc:"The customer's data."`
	History    []ExportEvent    `json:"history" nullable:"false" doc:"What was done with the data, newest first."`
	Sales      []ExportSale     `json:"sales" nullable:"false" doc:"The customer's sales, oldest first."`
}

// ExportBusiness is the business responsible for the data.
type ExportBusiness struct {
	LegalName      string  `json:"legal_name" doc:"Legal name."`
	PrivacyContact *string `json:"privacy_contact" doc:"Where to send requests about the data, or null."`
}

// ExportedCustomer is the customer's current data and why it is held.
type ExportedCustomer struct {
	ID                   uuid.UUID  `json:"id" doc:"Customer ID."`
	DocumentType         string     `json:"document_type" doc:"Document type."`
	DocumentNumber       string     `json:"document_number" doc:"Document number."`
	Name                 string     `json:"name" doc:"Name or business name."`
	Email                *string    `json:"email" doc:"Email, or null."`
	DataBasis            string     `json:"data_basis" doc:"consent or legal_obligation."`
	DataPurpose          string     `json:"data_purpose" doc:"Current purpose."`
	Purposes             []string   `json:"purposes" nullable:"false" doc:"Every recorded purpose."`
	ConsentAt            *time.Time `json:"consent_at" doc:"When the current consent was given, or null."`
	ConsentPolicyVersion *string    `json:"consent_policy_version" doc:"Notice version consented to, or null."`
	CreatedAt            time.Time  `json:"created_at" doc:"When the customer was first recorded."`
}

// ExportEvent is one entry of the history.
type ExportEvent struct {
	Kind          string    `json:"kind" doc:"authorized, legal_basis, corrected, exported, or suppressed."`
	DataBasis     *string   `json:"data_basis" doc:"Basis recorded, or null."`
	DataPurpose   *string   `json:"data_purpose" doc:"Purpose recorded, or null."`
	PolicyVersion *string   `json:"policy_version" doc:"Notice version, or null."`
	ChangedFields []string  `json:"changed_fields" doc:"Names of the corrected fields, or null."`
	CreatedAt     time.Time `json:"created_at" doc:"When it happened."`
}

// ExportBuyer is the buyer as a receipt printed it.
type ExportBuyer struct {
	DocumentType   string  `json:"document_type" doc:"Document type."`
	DocumentNumber string  `json:"document_number" doc:"Document number."`
	Name           string  `json:"name" doc:"Name."`
	Email          *string `json:"email" doc:"Email, or null."`
}

// ExportItem is one line of a sale.
type ExportItem struct {
	Product           string `json:"product" doc:"Product name."`
	Presentation      string `json:"presentation" doc:"Presentation name."`
	Quantity          string `json:"quantity" doc:"Quantity in presentations (3-decimal string)."`
	UnitPriceCents    int64  `json:"unit_price_cents" doc:"List price of one presentation."`
	PriceIncludesTax  bool   `json:"price_includes_tax" doc:"Whether the price includes tax."`
	DiscountCents     int64  `json:"discount_cents" doc:"Discount of the line."`
	SaleDiscountCents int64  `json:"sale_discount_cents" doc:"Share of the discount on the whole sale."`
	TaxType           string `json:"tax_type" doc:"Tax treatment."`
	TaxBaseCents      int64  `json:"tax_base_cents" doc:"Taxable base."`
	TaxCents          int64  `json:"tax_cents" doc:"Taxes charged."`
	TotalCents        int64  `json:"total_cents" doc:"Line total."`
}

// ExportPayment is one payment or refund.
type ExportPayment struct {
	Method      string  `json:"method" doc:"Payment method."`
	AmountCents int64   `json:"amount_cents" doc:"Amount."`
	Reference   *string `json:"reference" doc:"Transaction reference, or null."`
}

// ExportReturnItem is what came back of one line.
type ExportReturnItem struct {
	Product      string `json:"product" doc:"Product name."`
	Presentation string `json:"presentation" doc:"Presentation name."`
	BaseQuantity string `json:"base_quantity" doc:"Quantity returned in base units (3-decimal string)."`
	TaxCents     int64  `json:"tax_cents" doc:"Taxes given back."`
	TotalCents   int64  `json:"total_cents" doc:"Amount of the returned goods."`
}

// ExportReturn is a return or void of a sale.
type ExportReturn struct {
	Kind          string             `json:"kind" doc:"return or void."`
	CreatedAt     time.Time          `json:"created_at" doc:"When it was made."`
	SubtotalCents int64              `json:"subtotal_cents" doc:"Tax bases returned."`
	TaxCents      int64              `json:"tax_cents" doc:"Taxes returned."`
	TotalCents    int64              `json:"total_cents" doc:"Amount returned."`
	RoundingCents int64              `json:"rounding_cents" doc:"Cash rounding of the refund."`
	Items         []ExportReturnItem `json:"items" nullable:"false" doc:"Returned lines."`
	Refunds       []ExportPayment    `json:"refunds" nullable:"false" doc:"How the money went back."`
}

// ExportSale is one sale of the customer.
type ExportSale struct {
	SaleNumber        int64           `json:"sale_number" doc:"Internal sale number."`
	OccurredAt        time.Time       `json:"occurred_at" doc:"When it happened."`
	Buyer             *ExportBuyer    `json:"buyer" doc:"The buyer the receipt printed, or null."`
	Items             []ExportItem    `json:"items" nullable:"false" doc:"Lines."`
	SubtotalCents     int64           `json:"subtotal_cents" doc:"Sum of tax bases."`
	TaxCents          int64           `json:"tax_cents" doc:"Sum of taxes."`
	DiscountCents     int64           `json:"discount_cents" doc:"Discount on the whole sale."`
	TotalCents        int64           `json:"total_cents" doc:"Sale total."`
	CashRoundingCents int64           `json:"cash_rounding_cents" doc:"Cash rounding."`
	Payments          []ExportPayment `json:"payments" nullable:"false" doc:"Payments."`
	Returns           []ExportReturn  `json:"returns" nullable:"false" doc:"Returns and voids."`
}

// ExportCustomer returns the copy of an active customer's data, and records that
// it was made.
func ExportCustomer(ctx context.Context, db database.Beginner, p auth.Principal, customerID uuid.UUID) (Export, error) {
	var out Export
	err := database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Keeps a suppression waiting until the copy is recorded.
		c, err := q.LockCustomerForSale(ctx, store.LockCustomerForSaleParams{TenantID: p.TenantID, ID: customerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("customers: lock customer: %w", err)
		}
		if err := q.CreateCustomerDataEvent(ctx, store.CreateCustomerDataEventParams{
			TenantID: p.TenantID, CustomerID: customerID, Kind: eventExported, CreatedBy: p.UserID,
		}); err != nil {
			return fmt.Errorf("customers: record export: %w", err)
		}

		name, err := fiscal.BusinessName(ctx, tx, p.TenantID)
		if err != nil {
			return fmt.Errorf("customers: get business name: %w", err)
		}
		tenant, err := q.GetTenant(ctx, p.TenantID)
		if err != nil {
			return fmt.Errorf("customers: get tenant: %w", err)
		}
		pr, err := profile(ctx, q, c)
		if err != nil {
			return err
		}

		out = Export{
			Business:   ExportBusiness{LegalName: name, PrivacyContact: tenant.PrivacyContact},
			ExportedAt: time.Now(),
			Customer: ExportedCustomer{
				ID: pr.ID, DocumentType: pr.DocumentType, DocumentNumber: pr.DocumentNumber, Name: pr.Name,
				Email: pr.Email, DataBasis: pr.DataBasis, DataPurpose: pr.DataPurpose, Purposes: pr.Purposes,
				ConsentAt: pr.ConsentAt, ConsentPolicyVersion: pr.ConsentPolicyVersion, CreatedAt: pr.CreatedAt,
			},
			History: make([]ExportEvent, len(pr.History)),
		}
		for i, e := range pr.History {
			out.History[i] = ExportEvent{
				Kind: e.Kind, DataBasis: e.DataBasis, DataPurpose: e.DataPurpose,
				PolicyVersion: e.PolicyVersion, ChangedFields: e.ChangedFields, CreatedAt: e.CreatedAt,
			}
		}
		out.Sales, err = exportSales(ctx, q, p.TenantID, customerID)
		return err
	})
	if err != nil {
		return Export{}, err
	}
	return out, nil
}

// exportSales reads every sale of the customer with its lines, payments, and
// returns, in one query for each.
func exportSales(ctx context.Context, q *store.Queries, tenantID, customerID uuid.UUID) ([]ExportSale, error) {
	sales, err := q.ListCustomerSales(ctx, store.ListCustomerSalesParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list sales: %w", err)
	}
	items, err := q.ListCustomerSaleItems(ctx, store.ListCustomerSaleItemsParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list sale items: %w", err)
	}
	payments, err := q.ListCustomerSalePayments(ctx, store.ListCustomerSalePaymentsParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list sale payments: %w", err)
	}
	returns, err := q.ListCustomerSaleReturns(ctx, store.ListCustomerSaleReturnsParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list returns: %w", err)
	}
	returnItems, err := q.ListCustomerSaleReturnItems(ctx, store.ListCustomerSaleReturnItemsParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list return items: %w", err)
	}
	refunds, err := q.ListCustomerSaleRefunds(ctx, store.ListCustomerSaleRefundsParams{TenantID: tenantID, CustomerID: customerID})
	if err != nil {
		return nil, fmt.Errorf("customers: list refunds: %w", err)
	}

	itemsBySale := make(map[uuid.UUID][]ExportItem, len(sales))
	for _, i := range items {
		itemsBySale[i.SaleID] = append(itemsBySale[i.SaleID], ExportItem{
			Product: i.ProductName, Presentation: i.PresentationName, Quantity: i.Quantity,
			UnitPriceCents: i.ListPriceCents, PriceIncludesTax: i.PriceIncludesTax,
			DiscountCents: i.DiscountCents, SaleDiscountCents: i.SaleDiscountCents,
			TaxType: i.TaxType, TaxBaseCents: i.TaxBaseCents, TaxCents: i.TaxAmountCents,
			TotalCents: i.LineTotalCents,
		})
	}
	paymentsBySale := make(map[uuid.UUID][]ExportPayment, len(sales))
	for _, p := range payments {
		paymentsBySale[p.SaleID] = append(paymentsBySale[p.SaleID], ExportPayment{
			Method: p.Method, AmountCents: p.AmountCents, Reference: p.ReferenceCode,
		})
	}
	itemsByReturn := make(map[uuid.UUID][]ExportReturnItem, len(returns))
	for _, i := range returnItems {
		itemsByReturn[i.ReturnID] = append(itemsByReturn[i.ReturnID], ExportReturnItem{
			Product: i.ProductName, Presentation: i.PresentationName, BaseQuantity: i.BaseQuantity,
			TaxCents: i.TaxAmountCents, TotalCents: i.TotalCents,
		})
	}
	refundsByReturn := make(map[uuid.UUID][]ExportPayment, len(returns))
	for _, f := range refunds {
		refundsByReturn[f.ReturnID] = append(refundsByReturn[f.ReturnID], ExportPayment{
			Method: f.Method, AmountCents: f.AmountCents, Reference: f.ReferenceCode,
		})
	}
	returnsBySale := make(map[uuid.UUID][]ExportReturn, len(returns))
	for _, r := range returns {
		returnsBySale[r.SaleID] = append(returnsBySale[r.SaleID], ExportReturn{
			Kind: r.Kind, CreatedAt: r.CreatedAt,
			SubtotalCents: r.SubtotalCents, TaxCents: r.TaxTotalCents, TotalCents: r.TotalCents,
			RoundingCents: r.RoundingCents,
			Items:         orEmpty(itemsByReturn[r.ID]), Refunds: orEmpty(refundsByReturn[r.ID]),
		})
	}

	out := make([]ExportSale, len(sales))
	for i, s := range sales {
		var buyer *ExportBuyer
		if s.BuyerName != nil {
			buyer = &ExportBuyer{
				DocumentType: deref(s.BuyerDocumentType), DocumentNumber: deref(s.BuyerDocumentNumber),
				Name: *s.BuyerName, Email: s.BuyerEmail,
			}
		}
		out[i] = ExportSale{
			SaleNumber: s.SaleNumber, OccurredAt: s.OccurredAt, Buyer: buyer,
			SubtotalCents: s.SubtotalCents, TaxCents: s.TaxTotalCents, DiscountCents: s.DiscountCents,
			TotalCents: s.TotalCents, CashRoundingCents: s.CashRoundingCents,
			Items: orEmpty(itemsBySale[s.ID]), Payments: orEmpty(paymentsBySale[s.ID]),
			Returns: orEmpty(returnsBySale[s.ID]),
		}
	}
	return out, nil
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
