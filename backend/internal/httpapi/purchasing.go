package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/purchasing"
)

// SupplierBody is the JSON representation of a merchandise supplier.
type SupplierBody struct {
	ID          uuid.UUID `json:"id" doc:"Supplier ID."`
	Name        string    `json:"name" doc:"Supplier name unique within the tenant."`
	NIT         *string   `json:"nit" doc:"Optional normalized NIT unique within the tenant."`
	ContactName *string   `json:"contact_name" doc:"Optional primary contact person."`
	Phone       *string   `json:"phone" doc:"Optional phone number."`
	Email       *string   `json:"email" doc:"Optional email address."`
	Address     *string   `json:"address" doc:"Optional street address."`
	IsActive    bool      `json:"is_active" doc:"Whether the supplier can be used in new purchases."`
	CreatedAt   time.Time `json:"created_at" doc:"Creation timestamp."`
	UpdatedAt   time.Time `json:"updated_at" doc:"Last update timestamp."`
}

// SupplierOutput wraps a single SupplierBody.
type SupplierOutput struct {
	Body SupplierBody
}

// SupplierListOutput wraps a paginated list of suppliers.
type SupplierListOutput struct {
	Body struct {
		Items []SupplierBody `json:"items" nullable:"false" doc:"Suppliers matching the filter."`
		Total int64          `json:"total" doc:"Total number of matching suppliers."`
	}
}

// PurchaseBody is the JSON representation of a posted purchase reception header.
type PurchaseBody struct {
	ID                    uuid.UUID `json:"id" doc:"Purchase ID."`
	SupplierID            uuid.UUID `json:"supplier_id" doc:"Supplier ID."`
	SupplierName          string    `json:"supplier_name" doc:"Supplier name."`
	LocationID            uuid.UUID `json:"location_id" doc:"Receiving location ID."`
	LocationName          string    `json:"location_name" doc:"Receiving location name."`
	SupplierInvoiceNumber *string   `json:"supplier_invoice_number" doc:"Optional supplier invoice number."`
	PurchasedOn           string    `json:"purchased_on" doc:"Purchase date (YYYY-MM-DD)."`
	Status                string    `json:"status" enum:"received,reversed" doc:"Purchase status."`
	FiscalProfileID       uuid.UUID `json:"fiscal_profile_id" doc:"Fiscal profile in force on purchased_on."`
	SubtotalCents         int64     `json:"subtotal_cents" doc:"Sum of tax_base_cents."`
	TaxTotalCents         int64     `json:"tax_total_cents" doc:"Sum of tax_amount_cents."`
	TotalCents            int64     `json:"total_cents" doc:"Sum of line_total_cents in minor currency units (cents)."`
	CreatedBy             uuid.UUID `json:"created_by" doc:"User ID that recorded the reception."`
	CreatedByName         string    `json:"created_by_name" doc:"Full name of the user that recorded the reception."`
	CreatedAt             time.Time `json:"created_at" doc:"Reception timestamp."`

	Reversal *PurchaseReversalBody `json:"reversal,omitempty" required:"false" doc:"Who reversed the purchase, when, and why. Present when status is reversed."`
}

// PurchaseReversalBody is who undid a purchase, when, and why.
type PurchaseReversalBody struct {
	ID            uuid.UUID `json:"id" doc:"Reversal ID."`
	Reason        string    `json:"reason" doc:"Why the purchase was reversed."`
	CreatedBy     uuid.UUID `json:"created_by" doc:"User ID that reversed it."`
	CreatedByName string    `json:"created_by_name" doc:"Full name of the user that reversed it."`
	CreatedAt     time.Time `json:"created_at" doc:"Reversal timestamp."`
}

