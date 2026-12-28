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
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

// KardexSourceBody identifies the document or operation that caused a movement.
type KardexSourceBody struct {
	Type      string     `json:"type" enum:"catalog_import,purchase,sale,adjustment,lot_assignment,supplier_return" doc:"Document or operation kind."`
	ID        *uuid.UUID `json:"id" doc:"Origin document ID, or null when the source has no document table."`
	Number    *string    `json:"number" doc:"Document number when available (such as supplier invoice number)."`
	PartyName *string    `json:"party_name" doc:"Counterparty name when available (such as supplier name)."`
}

// KardexCostBody holds movement cost fields. Omitted completely for roles
// without cost access.
type KardexCostBody struct {
	UnitCost     string  `json:"unit_cost" doc:"Movement unit cost per base unit in pesos (6-decimal string)."`
	AvgCostAfter *string `json:"avg_cost_after" doc:"Resulting moving average cost per base unit in pesos (6-decimal string), or null on legacy rows whose average could not be reconstructed."`
}

// KardexMovementBody is one row in a product's kardex.
type KardexMovementBody struct {
	ID            uuid.UUID         `json:"id" doc:"Movement ID."`
	CreatedAt     time.Time         `json:"created_at" doc:"Recording timestamp (RFC 3339)."`
	Type          string            `json:"type" enum:"initial_stock,purchase_in,return_in,adjustment_in,sale_out,adjustment_out,writeoff" doc:"Movement type."`
	LocationID    uuid.UUID         `json:"location_id" doc:"Location ID."`
	LocationName  string            `json:"location_name" doc:"Location name."`
	BatchID       *uuid.UUID        `json:"batch_id" doc:"Batch ID, or null for untracked stock."`
	QuantityDelta string            `json:"quantity_delta" doc:"Signed quantity change in base units (3-decimal string)."`
	BalanceAfter  string            `json:"balance_after" doc:"Resulting balance for this location and batch (3-decimal string)."`
	Reason        *string           `json:"reason" doc:"Reason recorded for adjustments or writeoffs, or null."`
	CreatedBy     uuid.UUID         `json:"created_by" doc:"User ID that recorded the movement."`
	CreatedByName string            `json:"created_by_name" doc:"Full name of the user that recorded the movement."`
	Source        *KardexSourceBody `json:"source,omitempty" required:"false" doc:"Origin document or operation, omitted on legacy rows without origin."`
	Cost          *KardexCostBody   `json:"cost,omitempty" required:"false" doc:"Cost details, omitted for roles that cannot view costs."`
}

// KardexBalanceBody is one current stock_balances row for the product.
type KardexBalanceBody struct {
	LocationID   uuid.UUID  `json:"location_id" doc:"Location ID."`
	LocationName string     `json:"location_name" doc:"Location name."`
	BatchID      *uuid.UUID `json:"batch_id" doc:"Batch ID, or null for untracked stock."`
	Quantity     string     `json:"quantity" doc:"Current stock quantity in base units (3-decimal string)."`
	AvgCost      *string    `json:"avg_cost,omitempty" required:"false" doc:"Current moving average cost per base unit in pesos (6-decimal string), omitted for roles that cannot view costs."`
}

// KardexSummaryBody holds aggregate quantities for the filtered movements.
type KardexSummaryBody struct {
	TotalIn        string  `json:"total_in" doc:"Sum of incoming movement quantities matching the filter in base units (3-decimal string)."`
	TotalOut       string  `json:"total_out" doc:"Sum of outgoing movement magnitudes matching the filter in base units (3-decimal string)."`
	OpeningBalance *string `json:"opening_balance" doc:"Stock balance immediately before date_from in base units (3-decimal string), or null when not filtered by date_from, when filtered by type, or when no prior movements exist."`
	ClosingBalance *string `json:"closing_balance" doc:"Stock balance at the end of the date range (or current balance without date_to) in base units (3-decimal string), or null when filtered by type."`
}

