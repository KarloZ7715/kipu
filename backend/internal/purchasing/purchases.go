package purchasing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const dateLayout = "2006-01-02"

// colombiaTZ avoids depending on OS tzdata when validating purchased_on dates.
var colombiaTZ = time.FixedZone("COT", -5*3600)

// Values of Purchase.Status.
const (
	StatusReceived = "received"
	StatusReversed = "reversed"
)

// Purchase is a posted purchase reception header with joined display names.
type Purchase struct {
	ID                    uuid.UUID
	SupplierID            uuid.UUID
	SupplierName          string
	LocationID            uuid.UUID
	LocationName          string
	SupplierInvoiceNumber *string
	PurchasedOn           string
	Status                string
	// FiscalProfileID is the profile in force on PurchasedOn.
	FiscalProfileID uuid.UUID
	SubtotalCents   int64
	TaxTotalCents   int64
	TotalCents      int64
	CreatedBy       uuid.UUID
	CreatedByName   string
	CreatedAt       time.Time
	// Reversal is set when Status is StatusReversed.
	Reversal *PurchaseReversal
}

// PurchaseItem is one posted reception line linked 1:1 to its kardex movement.
type PurchaseItem struct {
	ID               uuid.UUID
	LineNumber       int32
	ProductID        uuid.UUID
	ProductName      string
	BaseUnit         string
	PresentationID   uuid.UUID
	PresentationName string
	MovementID       uuid.UUID
	Quantity         string
	ConversionFactor string
	BaseQuantity     string
	UnitCostCents    int64
	BaseUnitCost     string
	LineTotalCents   int64
	TaxType          string
	TaxRate          string
	CostIncludesTax  bool
	TaxBaseCents     int64
	TaxAmountCents   int64
	TaxDeductible    bool
	BatchID          *uuid.UUID
	LotCode          *string
	ExpiresOn        *string
	CreatedAt        time.Time
}

// PurchaseDetail is a posted purchase header together with its ordered lines.
type PurchaseDetail struct {
	Purchase
	Items []PurchaseItem
}

// ListPurchasesFilter controls filtering and pagination for ListPurchases.
type ListPurchasesFilter struct {
	SupplierID *uuid.UUID
	LocationID *uuid.UUID
	DateFrom   string
	DateTo     string
	// InvoiceNumber matches part of the supplier invoice number, ignoring case.
	InvoiceNumber string
	Limit         int32
	Offset        int32
}

// PurchasePage is a paginated list of purchases.
type PurchasePage struct {
	Items []Purchase
	Total int64
}

// PurchaseItemInput is one line of a purchase reception request.
type PurchaseItemInput struct {
	PresentationID uuid.UUID
	Quantity       string
	UnitCostCents  int64
	// CostIncludesTax reports whether UnitCostCents already includes the tax.
	CostIncludesTax bool
	// TaxType is a pos.TaxType; empty means excluido.
	TaxType string
	// TaxRate is a percentage such as "19". It is required for inc and
	// optional for the types with a fixed rate.
	TaxRate string
	// TaxDeductible keeps the IVA out of the inventory cost. When nil, it is
	// true for iva_5 and iva_19 of a responsable_iva business. It is always
	// false for a no_responsable one.
	TaxDeductible *bool
	// LotCode and ExpiresOn (YYYY-MM-DD) are required for a product tracked by
	// lot and rejected for any other.
	LotCode   *string
	ExpiresOn *string
}

// PurchaseInput holds fields for receiving and confirming a purchase.
type PurchaseInput struct {
	ID                    *uuid.UUID
	SupplierID            uuid.UUID
	LocationID            *uuid.UUID
	SupplierInvoiceNumber *string
	PurchasedOn           string
	Items                 []PurchaseItemInput
}