// PurchaseReversalBalanceBody is what a reversal does to one balance.
type PurchaseReversalBalanceBody struct {
	LocationID     uuid.UUID  `json:"location_id" doc:"Location ID."`
	LocationName   string     `json:"location_name" doc:"Location name."`
	ProductID      uuid.UUID  `json:"product_id" doc:"Product ID."`
	ProductName    string     `json:"product_name" doc:"Product name."`
	BaseUnit       string     `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base inventory unit."`
	BatchID        *uuid.UUID `json:"batch_id" doc:"Lot ID, or null for untracked stock."`
	LotCode        *string    `json:"lot_code" doc:"Lot code, or null for untracked stock."`
	QuantityBefore string     `json:"quantity_before" doc:"Current stock in base units (3-decimal string)."`
	AvgCostBefore  string     `json:"avg_cost_before" doc:"Current average cost per base unit in pesos (6-decimal string)."`
	QuantityAfter  string     `json:"quantity_after" doc:"Stock left after reversing, in base units (3-decimal string)."`
	AvgCostAfter   *string    `json:"avg_cost_after" doc:"Average cost after reversing (6-decimal string), or null when this balance blocks the reversal."`
}

// PurchaseReversalBlockerBody is one reason why one balance blocks a reversal.
type PurchaseReversalBlockerBody struct {
	Code       string     `json:"code" enum:"insufficient_quantity,negative_value,value_without_stock,stock_depleted_since,cost_corrected_since,batch_expired,cost_out_of_range" doc:"Why the reversal is blocked."`
	Remedy     string     `json:"remedy" enum:"cost_adjustment,dispose_batch" doc:"What to do instead."`
	LocationID uuid.UUID  `json:"location_id" doc:"Location ID."`
	ProductID  uuid.UUID  `json:"product_id" doc:"Product ID."`
	BatchID    *uuid.UUID `json:"batch_id" doc:"Lot ID, or null for untracked stock."`
	Message    string     `json:"message" doc:"Explanation."`
}

// PurchaseReversalPreviewOutput is what reversing a purchase would do.
type PurchaseReversalPreviewOutput struct {
	Body struct {
		PurchaseID uuid.UUID                     `json:"purchase_id" doc:"Purchase ID."`
		CanReverse bool                          `json:"can_reverse" doc:"Whether there are no blockers."`
		Balances   []PurchaseReversalBalanceBody `json:"balances" nullable:"false" doc:"Effect on each location, product, and lot."`
		Blockers   []PurchaseReversalBlockerBody `json:"blockers" nullable:"false" doc:"Every reason why the purchase cannot be reversed."`
	}
}

// PurchaseItemBody is one line of a posted purchase reception.
type PurchaseItemBody struct {
	ID               uuid.UUID  `json:"id" doc:"Purchase item ID."`
	LineNumber       int32      `json:"line_number" doc:"1-based line order inside the purchase."`
	ProductID        uuid.UUID  `json:"product_id" doc:"Product ID."`
	ProductName      string     `json:"product_name" doc:"Product name."`
	BaseUnit         string     `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base inventory unit."`
	PresentationID   uuid.UUID  `json:"presentation_id" doc:"Presentation ID."`
	PresentationName string     `json:"presentation_name" doc:"Presentation name."`
	MovementID       uuid.UUID  `json:"movement_id" doc:"Linked purchase_in kardex movement ID."`
	Quantity         string     `json:"quantity" doc:"Received quantity in presentations (3-decimal string)."`
	ConversionFactor string     `json:"conversion_factor" doc:"Snapshot of base units per presentation (3-decimal string)."`
	BaseQuantity     string     `json:"base_quantity" doc:"Converted base-unit quantity added to stock (3-decimal string)."`
	UnitCostCents    int64      `json:"unit_cost_cents" doc:"Unit cost per presentation in minor currency units (cents)."`
	BaseUnitCost     string     `json:"base_unit_cost" doc:"Converted unit cost per base unit in pesos (6-decimal string)."`
	LineTotalCents   int64      `json:"line_total_cents" doc:"Tax base plus tax amount in minor currency units (cents)."`
	TaxType          string     `json:"tax_type" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Tax the supplier charged."`
	TaxRate          string     `json:"tax_rate" doc:"Tax rate percentage (2-decimal string)."`
	CostIncludesTax  bool       `json:"cost_includes_tax" doc:"Whether unit_cost_cents includes the tax."`
	TaxBaseCents     int64      `json:"tax_base_cents" doc:"Line amount before tax (cents)."`
	TaxAmountCents   int64      `json:"tax_amount_cents" doc:"Line tax (cents)."`
	TaxDeductible    bool       `json:"tax_deductible" doc:"Whether the tax is deductible IVA, left out of the inventory cost."`
	BatchID          *uuid.UUID `json:"batch_id" doc:"Received lot, for a product tracked by lot."`
	LotCode          *string    `json:"lot_code" doc:"Lot code of the received lot."`
	ExpiresOn        *string    `json:"expires_on" doc:"Expiry date of the received lot (YYYY-MM-DD)."`
	CreatedAt        time.Time  `json:"created_at" doc:"Creation timestamp."`
}