// KardexListOutput wraps a product's paginated kardex and current balances.
type KardexListOutput struct {
	Body struct {
		ProductID   uuid.UUID            `json:"product_id" doc:"Product ID."`
		ProductName string               `json:"product_name" doc:"Product name."`
		BaseUnit    string               `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base inventory unit."`
		Items       []KardexMovementBody `json:"items" nullable:"false" doc:"Movements ordered newest-first by internal sequence."`
		Total       int64                `json:"total" doc:"Total movements matching the filter."`
		Summary     KardexSummaryBody    `json:"summary" doc:"Aggregate totals and opening/closing balances across the full filtered range."`
		Balances    []KardexBalanceBody  `json:"balances" nullable:"false" doc:"Current unfiltered balances per location and batch."`
	}
}

type listProductMovementsInput struct {
	ID         uuid.UUID `path:"id" doc:"Product ID."`
	LocationID string    `query:"location_id" format:"uuid" doc:"Filter by location UUID."`
	BatchID    string    `query:"batch_id" format:"uuid" doc:"Filter by batch UUID."`
	Type       string    `query:"type" enum:"initial_stock,purchase_in,return_in,adjustment_in,sale_out,adjustment_out,writeoff" doc:"Filter by movement type."`
	DateFrom   string    `query:"date_from" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Calendar day in the business's timezone (currently America/Bogota), inclusive."`
	DateTo     string    `query:"date_to" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Calendar day in the business's timezone (currently America/Bogota), inclusive."`
	Limit      int32     `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset     int32     `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

func registerInventory(api huma.API, db database.Beginner) {
	kardexStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleWarehouse)

	huma.Register(api, huma.Operation{
		OperationID: "list-product-movements",
		Method:      http.MethodGet,
		Path:        "/products/{id}/movements",
		Summary:     "List a product's kardex movements",
		Description: "Returns paginated movements newest-first with running balances and origin. Cost fields are included only for owner and admin.",
		Tags:        []string{"Inventory"},
		Security:    kardexStaff,
	}, func(ctx context.Context, input *listProductMovementsInput) (*KardexListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}

		locID, err := parseOptionalQueryUUID("query.location_id", input.LocationID)
		if err != nil {
			return nil, err
		}
		batchID, err := parseOptionalQueryUUID("query.batch_id", input.BatchID)
		if err != nil {
			return nil, err
		}
		var movType *inventory.MovementType
		if input.Type != "" {
			mt := inventory.MovementType(input.Type)
			movType = &mt
		}

		page, err := inventory.ListProductMovements(ctx, db, p.TenantID, input.ID, inventory.KardexFilter{
			LocationID:   locID,
			BatchID:      batchID,
			MovementType: movType,
			DateFrom:     input.DateFrom,
			DateTo:       input.DateTo,
			Limit:        input.Limit,
			Offset:       input.Offset,
			IncludeCosts: p.Role == auth.RoleOwner || p.Role == auth.RoleAdmin,
		})
		if err != nil {
			return nil, mapInventoryError(err, "query")
		}

		out := &KardexListOutput{}
		out.Body.ProductID = page.ProductID
		out.Body.ProductName = page.ProductName
		out.Body.BaseUnit = page.BaseUnit
		out.Body.Total = page.Total
		out.Body.Summary = KardexSummaryBody{
			TotalIn:        page.Summary.TotalIn,
			TotalOut:       page.Summary.TotalOut,
			OpeningBalance: page.Summary.OpeningBalance,
			ClosingBalance: page.Summary.ClosingBalance,
		}
		out.Body.Items = make([]KardexMovementBody, len(page.Items))
		for i, m := range page.Items {
			body := KardexMovementBody{
				ID:            m.ID,
				CreatedAt:     m.CreatedAt,
				Type:          string(m.Type),
				LocationID:    m.LocationID,
				LocationName:  m.LocationName,
				BatchID:       m.BatchID,
				QuantityDelta: m.QuantityDelta,
				BalanceAfter:  m.BalanceAfter,
				Reason:        m.Reason,
				CreatedBy:     m.CreatedBy,
				CreatedByName: m.CreatedByName,
			}
			if m.Source != nil {
				body.Source = &KardexSourceBody{
					Type:      string(m.Source.Type),
					ID:        m.Source.ID,
					Number:    m.Source.Number,
					PartyName: m.Source.PartyName,
				}
			}
			if m.Cost != nil {
				body.Cost = &KardexCostBody{
					UnitCost:     m.Cost.UnitCost,
					AvgCostAfter: m.Cost.AvgCostAfter,
				}
			}
			out.Body.Items[i] = body
		}
		out.Body.Balances = make([]KardexBalanceBody, len(page.Balances))
		for i, b := range page.Balances {
			out.Body.Balances[i] = KardexBalanceBody{
				LocationID:   b.LocationID,
				LocationName: b.LocationName,
				BatchID:      b.BatchID,
				Quantity:     b.Quantity,
				AvgCost:      b.AvgCost,
			}
		}
		return out, nil
	})

	registerBatches(api, db)
}