// ListPurchases returns a filtered, paginated list of purchases within tenantID.
func ListPurchases(ctx context.Context, db database.Beginner, tenantID uuid.UUID, f ListPurchasesFilter) (PurchasePage, error) {
	limit, err := normalizeLimit(f.Limit)
	if err != nil {
		return PurchasePage{}, err
	}
	if f.Offset < 0 {
		return PurchasePage{}, invalid("offset", "must be non-negative")
	}

	var dateFrom, dateTo pgtype.Date
	if f.DateFrom != "" {
		t, err := parseDate("date_from", f.DateFrom)
		if err != nil {
			return PurchasePage{}, err
		}
		dateFrom = pgtype.Date{Time: t, Valid: true}
	}
	if f.DateTo != "" {
		t, err := parseDate("date_to", f.DateTo)
		if err != nil {
			return PurchasePage{}, err
		}
		dateTo = pgtype.Date{Time: t, Valid: true}
	}
	if dateFrom.Valid && dateTo.Valid && dateFrom.Time.After(dateTo.Time) {
		return PurchasePage{}, invalid("date_from", "must not be after date_to")
	}

	invoice, err := normalizeOptionalText("invoice_number", &f.InvoiceNumber, MaxInvoiceLength)
	if err != nil {
		return PurchasePage{}, err
	}
	var invoicePattern *string
	if invoice != nil {
		pattern := "%" + likeEscaper.Replace(*invoice) + "%"
		invoicePattern = &pattern
	}

	var page PurchasePage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountPurchasesFiltered(ctx, store.CountPurchasesFilteredParams{
			TenantID:       tenantID,
			SupplierID:     f.SupplierID,
			LocationID:     f.LocationID,
			DateFrom:       dateFrom,
			DateTo:         dateTo,
			InvoicePattern: invoicePattern,
		})
		if err != nil {
			return fmt.Errorf("purchasing: count purchases: %w", err)
		}
		rows, err := q.ListPurchasesFiltered(ctx, store.ListPurchasesFilteredParams{
			TenantID:       tenantID,
			SupplierID:     f.SupplierID,
			LocationID:     f.LocationID,
			DateFrom:       dateFrom,
			DateTo:         dateTo,
			PageLimit:      limit,
			PageOffset:     f.Offset,
			InvoicePattern: invoicePattern,
		})
		if err != nil {
			return fmt.Errorf("purchasing: list purchases: %w", err)
		}
		items := make([]Purchase, len(rows))
		for i, r := range rows {
			items[i] = purchaseFromStore(store.GetPurchaseRow(r))
		}
		page = PurchasePage{Items: items, Total: total}
		return nil
	})
	return page, err
}

// GetPurchase returns a posted purchase header and its items within tenantID.
func GetPurchase(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) (PurchaseDetail, error) {
	var detail PurchaseDetail
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		detail, err = loadPurchaseDetail(ctx, store.New(tx), tenantID, id)
		return err
	})
	return detail, err
}

