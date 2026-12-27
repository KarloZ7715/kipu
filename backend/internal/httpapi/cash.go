package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

// CashSessionSummaryBody identifies a register's open session. Cashiers read
// it, so it must never include the expected cash.
type CashSessionSummaryBody struct {
	// Huma only marks scalar pointers as nullable. Without this, open_session
	// would not admit null in the generated types.
	_            struct{}  `nullable:"true"`
	ID           uuid.UUID `json:"id" doc:"Session ID."`
	OpenedAt     time.Time `json:"opened_at" doc:"Opening timestamp."`
	OpenedByName string    `json:"opened_by_name" doc:"Full name of the user that opened it."`
}

// CashRegisterBody is a cash register with its open session.
type CashRegisterBody struct {
	ID           uuid.UUID               `json:"id" doc:"Cash register ID."`
	LocationID   uuid.UUID               `json:"location_id" doc:"Location ID."`
	LocationName string                  `json:"location_name" doc:"Location name."`
	Code         string                  `json:"code" doc:"Short code, unique in the business."`
	Name         string                  `json:"name" doc:"Display name."`
	IsActive     bool                    `json:"is_active" doc:"Whether sessions can be opened on it."`
	OpenSession  *CashSessionSummaryBody `json:"open_session" doc:"Open session, or null when the register is closed."`
	CreatedAt    time.Time               `json:"created_at" doc:"Creation timestamp."`
	UpdatedAt    time.Time               `json:"updated_at" doc:"Last update timestamp."`
}

// CashRegisterOutput wraps a single cash register.
type CashRegisterOutput struct {
	Body CashRegisterBody
}

// CashRegisterListOutput wraps the registers of the business.
type CashRegisterListOutput struct {
	Body struct {
		Items []CashRegisterBody `json:"items" nullable:"false" doc:"Registers ordered by code."`
	}
}

type cashRegisterCreateInput struct {
	Body struct {
		LocationID *uuid.UUID `json:"location_id,omitempty" doc:"Location ID. Optional when the business has a single location."`
		Code       string     `json:"code" minLength:"1" maxLength:"10" pattern:"^[A-Za-z0-9-]+$" doc:"Short code, unique in the business and stored in uppercase."`
		Name       string     `json:"name" minLength:"1" maxLength:"60" doc:"Display name."`
	}
}

type cashRegisterUpdateInput struct {
	ID   uuid.UUID `path:"id" doc:"Cash register ID."`
	Body struct {
		Code     string `json:"code" minLength:"1" maxLength:"10" pattern:"^[A-Za-z0-9-]+$" doc:"Short code, unique in the business and stored in uppercase."`
		Name     string `json:"name" minLength:"1" maxLength:"60" doc:"Display name."`
		IsActive bool   `json:"is_active" doc:"False deactivates the register, which needs its session closed."`
	}
}

type openCashSessionInput struct {
	ID   uuid.UUID `path:"id" doc:"Cash register ID."`
	Body struct {
		OpeningCashCents int64 `json:"opening_cash_cents" minimum:"0" maximum:"100000000000" doc:"Cash in the drawer at opening, in minor units (cents). It cannot be edited later."`
	}
}

func registerCash(api huma.API, db database.Beginner) {
	managers := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	registerStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier)

	huma.Register(api, huma.Operation{
		OperationID: "list-cash-registers",
		Method:      http.MethodGet,
		Path:        "/cash-registers",
		Summary:     "List cash registers with their open session",
		Tags:        []string{"Cash"},
		Security:    registerStaff,
	}, func(ctx context.Context, _ *struct{}) (*CashRegisterListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		registers, err := cash.ListRegisters(ctx, db, p.TenantID)
		if err != nil {
			return nil, mapCashError(err)
		}
		out := &CashRegisterListOutput{}
		out.Body.Items = make([]CashRegisterBody, len(registers))
		for i, r := range registers {
			out.Body.Items[i] = cashRegisterToBody(r)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-cash-register",
		Method:        http.MethodPost,
		Path:          "/cash-registers",
		Summary:       "Create a cash register",
		Tags:          []string{"Cash"},
		Security:      managers,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *cashRegisterCreateInput) (*CashRegisterOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		return cashRegisterOutput(cash.CreateRegister(ctx, db, p.TenantID, input.Body.LocationID, input.Body.Code, input.Body.Name))
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-cash-register",
		Method:      http.MethodPut,
		Path:        "/cash-registers/{id}",
		Summary:     "Rename, deactivate, or reactivate a cash register",
		Tags:        []string{"Cash"},
		Security:    managers,
	}, func(ctx context.Context, input *cashRegisterUpdateInput) (*CashRegisterOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		return cashRegisterOutput(cash.UpdateRegister(ctx, db, p.TenantID, input.ID, cash.RegisterInput(input.Body)))
	})

	huma.Register(api, huma.Operation{
		OperationID:   "open-cash-session",
		Method:        http.MethodPost,
		Path:          "/cash-registers/{id}/sessions",
		Summary:       "Open a session on a cash register",
		Tags:          []string{"Cash"},
		Security:      registerStaff,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *openCashSessionInput) (*CashRegisterOutput, error) {
		if _, err := mustPrincipal(ctx); err != nil {
			return nil, err
		}
		return cashRegisterOutput(cash.OpenSession(ctx, db, input.ID, input.Body.OpeningCashCents))
	})
}

func cashRegisterOutput(r cash.Register, err error) (*CashRegisterOutput, error) {
	if err != nil {
		return nil, mapCashError(err)
	}
	return &CashRegisterOutput{Body: cashRegisterToBody(r)}, nil
}

func cashRegisterToBody(r cash.Register) CashRegisterBody {
	body := CashRegisterBody{
		ID:           r.ID,
		LocationID:   r.LocationID,
		LocationName: r.LocationName,
		Code:         r.Code,
		Name:         r.Name,
		IsActive:     r.IsActive,
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
	if r.SessionID != nil && r.OpenedAt != nil && r.OpenedByName != nil {
		body.OpenSession = &CashSessionSummaryBody{ID: *r.SessionID, OpenedAt: *r.OpenedAt, OpenedByName: *r.OpenedByName}
	}
	return body
}

func mapCashError(err error) error {
	var ve *cash.ValidationError
	switch {
	case errors.As(err, &ve):
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: "body." + ve.Field,
			Message:  ve.Message,
		})
	case errors.Is(err, cash.ErrNotFound):
		return huma.Error404NotFound("cash register not found")
	case errors.Is(err, cash.ErrDuplicateCode):
		const msg = "cash register code already exists"
		return huma.Error409Conflict(msg, &huma.ErrorDetail{Location: "body.code", Message: msg})
	case errors.Is(err, cash.ErrSessionOpen):
		return huma.Error409Conflict("cash register has an open session")
	case errors.Is(err, cash.ErrRegisterInactive):
		return huma.Error409Conflict("cash register is inactive")
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}
