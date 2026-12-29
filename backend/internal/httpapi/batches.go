package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

// ProductBatchBody is the stock of one lot at one location.
type ProductBatchBody struct {
	BatchID      *uuid.UUID `json:"batch_id" doc:"Lot ID, or null when the product is not tracked by lot."`
	LotCode      *string    `json:"lot_code" doc:"Lot code, or null when the product is not tracked by lot."`
	ExpiresOn    *string    `json:"expires_on" doc:"Last calendar day the lot can be sold (YYYY-MM-DD), or null when the product is not tracked by lot."`
	IsExpired    bool       `json:"is_expired" doc:"Whether the lot expired and is blocked from sale."`
	LocationID   uuid.UUID  `json:"location_id" doc:"Location ID."`
	LocationName string     `json:"location_name" doc:"Location name."`
	Quantity     string     `json:"quantity" doc:"Stock in base units (3-decimal string)."`
	AvgCost      *string    `json:"avg_cost,omitempty" required:"false" doc:"Average cost per base unit in pesos (6-decimal string), omitted for roles that cannot view costs."`
	StockVersion *uuid.UUID `json:"stock_version" doc:"Identifies the last change to quantity, or null without one. Send it with POST /inventory/counts."`
}

// ProductBatchesOutput is the response of GET /products/{id}/batches.
type ProductBatchesOutput struct {
	Body struct {
		ProductID   uuid.UUID          `json:"product_id" doc:"Product ID."`
		ProductName string             `json:"product_name" doc:"Product name."`
		BaseUnit    string             `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base inventory unit."`
		RequiresLot bool               `json:"requires_lot" doc:"Whether the product is tracked by lot."`
		IsMedicine  bool               `json:"is_medicine" doc:"Whether the product is a medicine."`
		OnHand      string             `json:"on_hand" doc:"Total stock in base units (3-decimal string)."`
		Sellable    string             `json:"sellable" doc:"Positive stock that has not expired (3-decimal string)."`
		Expired     string             `json:"expired" doc:"Stock of expired lots (3-decimal string)."`
		AvgCost     *string            `json:"avg_cost,omitempty" required:"false" doc:"Average cost per base unit in pesos, weighted by stock (6-decimal string). Omitted for roles that cannot view costs."`
		Batches     []ProductBatchBody `json:"batches" nullable:"false" doc:"Stock by lot and location, soonest expiry first. A lot or location without a row has quantity 0.000 and no stock_version."`
	}
}