// ReceivePurchase validates and atomically posts a purchase reception, writes
// its purchase_in kardex movements (recalculating moving weighted average cost),
// and persists the linked purchase_items inside one database.WithTenant tx.
//
// Tenant and created_by are taken exclusively from auth.PrincipalFromContext(ctx).
func ReceivePurchase(ctx context.Context, db database.Beginner, in PurchaseInput) (PurchaseDetail, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil {
		return PurchaseDetail{}, inventory.ErrNoPrincipal
	}

	purchaseID := uuid.New()
	if in.ID != nil {
		if *in.ID == uuid.Nil {
			return PurchaseDetail{}, invalid("id", "must be a non-zero UUID")
		}
		purchaseID = *in.ID
	}

	if in.SupplierID == uuid.Nil {
		return PurchaseDetail{}, invalid("supplier_id", "must not be empty")
	}
	if in.LocationID != nil && *in.LocationID == uuid.Nil {
		return PurchaseDetail{}, invalid("location_id", "must be a non-zero UUID")
	}

	invoice, err := normalizeOptionalText("supplier_invoice_number", in.SupplierInvoiceNumber, MaxInvoiceLength)
	if err != nil {
		return PurchaseDetail{}, err
	}

	purchasedOn, err := parsePurchasedOn(in.PurchasedOn, time.Now())
	if err != nil {
		return PurchaseDetail{}, err
	}

	if len(in.Items) == 0 {
		return PurchaseDetail{}, invalid("items", "must contain at least 1 item")
	}
	if len(in.Items) > MaxItemsPerDoc {
		return PurchaseDetail{}, invalid("items", fmt.Sprintf("must contain at most %d items", MaxItemsPerDoc))
	}

	type prevalidatedLine struct {
		presentationID uuid.UUID
		qtyMilli       int64
		unitCostCents  int64
		taxType        pos.TaxType
		taxRateBps     int64
	}
	preLines := make([]prevalidatedLine, len(in.Items))
	uniquePresIDs := make([]uuid.UUID, 0, len(in.Items))
	seenPres := make(map[uuid.UUID]struct{}, len(in.Items))

	for i, item := range in.Items {
		if item.PresentationID == uuid.Nil {
			return PurchaseDetail{}, invalid(fmt.Sprintf("items[%d].presentation_id", i), "must not be empty")
		}
		qtyMilli, _, err := parseQtyMilli(item.Quantity)
		if err != nil || qtyMilli <= 0 {
			return PurchaseDetail{}, invalid(fmt.Sprintf("items[%d].quantity", i), "must be a positive decimal with at most 3 fractional digits")
		}
		if item.UnitCostCents < 0 || item.UnitCostCents > MaxMoneyCents {
			return PurchaseDetail{}, invalid(fmt.Sprintf("items[%d].unit_cost_cents", i), "must be between 0 and 9007199254740991")
		}
		taxType, rateBps, err := parseLineTax(i, item)
		if err != nil {
			return PurchaseDetail{}, err
		}
		preLines[i] = prevalidatedLine{
			presentationID: item.PresentationID,
			qtyMilli:       qtyMilli,
			unitCostCents:  item.UnitCostCents,
			taxType:        taxType,
			taxRateBps:     rateBps,
		}
		if _, exists := seenPres[item.PresentationID]; !exists {
			seenPres[item.PresentationID] = struct{}{}
			uniquePresIDs = append(uniquePresIDs, item.PresentationID)
		}
	}

	var detail PurchaseDetail
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)

		// 0. If the client supplied an idempotency key, check for an already
		//    posted purchase first so retries always return 409 even if the
		//    supplier or a presentation was later deactivated.
		if in.ID != nil {
			if _, err := q.GetPurchase(ctx, store.GetPurchaseParams{
				TenantID: principal.TenantID,
				ID:       purchaseID,
			}); err == nil {
				return &ConflictError{Field: "id", Err: ErrDuplicatePurchaseID}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("purchasing: check existing purchase: %w", err)
			}
		}

		// 1. Verify supplier exists and is active.
		sup, err := q.GetSupplier(ctx, store.GetSupplierParams{
			TenantID: principal.TenantID,
			ID:       in.SupplierID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid("supplier_id", "supplier not found")
			}
			return fmt.Errorf("purchasing: load supplier: %w", err)
		}
		if !sup.IsActive {
			return invalid("supplier_id", "supplier is inactive")
		}

		// 2. Resolve location (explicit or tenant's single default location).
		locationID, err := resolveLocation(ctx, q, principal.TenantID, in.LocationID)
		if err != nil {
			return err
		}

		// 3. The regime in force on the purchase date decides which tax is cost.
		profile, err := fiscal.ProfileOn(ctx, tx, principal.TenantID, pgtype.Date{Time: purchasedOn, Valid: true})
		if err != nil {
			return fmt.Errorf("purchasing: %w", err)
		}
		responsable := profile.TaxRegime == string(pos.TaxRegimeResponsableIVA)

		// 4. Load presentations in one query and compute exact line amounts.
		presRows, err := q.ListPresentationsForPurchase(ctx, store.ListPresentationsForPurchaseParams{
			TenantID:        principal.TenantID,
			PresentationIds: uniquePresIDs,
		})
		if err != nil {
			return fmt.Errorf("purchasing: load presentations: %w", err)
		}
		presByID := make(map[uuid.UUID]store.ListPresentationsForPurchaseRow, len(presRows))
		for _, pr := range presRows {
			presByID[pr.PresentationID] = pr
		}

		type computedLine struct {
			productID      uuid.UUID
			presentationID uuid.UUID
			factorNum      pgtype.Numeric
			amounts        lineAmounts
			unitCostCents  int64
			tax            lineTax
			taxType        pos.TaxType
		}
		computed := make([]computedLine, len(preLines))
		movements := make([]inventory.Movement, len(preLines))
		lots := make([]*lineLot, len(preLines))
		var subtotalCents, taxTotalCents, totalCents int64

		for i, pl := range preLines {
			pr, ok := presByID[pl.presentationID]
			if !ok {
				return invalid(fmt.Sprintf("items[%d].presentation_id", i), "presentation not found")
			}
			if !pr.ProductIsActive {
				return invalid(fmt.Sprintf("items[%d].presentation_id", i), "product is inactive")
			}
			if !pr.PresentationIsActive {
				return invalid(fmt.Sprintf("items[%d].presentation_id", i), "presentation is inactive")
			}

			factorMilli, err := numericToMilli(pr.ConversionFactor)
			if err != nil {
				return fmt.Errorf("purchasing: parse conversion_factor: %w", err)
			}
			item := in.Items[i]
			tax := lineTax{
				rateBps:         pl.taxRateBps,
				costIncludesTax: item.CostIncludesTax,
				deductible:      responsable && deductibleTax(pl.taxType, item.TaxDeductible),
			}
			lots[i], err = parseLineLot(ctx, q, i, item, pr.RequiresLot)
			if err != nil {
				return err
			}
			amts, err := computeLineAmounts(pl.qtyMilli, factorMilli, pl.unitCostCents, tax)
			if err != nil {
				return invalid(fmt.Sprintf("items[%d]", i), err.Error())
			}
			if totalCents > MaxMoneyCents-amts.lineTotalCents {
				return invalid("items", "total_cents exceeds maximum allowed value")
			}
			// Both are bounded by totalCents.
			subtotalCents += amts.taxBaseCents
			taxTotalCents += amts.taxAmountCents
			totalCents += amts.lineTotalCents

			computed[i] = computedLine{
				productID:      pr.ProductID,
				presentationID: pl.presentationID,
				factorNum:      pr.ConversionFactor,
				amounts:        amts,
				unitCostCents:  pl.unitCostCents,
				tax:            tax,
				taxType:        pl.taxType,
			}
			movements[i] = inventory.Movement{
				LocationID:     locationID,
				ProductID:      pr.ProductID,
				Type:           inventory.MovementPurchaseIn,
				QtyMilli:       amts.baseQtyMilli,
				UnitCostMicros: &amts.baseUnitCostMicros,
			}
		}

		// 5. Insert purchase header before creating lots or touching stock, so
		//    duplicate invoices or retried client IDs fail without holding locks.
		if _, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
			TenantID:              principal.TenantID,
			ID:                    purchaseID,
			SupplierID:            in.SupplierID,
			LocationID:            locationID,
			SupplierInvoiceNumber: invoice,
			PurchasedOn:           pgtype.Date{Time: purchasedOn, Valid: true},
			FiscalProfileID:       profile.ID,
			SubtotalCents:         subtotalCents,
			TaxTotalCents:         taxTotalCents,
			TotalCents:            totalCents,
			CreatedBy:             principal.UserID,
		}); err != nil {
			return mapPurchaseWriteError("create purchase", err)
		}

		// 6. Create or reuse the lots and name them in the movements.
		if err := createBatches(ctx, tx, movements, lots); err != nil {
			return err
		}

		// 7. Apply purchase_in movements (updates kardex, quantity, and avg_cost).
		createdMovs, err := inventory.ApplyMovements(ctx, tx, inventory.Source{
			Type: inventory.SourcePurchase,
			ID:   &purchaseID,
		}, movements)
		if err != nil {
			var pgErr *pgconn.PgError
			switch {
			case errors.Is(err, inventory.ErrProductNotFound),
				// Lot tracking was switched after the lines were checked.
				errors.Is(err, inventory.ErrBatchRequired), errors.Is(err, inventory.ErrBatchNotAllowed),
				errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation:
				return ErrCatalogChanged
			case errors.Is(err, inventory.ErrInvalidMovement):
				return invalid("items", err.Error())
			default:
				return fmt.Errorf("purchasing: apply movements: %w", err)
			}
		}

		// 8. Insert purchase_items linked 1:1 to their kardex movements.
		for i, cl := range computed {
			if _, err := q.CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
				TenantID:         principal.TenantID,
				PurchaseID:       purchaseID,
				LineNumber:       int32(i + 1), //nolint:gosec // len(computed) <= MaxItemsPerDoc (200)
				ProductID:        cl.productID,
				PresentationID:   cl.presentationID,
				MovementID:       createdMovs[i].ID,
				Quantity:         cl.amounts.qtyNumeric,
				ConversionFactor: cl.factorNum,
				BaseQuantity:     cl.amounts.baseQtyNumeric,
				UnitCostCents:    cl.unitCostCents,
				BaseUnitCost:     cl.amounts.baseUnitCostNum,
				LineTotalCents:   cl.amounts.lineTotalCents,
				TaxType:          string(cl.taxType),
				TaxRate:          toNumeric(cl.tax.rateBps, rateExp),
				CostIncludesTax:  cl.tax.costIncludesTax,
				TaxBaseCents:     cl.amounts.taxBaseCents,
				TaxAmountCents:   cl.amounts.taxAmountCents,
				TaxDeductible:    cl.tax.deductible,
				BatchID:          movements[i].BatchID,
			}); err != nil {
				return mapPurchaseWriteError("create purchase item", err)
			}
		}

		detail, err = loadPurchaseDetail(ctx, q, principal.TenantID, purchaseID)
		return err
	})
	return detail, err
}