// mapInventoryError turns err into a response. in is where the operation takes
// its input: "query" or "body".
func mapInventoryError(err error, in string) error {
	var (
		ve           *inventory.ValidationError
		negative     *inventory.NegativeStockBlocksLotTrackingError
		mismatch     *inventory.LotAssignmentMismatchError
		expiry       *inventory.BatchExpiryConflictError
		insufficient *inventory.InsufficientStockError
	)
	switch {
	case errors.As(err, &ve):
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: in + "." + ve.Field,
			Message:  ve.Message,
		})
	case errors.Is(err, inventory.ErrProductNotFound):
		return huma.Error404NotFound("product not found")
	case errors.Is(err, inventory.ErrBatchNotFound):
		return huma.Error404NotFound("lot not found")
	case errors.Is(err, inventory.ErrBatchNotAllowed):
		return huma.Error409Conflict("product is not tracked by lot")
	case errors.Is(err, inventory.ErrLotsModuleDisabled):
		return errLotsModuleDisabled()
	case errors.Is(err, inventory.ErrProductBusy):
		return huma.Error409Conflict("product is busy with concurrent sales; retry")
	case errors.As(err, &negative):
		return huma.Error409Conflict("product has negative stock; adjust it before tracking lots",
			stockDetails("location has negative stock", negative.Locations)...)
	case errors.As(err, &mismatch):
		const msg = "lot assignments must add up to the stock of each location"
		if len(mismatch.Unbatched) == 0 {
			return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.assignments", Message: "product has no stock to assign"})
		}
		return huma.Error409Conflict(msg, stockDetails("stock to assign at the location", mismatch.Unbatched)...)
	case errors.Is(err, inventory.ErrActiveBatchStockExists):
		const msg = "product still has stock in lots"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.requires_lot", Message: msg})
	case errors.As(err, &expiry):
		return huma.Error409Conflict("lot has another expiry date", &huma.ErrorDetail{
			Location: "body.assignments",
			Message:  "lot is registered with another expiry date",
			Value:    map[string]string{"lot_code": expiry.LotCode, "expires_on": expiry.RegisteredExpiresOn.Format(time.DateOnly)},
		})
	case errors.Is(err, inventory.ErrDuplicateDisposalID):
		const msg = "disposal already exists"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.id", Message: msg})
	case errors.As(err, &insufficient):
		return huma.Error409Conflict("insufficient stock", &huma.ErrorDetail{
			Location: "body.quantity",
			Message:  "exceeds the lot's stock at the location",
			Value:    map[string]string{"available": inventory.FormatQuantity(insufficient.AvailableMilli)},
		})
	case errors.Is(err, auth.ErrInvalidPIN):
		return huma.Error403Forbidden("invalid PIN")
	case errors.Is(err, auth.ErrPINLocked):
		return huma.Error429TooManyRequests("too many failed PIN attempts, try again later")
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}

func errLotsModuleDisabled() error {
	return huma.Error403Forbidden("the lots module is not enabled for this business")
}

func stockDetails(message string, stock []inventory.LocationStock) []error {
	details := make([]error, len(stock))
	for i, s := range stock {
		details[i] = &huma.ErrorDetail{
			Location: "body.assignments",
			Message:  message,
			Value:    map[string]string{"location_id": s.LocationID.String(), "quantity": inventory.FormatQuantity(s.QtyMilli)},
		}
	}
	return details
}