type listExpiringBatchesInput struct {
	WithinDays     int32  `query:"within_days" default:"90" minimum:"0" maximum:"3650" doc:"How many days ahead to look. 0 means lots that expire today."`
	LocationID     string `query:"location_id" format:"uuid" doc:"Filter by location UUID."`
	IncludeExpired bool   `query:"include_expired" default:"true" doc:"Whether to include lots that already expired."`
	Limit          int32  `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset         int32  `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

// ExpiringBatchBody is the stock of an expired or expiring lot at one location.
type ExpiringBatchBody struct {
	BatchID      uuid.UUID `json:"batch_id" doc:"Lot ID."`
	LotCode      string    `json:"lot_code" doc:"Lot code."`
	ExpiresOn    string    `json:"expires_on" doc:"Last calendar day the lot can be sold (YYYY-MM-DD)."`
	DaysLeft     int32     `json:"days_left" doc:"Days until expires_on, negative once expired."`
	ProductID    uuid.UUID `json:"product_id" doc:"Product ID."`
	ProductName  string    `json:"product_name" doc:"Product name."`
	BaseUnit     string    `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base inventory unit."`
	LocationID   uuid.UUID `json:"location_id" doc:"Location ID."`
	LocationName string    `json:"location_name" doc:"Location name."`
	Quantity     string    `json:"quantity" doc:"Stock in base units (3-decimal string)."`
}

// ExpiringBatchesOutput is the response of GET /inventory/expiring-batches.
type ExpiringBatchesOutput struct {
	Body struct {
		Items []ExpiringBatchBody `json:"items" nullable:"false" doc:"Lots with stock, soonest expiry first."`
		Total int64               `json:"total" doc:"Total lots and locations matching the filter."`
	}
}

type suggestBatchesInput struct {
	ID         uuid.UUID `path:"id" doc:"Product ID."`
	Quantity   string    `query:"quantity" required:"true" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Quantity to take, in base units, greater than 0."`
	LocationID string    `query:"location_id" format:"uuid" doc:"Location UUID. Optional when the business has a single location."`
}

// BatchPickBody is a quantity to take from a lot.
type BatchPickBody struct {
	BatchID   uuid.UUID `json:"batch_id" doc:"Lot ID."`
	LotCode   string    `json:"lot_code" doc:"Lot code."`
	ExpiresOn string    `json:"expires_on" doc:"Last calendar day the lot can be sold (YYYY-MM-DD)."`
	Quantity  string    `json:"quantity" doc:"Quantity to take in base units (3-decimal string)."`
}

// BatchSuggestionOutput is the response of GET /products/{id}/batch-suggestion.
type BatchSuggestionOutput struct {
	Body struct {
		Picks           []BatchPickBody `json:"picks" nullable:"false" doc:"Lots to take the quantity from, soonest expiry first."`
		MissingQuantity string          `json:"missing_quantity" doc:"Part of the quantity that unexpired lots cannot cover (3-decimal string)."`
	}
}

// LotAssignmentBody puts part of a location's existing stock into a lot.
type LotAssignmentBody struct {
	LocationID uuid.UUID `json:"location_id" doc:"Location ID."`
	LotCode    string    `json:"lot_code" minLength:"1" maxLength:"100" doc:"Lot code: 1 to 40 letters, digits, spaces, or . / _ -. Stored in uppercase."`
	ExpiresOn  string    `json:"expires_on" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Last calendar day the lot can be sold (YYYY-MM-DD), even if it already passed."`
	Quantity   string    `json:"quantity" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Quantity in base units, greater than 0."`
}

type lotTrackingInput struct {
	ID   uuid.UUID `path:"id" doc:"Product ID."`
	Body struct {
		RequiresLot bool                `json:"requires_lot" doc:"Whether to track the product by lot and expiry date."`
		IsMedicine  bool                `json:"is_medicine" doc:"Whether it is a medicine. Needs requires_lot."`
		Assignments []LotAssignmentBody `json:"assignments,omitempty" maxItems:"500" doc:"Lots of the existing stock. When turning tracking on, they must add up to the stock of each location; otherwise leave it out."`
	}
}

// LotTrackingBody is how a product's lots are tracked.
type LotTrackingBody struct {
	ProductID   uuid.UUID `json:"product_id" doc:"Product ID."`
	RequiresLot bool      `json:"requires_lot" doc:"Whether the product is tracked by lot."`
	IsMedicine  bool      `json:"is_medicine" doc:"Whether the product is a medicine."`
}

// LotTrackingOutput is the response of PUT /products/{id}/lot-tracking.
type LotTrackingOutput struct {
	Body LotTrackingBody
}

type disposeBatchInput struct {
	Body struct {
		ID         uuid.UUID         `json:"id" doc:"Movement ID, a UUID generated by the client. Repeating it returns 409 instead of taking the stock out twice."`
		LocationID *uuid.UUID        `json:"location_id,omitempty" doc:"Location ID. Optional when the business has a single location."`
		BatchID    uuid.UUID         `json:"batch_id" doc:"Lot ID."`
		Kind       string            `json:"kind" enum:"writeoff,supplier_return" doc:"Whether the stock is written off or returned to its supplier."`
		Quantity   string            `json:"quantity" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Quantity in base units, greater than 0."`
		ReasonCode string            `json:"reason_code,omitempty" enum:"shrinkage,damage,theft,expired" doc:"Classification of a write-off."`
		Reason     string            `json:"reason,omitempty" minLength:"1" maxLength:"500" doc:"Why the stock leaves. Required without reason_code."`
		Approval   SupervisorPINBody `json:"approval" doc:"Supervisor approval, required from every role."`
	}
}

// BatchDisposalBody is a recorded disposal. Every role reads it, so it must
// never include costs.
type BatchDisposalBody struct {
	ID           uuid.UUID `json:"id" doc:"Movement ID."`
	ProductID    uuid.UUID `json:"product_id" doc:"Product ID."`
	BatchID      uuid.UUID `json:"batch_id" doc:"Lot ID."`
	LocationID   uuid.UUID `json:"location_id" doc:"Location ID."`
	Kind         string    `json:"kind" enum:"writeoff,supplier_return" doc:"How the stock left."`
	Quantity     string    `json:"quantity" doc:"Quantity taken out in base units (3-decimal string)."`
	BalanceAfter string    `json:"balance_after" doc:"Stock of the lot left at the location (3-decimal string)."`
	ReasonCode   *string   `json:"reason_code" enum:"shrinkage,damage,theft,expired" doc:"Classification of a write-off, or null."`
	Reason       *string   `json:"reason" doc:"Why the stock left, or null when only reason_code was given."`
	AuthorizedBy uuid.UUID `json:"authorized_by" doc:"Supervisor that approved it."`
	CreatedAt    time.Time `json:"created_at" doc:"Creation timestamp."`
}

// BatchDisposalOutput wraps a single disposal.
type BatchDisposalOutput struct {
	Body BatchDisposalBody
}

func registerBatches(api huma.API, db database.Beginner) {
	stockStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleWarehouse)
	tags := []string{"Inventory"}

	huma.Register(api, huma.Operation{
		OperationID: "list-product-batches",
		Method:      http.MethodGet,
		Path:        "/products/{id}/batches",
		Summary:     "List a product's stock by lot",
		Description: "Costs are included only for owner and admin.",
		Tags:        tags,
		Security:    stockStaff,
	}, func(ctx context.Context, input *idPathInput) (*ProductBatchesOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		stock, err := inventory.ListProductBatches(ctx, db, p.TenantID, input.ID, auth.HasRole(p.Role, auth.RoleOwner, auth.RoleAdmin))
		if err != nil {
			return nil, mapInventoryError(err, "query")
		}
		out := &ProductBatchesOutput{}
		out.Body.ProductID = stock.ProductID
		out.Body.ProductName = stock.ProductName
		out.Body.BaseUnit = stock.BaseUnit
		out.Body.RequiresLot = stock.RequiresLot
		out.Body.IsMedicine = stock.IsMedicine
		out.Body.OnHand = stock.OnHand
		out.Body.Sellable = stock.Sellable
		out.Body.Expired = stock.Expired
		out.Body.AvgCost = stock.AvgCost
		out.Body.Batches = make([]ProductBatchBody, len(stock.Balances))
		for i, b := range stock.Balances {
			out.Body.Batches[i] = ProductBatchBody{
				BatchID:      b.BatchID,
				LotCode:      b.LotCode,
				ExpiresOn:    b.ExpiresOn,
				IsExpired:    b.Expired,
				LocationID:   b.LocationID,
				LocationName: b.LocationName,
				Quantity:     b.Quantity,
				AvgCost:      b.AvgCost,
				StockVersion: b.StockVersion,
			}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-expiring-batches",
		Method:      http.MethodGet,
		Path:        "/inventory/expiring-batches",
		Summary:     "List lots with stock that expired or expire soon",
		Tags:        tags,
		Security:    stockStaff,
	}, func(ctx context.Context, input *listExpiringBatchesInput) (*ExpiringBatchesOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		locationID, err := parseOptionalQueryUUID("query.location_id", input.LocationID)
		if err != nil {
			return nil, err
		}
		page, err := inventory.ListExpiringBatches(ctx, db, p.TenantID, inventory.ExpiringFilter{
			WithinDays:     input.WithinDays,
			LocationID:     locationID,
			ExcludeExpired: !input.IncludeExpired,
			Limit:          input.Limit,
			Offset:         input.Offset,
		})
		if err != nil {
			return nil, mapInventoryError(err, "query")
		}
		out := &ExpiringBatchesOutput{}
		out.Body.Total = page.Total
		out.Body.Items = make([]ExpiringBatchBody, len(page.Items))
		for i, b := range page.Items {
			out.Body.Items[i] = ExpiringBatchBody(b)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "suggest-product-batches",
		Method:      http.MethodGet,
		Path:        "/products/{id}/batch-suggestion",
		Summary:     "Suggest the lots to take a quantity from",
		Description: "Picks the unexpired lots that expire first. It reserves nothing. Returns 409 when the product is not tracked by lot.",
		Tags:        tags,
		Security:    sessionSecurity(),
	}, func(ctx context.Context, input *suggestBatchesInput) (*BatchSuggestionOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		qtyMilli, err := inventory.ParseQuantity(input.Quantity)
		if err != nil {
			return nil, mapInventoryError(err, "query")
		}
		explicit, err := parseOptionalQueryUUID("query.location_id", input.LocationID)
		if err != nil {
			return nil, err
		}
		locationID, err := inventory.ResolveLocation(ctx, db, p.TenantID, explicit)
		if err != nil {
			return nil, mapInventoryError(err, "query")
		}
		suggestion, err := inventory.SuggestFEFO(ctx, db, p.TenantID, input.ID, locationID, qtyMilli)
		if err != nil {
			return nil, mapInventoryError(err, "query")
		}
		out := &BatchSuggestionOutput{}
		out.Body.MissingQuantity = inventory.FormatQuantity(suggestion.MissingMilli)
		out.Body.Picks = make([]BatchPickBody, len(suggestion.Picks))
		for i, pick := range suggestion.Picks {
			out.Body.Picks[i] = BatchPickBody{
				BatchID:   pick.BatchID,
				LotCode:   pick.LotCode,
				ExpiresOn: pick.ExpiresOn.Format(time.DateOnly),
				Quantity:  inventory.FormatQuantity(pick.QtyMilli),
			}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "configure-lot-tracking",
		Method:      http.MethodPut,
		Path:        "/products/{id}/lot-tracking",
		Summary:     "Change whether a product is tracked by lot",
		Description: "Turning it on needs the lots module (403) and moves all existing stock into the given lots at its current average cost. Returns 409 when the assignments do not add up to the stock of each location, when a location has negative stock, when turning it off while lots have stock, or when concurrent sales keep the product busy.",
		Tags:        tags,
		Security:    requireRoles(auth.RoleOwner, auth.RoleAdmin),
	}, func(ctx context.Context, input *lotTrackingInput) (*LotTrackingOutput, error) {
		in := inventory.LotTrackingInput{
			RequiresLot: input.Body.RequiresLot,
			IsMedicine:  input.Body.IsMedicine,
			Assignments: make([]inventory.LotAssignment, len(input.Body.Assignments)),
		}
		for i, a := range input.Body.Assignments {
			field := fmt.Sprintf("body.assignments[%d]", i)
			expiresOn, err := time.Parse(time.DateOnly, a.ExpiresOn)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
					Location: field + ".expires_on", Message: "must be a valid YYYY-MM-DD date", Value: a.ExpiresOn,
				})
			}
			qtyMilli, err := inventory.ParseQuantity(a.Quantity)
			if err != nil {
				return nil, mapInventoryError(err, field)
			}
			in.Assignments[i] = inventory.LotAssignment{
				LocationID: a.LocationID, LotCode: a.LotCode, ExpiresOn: expiresOn, QtyMilli: qtyMilli,
			}
		}
		result, err := inventory.ConfigureLotTracking(ctx, db, input.ID, in)
		if err != nil {
			return nil, mapInventoryError(err, "body")
		}
		return &LotTrackingOutput{Body: LotTrackingBody(result)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "dispose-batch",
		Method:      http.MethodPost,
		Path:        "/inventory/batch-disposals",
		Summary:     "Write off a lot's stock or return it to its supplier",
		Description: fmt.Sprintf(
			"The only way out for expired stock. Every role needs the PIN of an owner or admin. A wrong PIN returns 403, and after %d in a row that PIN is locked for %d minutes (429). A repeated ID returns 409 with an error at body.id.",
			auth.PINMaxAttempts, int(auth.PINLockout.Minutes()),
		),
		Tags:          tags,
		Security:      sessionSecurity(),
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *disposeBatchInput) (*BatchDisposalOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		qtyMilli, err := inventory.ParseQuantity(input.Body.Quantity)
		if err != nil {
			return nil, mapInventoryError(err, "body")
		}
		locationID, err := inventory.ResolveLocation(ctx, db, p.TenantID, input.Body.LocationID)
		if err != nil {
			return nil, mapInventoryError(err, "body")
		}
		in := inventory.BatchDisposalInput{
			ID:         input.Body.ID,
			LocationID: locationID,
			BatchID:    input.Body.BatchID,
			Kind:       inventory.DisposalKind(input.Body.Kind),
			QtyMilli:   qtyMilli,
			ReasonCode: inventory.ReasonCode(input.Body.ReasonCode),
			Reason:     input.Body.Reason,
		}
		// Everything is valid before the PIN is checked, so a mistake elsewhere in
		// the request never counts as a wrong PIN.
		if err := inventory.ValidateBatchDisposalInput(in); err != nil {
			return nil, mapInventoryError(err, "body")
		}
		approval, err := auth.ApproveByPIN(ctx, db, p.TenantID, input.Body.Approval.UserID, input.Body.Approval.PIN)
		if err != nil {
			return nil, mapInventoryError(err, "body")
		}
		result, err := inventory.DisposeBatch(ctx, db, approval, in)
		if err != nil {
			return nil, mapInventoryError(err, "body")
		}
		var reasonCode *string
		if input.Body.ReasonCode != "" {
			reasonCode = &input.Body.ReasonCode
		}
		return &BatchDisposalOutput{Body: BatchDisposalBody{
			ID:           result.MovementID,
			ProductID:    result.ProductID,
			BatchID:      in.BatchID,
			LocationID:   in.LocationID,
			Kind:         input.Body.Kind,
			Quantity:     inventory.FormatQuantity(in.QtyMilli),
			BalanceAfter: inventory.FormatQuantity(result.BalanceAfterMilli),
			ReasonCode:   reasonCode,
			Reason:       result.Reason,
			AuthorizedBy: result.AuthorizedBy,
			CreatedAt:    result.CreatedAt,
		}}, nil
	})
}