func resolveLocation(ctx context.Context, q *store.Queries, tenantID uuid.UUID, explicit *uuid.UUID) (uuid.UUID, error) {
	if explicit != nil {
		loc, err := q.GetLocation(ctx, store.GetLocationParams{TenantID: tenantID, ID: *explicit})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return uuid.Nil, invalid("location_id", "location not found")
			}
			return uuid.Nil, fmt.Errorf("purchasing: get location: %w", err)
		}
		return loc.ID, nil
	}

	locs, err := q.ListLocations(ctx, tenantID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("purchasing: list locations: %w", err)
	}
	switch len(locs) {
	case 0:
		return uuid.Nil, invalid("location_id", "tenant has no configured location")
	case 1:
		return locs[0].ID, nil
	default:
		return uuid.Nil, invalid("location_id", "location_id is required when tenant has multiple locations")
	}
}

func loadPurchaseDetail(ctx context.Context, q *store.Queries, tenantID, id uuid.UUID) (PurchaseDetail, error) {
	header, err := q.GetPurchase(ctx, store.GetPurchaseParams{TenantID: tenantID, ID: id})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PurchaseDetail{}, ErrNotFound
		}
		return PurchaseDetail{}, fmt.Errorf("purchasing: get purchase: %w", err)
	}
	itemRows, err := q.ListPurchaseItems(ctx, store.ListPurchaseItemsParams{TenantID: tenantID, PurchaseID: id})
	if err != nil {
		return PurchaseDetail{}, fmt.Errorf("purchasing: list purchase items: %w", err)
	}
	items := make([]PurchaseItem, len(itemRows))
	for i, r := range itemRows {
		it, err := purchaseItemFromStore(r)
		if err != nil {
			return PurchaseDetail{}, err
		}
		items[i] = it
	}
	return PurchaseDetail{
		Purchase: purchaseFromStore(header),
		Items:    items,
	}, nil
}

