package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
)

// DiscountPolicyOutput is how much discount a cashier may give alone.
type DiscountPolicyOutput struct {
	Body struct {
		CashierLimitPercent string `json:"cashier_limit_percent" doc:"Percentage off its list price that a cashier may give on a line without a supervisor's PIN (2-decimal string)."`
	}
}

type setDiscountPolicyInput struct {
	Body struct {
		CashierLimitPercent string `json:"cashier_limit_percent" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"From 0, which asks for a PIN for any discount, to 100."`
	}
}

func registerDiscounts(api huma.API, db database.Beginner) {
	tags := []string{"Sales"}

	huma.Register(api, huma.Operation{
		OperationID: "get-discount-policy",
		Method:      http.MethodGet,
		Path:        "/discount-policy",
		Summary:     "Get how much discount a cashier may give",
		Tags:        tags,
		Security:    requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier),
	}, func(ctx context.Context, _ *struct{}) (*DiscountPolicyOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		return discountPolicyOutput(sales.DiscountLimit(ctx, db, p.TenantID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "set-discount-policy",
		Method:      http.MethodPut,
		Path:        "/discount-policy",
		Summary:     "Set how much discount a cashier may give",
		Description: "Applies from the next sale. Owners and admins have no limit.",
		Tags:        tags,
		Security:    requireRoles(auth.RoleOwner, auth.RoleAdmin),
	}, func(ctx context.Context, input *setDiscountPolicyInput) (*DiscountPolicyOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		return discountPolicyOutput(sales.SetDiscountLimit(ctx, db, p.TenantID, input.Body.CashierLimitPercent))
	})
}

func discountPolicyOutput(limit string, err error) (*DiscountPolicyOutput, error) {
	if err != nil {
		return nil, mapSalesError(err)
	}
	out := &DiscountPolicyOutput{}
	out.Body.CashierLimitPercent = limit
	return out, nil
}