// PurchaseDetailBody is a purchase header together with its items.
type PurchaseDetailBody struct {
	PurchaseBody
	Items []PurchaseItemBody `json:"items" nullable:"false" doc:"Ordered lines belonging to this purchase."`
}

// PurchaseDetailOutput wraps PurchaseDetailBody.
type PurchaseDetailOutput struct {
	Body PurchaseDetailBody
}

// PurchaseListOutput wraps a paginated list of purchases.
type PurchaseListOutput struct {
	Body struct {
		Items []PurchaseBody `json:"items" nullable:"false" doc:"Purchases ordered by purchased_on descending."`
		Total int64          `json:"total" doc:"Total number of matching purchases."`
	}
}

type listSuppliersInput struct {
	Q        string `query:"q" maxLength:"120" doc:"Search by supplier name or NIT."`
	IsActive string `query:"is_active" enum:"true,false" doc:"Filter by active status (true or false)."`
	Limit    int32  `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset   int32  `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

type supplierCreateInput struct {
	Body struct {
		Name        string  `json:"name" minLength:"1" maxLength:"120" doc:"Supplier name."`
		NIT         *string `json:"nit,omitempty" maxLength:"32" doc:"Optional tax ID (dots and spaces are normalized away)."`
		ContactName *string `json:"contact_name,omitempty" maxLength:"120" doc:"Optional contact person."`
		Phone       *string `json:"phone,omitempty" maxLength:"120" doc:"Optional phone number."`
		Email       *string `json:"email,omitempty" maxLength:"120" doc:"Optional email address."`
		Address     *string `json:"address,omitempty" maxLength:"240" doc:"Optional street address."`
	}
}

type supplierUpdateInput struct {
	ID   uuid.UUID `path:"id" doc:"Supplier ID."`
	Body struct {
		Name        string  `json:"name" minLength:"1" maxLength:"120" doc:"Supplier name."`
		NIT         *string `json:"nit,omitempty" required:"false" nullable:"true" maxLength:"32" doc:"Optional tax ID (null or omitted to clear)."`
		ContactName *string `json:"contact_name,omitempty" required:"false" nullable:"true" maxLength:"120" doc:"Optional contact person (null or omitted to clear)."`
		Phone       *string `json:"phone,omitempty" required:"false" nullable:"true" maxLength:"120" doc:"Optional phone number (null or omitted to clear)."`
		Email       *string `json:"email,omitempty" required:"false" nullable:"true" maxLength:"120" doc:"Optional email address (null or omitted to clear)."`
		Address     *string `json:"address,omitempty" required:"false" nullable:"true" maxLength:"240" doc:"Optional street address (null or omitted to clear)."`
		IsActive    bool    `json:"is_active" doc:"Whether the supplier is active."`
	}
}

type listPurchasesInput struct {
	SupplierID string `query:"supplier_id" format:"uuid" doc:"Filter by supplier UUID."`
	LocationID string `query:"location_id" format:"uuid" doc:"Filter by location UUID."`
	DateFrom   string `query:"date_from" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Filter purchased_on >= YYYY-MM-DD."`
	DateTo     string `query:"date_to" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Filter purchased_on <= YYYY-MM-DD."`
	// InvoiceNumber is matched literally: LIKE wildcards have no special meaning.
	InvoiceNumber string `query:"invoice_number" maxLength:"64" doc:"Filter by supplier invoice number (case-insensitive substring match)."`
	Limit         int32  `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset        int32  `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

type reversePurchaseInput struct {
	ID   uuid.UUID `path:"id" doc:"Purchase ID."`
	Body struct {
		Reason string `json:"reason" minLength:"1" maxLength:"500" doc:"Why the purchase is reversed."`
	}
}

type purchaseItemCreateFields struct {
	PresentationID uuid.UUID `json:"presentation_id" doc:"Active presentation ID."`
	Quantity       string    `json:"quantity" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Positive quantity in presentations."`
	UnitCostCents  int64     `json:"unit_cost_cents" minimum:"0" maximum:"9007199254740991" doc:"Unit cost per presentation in cents."`

	CostIncludesTax bool    `json:"cost_includes_tax,omitempty" doc:"Whether unit_cost_cents already includes the tax."`
	TaxType         string  `json:"tax_type,omitempty" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Tax the supplier charged (excluido when omitted)."`
	TaxRate         string  `json:"tax_rate,omitempty" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"Tax rate percentage. Required for inc; the other types have a fixed rate."`
	TaxDeductible   *bool   `json:"tax_deductible,omitempty" doc:"Whether the IVA stays out of the inventory cost. Defaults to true for iva_5 and iva_19 of a responsable_iva business; always false for a no_responsable one."`
	LotCode         *string `json:"lot_code,omitempty" maxLength:"64" doc:"Lot code, required for a product tracked by lot."`
	ExpiresOn       *string `json:"expires_on,omitempty" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Lot expiry date (YYYY-MM-DD), required with lot_code."`
}

type createPurchaseInput struct {
	Body struct {
		ID                    *uuid.UUID                 `json:"id,omitempty" doc:"Optional client-generated UUID for idempotent retries."`
		SupplierID            uuid.UUID                  `json:"supplier_id" doc:"Active supplier ID."`
		LocationID            *uuid.UUID                 `json:"location_id,omitempty" doc:"Optional location ID (defaults to tenant's sole location)."`
		SupplierInvoiceNumber *string                    `json:"supplier_invoice_number,omitempty" maxLength:"64" doc:"Optional supplier invoice number (unique per supplier)."`
		PurchasedOn           string                     `json:"purchased_on" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Purchase date (YYYY-MM-DD, not in the future in COT)."`
		Items                 []purchaseItemCreateFields `json:"items" nullable:"false" minItems:"1" maxItems:"200" doc:"Purchase reception lines."`
	}
}

func registerPurchasing(api huma.API, db database.Beginner) {
	supplierAdmins := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	purchasingStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleWarehouse)
	costManagers := requireRoles(auth.RoleOwner, auth.RoleAdmin)

	// Suppliers -------------------------------------------------------------

	huma.Register(api, huma.Operation{
		OperationID: "list-suppliers",
		Method:      http.MethodGet,
		Path:        "/suppliers",
		Summary:     "List suppliers",
		Tags:        []string{"Purchasing"},
		Security:    purchasingStaff,
	}, func(ctx context.Context, input *listSuppliersInput) (*SupplierListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		var isActive *bool
		if input.IsActive != "" {
			v := input.IsActive == "true"
			isActive = &v
		}
		page, err := purchasing.ListSuppliers(ctx, db, p.TenantID, purchasing.ListSuppliersFilter{
			Query:    input.Q,
			IsActive: isActive,
			Limit:    input.Limit,
			Offset:   input.Offset,
		})
		if err != nil {
			return nil, mapPurchasingQueryError(err)
		}
		out := &SupplierListOutput{}
		out.Body.Items = make([]SupplierBody, len(page.Items))
		for i, s := range page.Items {
			out.Body.Items[i] = SupplierBody(s)
		}
		out.Body.Total = page.Total
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-supplier",
		Method:      http.MethodGet,
		Path:        "/suppliers/{id}",
		Summary:     "Get a supplier by ID",
		Tags:        []string{"Purchasing"},
		Security:    purchasingStaff,
	}, func(ctx context.Context, input *idPathInput) (*SupplierOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		sup, err := purchasing.GetSupplier(ctx, db, p.TenantID, input.ID)
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return &SupplierOutput{Body: SupplierBody(sup)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-supplier",
		Method:        http.MethodPost,
		Path:          "/suppliers",
		Summary:       "Create a supplier",
		Tags:          []string{"Purchasing"},
		Security:      supplierAdmins,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *supplierCreateInput) (*SupplierOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		sup, err := purchasing.CreateSupplier(ctx, db, p.TenantID, purchasing.SupplierInput{
			Name:        input.Body.Name,
			NIT:         input.Body.NIT,
			ContactName: input.Body.ContactName,
			Phone:       input.Body.Phone,
			Email:       input.Body.Email,
			Address:     input.Body.Address,
		})
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return &SupplierOutput{Body: SupplierBody(sup)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-supplier",
		Method:      http.MethodPut,
		Path:        "/suppliers/{id}",
		Summary:     "Update or deactivate a supplier",
		Tags:        []string{"Purchasing"},
		Security:    supplierAdmins,
	}, func(ctx context.Context, input *supplierUpdateInput) (*SupplierOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		sup, err := purchasing.UpdateSupplier(ctx, db, p.TenantID, input.ID, purchasing.SupplierInput{
			Name:        input.Body.Name,
			NIT:         input.Body.NIT,
			ContactName: input.Body.ContactName,
			Phone:       input.Body.Phone,
			Email:       input.Body.Email,
			Address:     input.Body.Address,
			IsActive:    input.Body.IsActive,
		})
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return &SupplierOutput{Body: SupplierBody(sup)}, nil
	})

	// Purchases -------------------------------------------------------------

	huma.Register(api, huma.Operation{
		OperationID: "list-purchases",
		Method:      http.MethodGet,
		Path:        "/purchases",
		Summary:     "List posted purchases",
		Tags:        []string{"Purchasing"},
		Security:    purchasingStaff,
	}, func(ctx context.Context, input *listPurchasesInput) (*PurchaseListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		supplierID, err := parseOptionalQueryUUID("query.supplier_id", input.SupplierID)
		if err != nil {
			return nil, err
		}
		locationID, err := parseOptionalQueryUUID("query.location_id", input.LocationID)
		if err != nil {
			return nil, err
		}

		page, err := purchasing.ListPurchases(ctx, db, p.TenantID, purchasing.ListPurchasesFilter{
			SupplierID:    supplierID,
			LocationID:    locationID,
			DateFrom:      input.DateFrom,
			DateTo:        input.DateTo,
			Limit:         input.Limit,
			Offset:        input.Offset,
			InvoiceNumber: input.InvoiceNumber,
		})
		if err != nil {
			return nil, mapPurchasingQueryError(err)
		}
		out := &PurchaseListOutput{}
		out.Body.Items = make([]PurchaseBody, len(page.Items))
		for i, pur := range page.Items {
			out.Body.Items[i] = purchaseToBody(pur)
		}
		out.Body.Total = page.Total
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-purchase",
		Method:      http.MethodGet,
		Path:        "/purchases/{id}",
		Summary:     "Get a posted purchase with its items",
		Tags:        []string{"Purchasing"},
		Security:    purchasingStaff,
	}, func(ctx context.Context, input *idPathInput) (*PurchaseDetailOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		detail, err := purchasing.GetPurchase(ctx, db, p.TenantID, input.ID)
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return &PurchaseDetailOutput{Body: purchaseDetailToBody(detail)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-purchase",
		Method:        http.MethodPost,
		Path:          "/purchases",
		Summary:       "Receive and confirm a purchase atomically",
		Tags:          []string{"Purchasing"},
		Security:      purchasingStaff,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *createPurchaseInput) (*PurchaseDetailOutput, error) {
		if _, err := mustPrincipal(ctx); err != nil {
			return nil, err
		}
		items := make([]purchasing.PurchaseItemInput, len(input.Body.Items))
		for i, it := range input.Body.Items {
			items[i] = purchasing.PurchaseItemInput(it)
		}

		detail, err := purchasing.ReceivePurchase(ctx, db, purchasing.PurchaseInput{
			ID:                    input.Body.ID,
			SupplierID:            input.Body.SupplierID,
			LocationID:            input.Body.LocationID,
			SupplierInvoiceNumber: input.Body.SupplierInvoiceNumber,
			PurchasedOn:           input.Body.PurchasedOn,
			Items:                 items,
		})
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return &PurchaseDetailOutput{Body: purchaseDetailToBody(detail)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "preview-purchase-reversal",
		Method:      http.MethodGet,
		Path:        "/purchases/{id}/reversal-preview",
		Summary:     "Preview what reversing a purchase would do",
		Description: "Changes and reserves nothing, so later movements can change the answer. Returns 409 when the purchase is already reversed.",
		Tags:        []string{"Purchasing"},
		Security:    costManagers,
	}, func(ctx context.Context, input *idPathInput) (*PurchaseReversalPreviewOutput, error) {
		plan, err := purchasing.PlanPurchaseReversal(ctx, db, input.ID)
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return reversalPreviewToOutput(input.ID, plan), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "reverse-purchase",
		Method:        http.MethodPost,
		Path:          "/purchases/{id}/reversal",
		Summary:       "Reverse a whole purchase",
		Description:   "Takes the purchased stock and its cost back out, and frees the supplier invoice number. Returns 409 when the purchase is already reversed, without error details, or when it is blocked, with one error per blocker.",
		Tags:          []string{"Purchasing"},
		Security:      costManagers,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *reversePurchaseInput) (*PurchaseDetailOutput, error) {
		detail, err := purchasing.ReversePurchase(ctx, db, input.ID, input.Body.Reason)
		if err != nil {
			return nil, mapPurchasingError(err)
		}
		return &PurchaseDetailOutput{Body: purchaseDetailToBody(detail)}, nil
	})
}

func reversalPreviewToOutput(purchaseID uuid.UUID, plan inventory.ReversalPlan) *PurchaseReversalPreviewOutput {
	out := &PurchaseReversalPreviewOutput{}
	out.Body.PurchaseID = purchaseID
	out.Body.CanReverse = len(plan.Blockers) == 0
	out.Body.Balances = make([]PurchaseReversalBalanceBody, len(plan.Balances))
	for i, b := range plan.Balances {
		body := PurchaseReversalBalanceBody{
			LocationID:     b.LocationID,
			LocationName:   b.LocationName,
			ProductID:      b.ProductID,
			ProductName:    b.ProductName,
			BaseUnit:       b.BaseUnit,
			BatchID:        b.BatchID,
			LotCode:        b.LotCode,
			QuantityBefore: inventory.FormatQuantity(b.QtyBeforeMilli),
			AvgCostBefore:  inventory.FormatCost(b.AvgCostBeforeMicros),
			QuantityAfter:  inventory.FormatQuantity(b.QtyAfterMilli),
		}
		if b.AvgCostAfterMicros != nil {
			after := inventory.FormatCost(*b.AvgCostAfterMicros)
			body.AvgCostAfter = &after
		}
		out.Body.Balances[i] = body
	}
	out.Body.Blockers = make([]PurchaseReversalBlockerBody, len(plan.Blockers))
	for i, b := range plan.Blockers {
		out.Body.Blockers[i] = PurchaseReversalBlockerBody{
			Code:       string(b.Code),
			Remedy:     string(b.Remedy),
			LocationID: b.LocationID,
			ProductID:  b.ProductID,
			BatchID:    b.BatchID,
			Message:    b.Message,
		}
	}
	return out
}

func parseOptionalQueryUUID(location, raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: location,
			Message:  "must be a valid UUID",
			Value:    raw,
		})
	}
	return &parsed, nil
}

func purchaseToBody(p purchasing.Purchase) PurchaseBody {
	return PurchaseBody{
		ID:                    p.ID,
		SupplierID:            p.SupplierID,
		SupplierName:          p.SupplierName,
		LocationID:            p.LocationID,
		LocationName:          p.LocationName,
		SupplierInvoiceNumber: p.SupplierInvoiceNumber,
		PurchasedOn:           p.PurchasedOn,
		Status:                p.Status,
		FiscalProfileID:       p.FiscalProfileID,
		SubtotalCents:         p.SubtotalCents,
		TaxTotalCents:         p.TaxTotalCents,
		TotalCents:            p.TotalCents,
		CreatedBy:             p.CreatedBy,
		CreatedByName:         p.CreatedByName,
		CreatedAt:             p.CreatedAt,
		Reversal:              (*PurchaseReversalBody)(p.Reversal),
	}
}

func purchaseDetailToBody(d purchasing.PurchaseDetail) PurchaseDetailBody {
	items := make([]PurchaseItemBody, len(d.Items))
	for i, it := range d.Items {
		items[i] = PurchaseItemBody(it)
	}
	return PurchaseDetailBody{
		PurchaseBody: purchaseToBody(d.Purchase),
		Items:        items,
	}
}

func mapPurchasingQueryError(err error) error {
	var ve *purchasing.ValidationError
	if errors.As(err, &ve) {
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: "query." + ve.Field,
			Message:  ve.Message,
		})
	}
	return mapPurchasingError(err)
}