func parseDate(field, raw string) (time.Time, error) {
	t, err := time.Parse(dateLayout, raw)
	if err != nil {
		return time.Time{}, invalid(field, "must be a valid YYYY-MM-DD date")
	}
	return t, nil
}

func parsePurchasedOn(raw string, now time.Time) (time.Time, error) {
	t, err := parseDate("purchased_on", raw)
	if err != nil {
		return time.Time{}, err
	}
	todayCOT := now.In(colombiaTZ).Format(dateLayout)
	if raw > todayCOT {
		return time.Time{}, invalid("purchased_on", "must not be in the future")
	}
	return t, nil
}

func mapPurchaseWriteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgUniqueViolation:
			switch pgErr.ConstraintName {
			case constraintPurchaseInvoice:
				return &ConflictError{Field: "supplier_invoice_number", Err: ErrDuplicateInvoice}
			case constraintPurchasePK:
				return &ConflictError{Field: "id", Err: ErrDuplicatePurchaseID}
			}
		case pgForeignKeyViolation:
			return ErrCatalogChanged
		}
	}
	return fmt.Errorf("purchasing: %s: %w", op, err)
}

func formatDate(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(dateLayout)
}

func purchaseFromStore(r store.GetPurchaseRow) Purchase {
	p := Purchase{
		ID:                    r.ID,
		SupplierID:            r.SupplierID,
		SupplierName:          r.SupplierName,
		LocationID:            r.LocationID,
		LocationName:          r.LocationName,
		SupplierInvoiceNumber: r.SupplierInvoiceNumber,
		PurchasedOn:           formatDate(r.PurchasedOn),
		Status:                r.Status,
		FiscalProfileID:       r.FiscalProfileID,
		SubtotalCents:         r.SubtotalCents,
		TaxTotalCents:         r.TaxTotalCents,
		TotalCents:            r.TotalCents,
		CreatedBy:             r.CreatedBy,
		CreatedByName:         r.CreatedByName,
		CreatedAt:             r.CreatedAt,
	}
	if r.ReversalID != nil {
		p.Status = StatusReversed
		p.Reversal = &PurchaseReversal{
			ID:            *r.ReversalID,
			Reason:        *r.ReversalReason,
			CreatedBy:     *r.ReversedBy,
			CreatedByName: *r.ReversedByName,
			CreatedAt:     *r.ReversedAt,
		}
	}
	return p
}

func purchaseItemFromStore(r store.ListPurchaseItemsRow) (PurchaseItem, error) {
	qty, err := formatNumeric(r.Quantity, int(qtyExp))
	if err != nil {
		return PurchaseItem{}, err
	}
	factor, err := formatNumeric(r.ConversionFactor, int(qtyExp))
	if err != nil {
		return PurchaseItem{}, err
	}
	baseQty, err := formatNumeric(r.BaseQuantity, int(qtyExp))
	if err != nil {
		return PurchaseItem{}, err
	}
	baseCost, err := formatNumeric(r.BaseUnitCost, int(costExp))
	if err != nil {
		return PurchaseItem{}, err
	}
	taxRate, err := formatNumeric(r.TaxRate, int(rateExp))
	if err != nil {
		return PurchaseItem{}, err
	}
	var expiresOn *string
	if r.ExpiresOn.Valid {
		day := formatDate(r.ExpiresOn)
		expiresOn = &day
	}
	return PurchaseItem{
		ID:               r.ID,
		LineNumber:       r.LineNumber,
		ProductID:        r.ProductID,
		ProductName:      r.ProductName,
		BaseUnit:         r.BaseUnit,
		PresentationID:   r.PresentationID,
		PresentationName: r.PresentationName,
		MovementID:       r.MovementID,
		Quantity:         qty,
		ConversionFactor: factor,
		BaseQuantity:     baseQty,
		UnitCostCents:    r.UnitCostCents,
		BaseUnitCost:     baseCost,
		LineTotalCents:   r.LineTotalCents,
		TaxType:          r.TaxType,
		TaxRate:          taxRate,
		CostIncludesTax:  r.CostIncludesTax,
		TaxBaseCents:     r.TaxBaseCents,
		TaxAmountCents:   r.TaxAmountCents,
		TaxDeductible:    r.TaxDeductible,
		BatchID:          r.BatchID,
		LotCode:          r.LotCode,
		ExpiresOn:        expiresOn,
		CreatedAt:        r.CreatedAt,
	}, nil
}