func mapPurchasingError(err error) error {
	var ve *purchasing.ValidationError
	if errors.As(err, &ve) {
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: "body." + ve.Field,
			Message:  ve.Message,
		})
	}

	var ce *purchasing.ConflictError
	if errors.As(err, &ce) {
		detail := &huma.ErrorDetail{
			Location: "body." + ce.Field,
			Message:  conflictMessage(ce.Err),
		}
		var expiry *inventory.BatchExpiryConflictError
		if errors.As(ce.Err, &expiry) {
			detail.Value = map[string]string{
				"lot_code":   expiry.LotCode,
				"expires_on": expiry.RegisteredExpiresOn.Format(time.DateOnly),
			}
		}
		return huma.Error409Conflict(detail.Message, detail)
	}

	var blocked *inventory.ReversalBlockedError
	if errors.As(err, &blocked) {
		details := make([]error, len(blocked.Blockers))
		for i, b := range blocked.Blockers {
			var batchID any
			if b.BatchID != nil {
				batchID = b.BatchID.String()
			}
			details[i] = &huma.ErrorDetail{
				Location: "path.id",
				Message:  b.Message,
				Value: map[string]any{
					"code": string(b.Code), "remedy": string(b.Remedy), "batch_id": batchID,
					"location_id": b.LocationID.String(), "product_id": b.ProductID.String(),
				},
			}
		}
		return huma.Error409Conflict("purchase cannot be reversed", details...)
	}

	switch {
	case errors.Is(err, inventory.ErrForbidden):
		return huma.Error403Forbidden("only an owner or admin can reverse purchases")
	case errors.Is(err, purchasing.ErrAlreadyReversed):
		// No details, which tells it apart from a blocked reversal.
		return huma.Error409Conflict("purchase is already reversed")
	case errors.Is(err, purchasing.ErrNotFound):
		return huma.Error404NotFound("resource not found")
	case errors.Is(err, purchasing.ErrCatalogChanged):
		return huma.Error409Conflict("catalog changed concurrently; retry")
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}

func conflictMessage(err error) string {
	var expiry *inventory.BatchExpiryConflictError
	switch {
	case errors.As(err, &expiry):
		return fmt.Sprintf("lot %s is already registered with expiry date %s",
			expiry.LotCode, expiry.RegisteredExpiresOn.Format(time.DateOnly))
	case errors.Is(err, purchasing.ErrDuplicateName):
		return "supplier name already exists"
	case errors.Is(err, purchasing.ErrDuplicateNIT):
		return "supplier NIT already exists"
	case errors.Is(err, purchasing.ErrDuplicateInvoice):
		return "supplier invoice number already exists"
	case errors.Is(err, purchasing.ErrDuplicatePurchaseID):
		return "purchase ID already exists"
	default:
		return "conflict"
	}
}
