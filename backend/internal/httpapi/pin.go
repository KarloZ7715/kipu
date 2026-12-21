package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/alexedwards/scs/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

// PINSwitchInput is the request payload for POST /auth/pin-switch.
type PINSwitchInput struct {
	Body struct {
		UserID uuid.UUID `json:"user_id" doc:"Cashier to switch to, from GET /auth/pin-users."`
		PIN    string    `json:"pin" pattern:"^[0-9]{4,6}$" doc:"The cashier's 4 to 6 digit PIN."`
	}
}

// SetPINInput is the request payload for PUT /auth/me/pin.
type SetPINInput struct {
	Body struct {
		CurrentPassword string `json:"current_password" minLength:"1" maxLength:"256" doc:"The user's password, to confirm the change."`
		PIN             string `json:"pin" pattern:"^[0-9]{4,6}$" doc:"New 4 to 6 digit PIN."`
	}
}

// PINUserBody is a cashier the POS can switch to.
type PINUserBody struct {
	UserID   uuid.UUID `json:"user_id" doc:"Cashier user ID."`
	FullName string    `json:"full_name" doc:"Cashier display name."`
}

// PINUsersOutput is the response of GET /auth/pin-users.
type PINUsersOutput struct {
	Body struct {
		Users []PINUserBody `json:"users" doc:"Active cashiers with a PIN, ordered by name."`
	}
}

// pinMaxAttemptsText keeps the OpenAPI description in sync with auth.PINMaxAttempts.
var pinMaxAttemptsText = strconv.Itoa(auth.PINMaxAttempts)

func registerPIN(api huma.API, db auth.DB, sessions *scs.SessionManager) {
	sessionOnly := []map[string][]string{{sessionSecurityScheme: {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list-pin-users",
		Method:      http.MethodGet,
		Path:        "/auth/pin-users",
		Summary:     "List cashiers available for PIN switching",
		Description: "Returns the active cashiers of the session's tenant that have a PIN set, for the POS cashier picker.",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
	}, func(ctx context.Context, _ *struct{}) (*PINUsersOutput, error) {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}

		users, err := auth.ListPINUsers(ctx, db, principal.TenantID)
		if err != nil {
			return nil, huma.Error500InternalServerError("Could not list cashiers.")
		}

		out := &PINUsersOutput{}
		out.Body.Users = make([]PINUserBody, 0, len(users))
		for _, u := range users {
			out.Body.Users = append(out.Body.Users, PINUserBody{UserID: u.UserID, FullName: u.FullName})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "switch-cashier-by-pin",
		Method:      http.MethodPost,
		Path:        "/auth/pin-switch",
		Summary:     "Switch the active cashier with a PIN",
		Description: "Makes another cashier of the session's tenant the active user without a full logout, and rotates the session token. " +
			"After " + pinMaxAttemptsText + " wrong PINs in a row the cashier's PIN is locked for 15 minutes.",
		Tags:     []string{"Auth"},
		Security: sessionOnly,
		Errors:   []int{http.StatusForbidden, http.StatusTooManyRequests},
	}, func(ctx context.Context, input *PINSwitchInput) (*PrincipalOutput, error) {
		current, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}

		// The tenant always comes from the session, so a PIN can only switch
		// to a cashier of the same business.
		next, err := auth.SwitchByPIN(ctx, db, current.TenantID, input.Body.UserID, input.Body.PIN)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidPIN):
				// 403, not 401: the terminal session is still valid.
				return nil, huma.Error403Forbidden("Invalid PIN.")
			case errors.Is(err, auth.ErrPINLocked):
				return nil, huma.Error429TooManyRequests("Too many failed attempts. Try again later or log in with your password.")
			default:
				return nil, huma.Error500InternalServerError("Could not switch cashier.")
			}
		}

		if err := auth.PutSession(ctx, sessions, next); err != nil {
			return nil, huma.Error500InternalServerError("Could not update session.")
		}
		return principalOutput(next), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "set-my-pin",
		Method:        http.MethodPut,
		Path:          "/auth/me/pin",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Set my PIN",
		Description:   "Sets the authenticated cashier's PIN after confirming their password, and clears any PIN lockout. Only cashiers can have a PIN.",
		Tags:          []string{"Auth"},
		Security:      sessionOnly,
		Errors:        []int{http.StatusForbidden},
	}, func(ctx context.Context, input *SetPINInput) (*struct{}, error) {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}

		err := auth.SetPIN(ctx, db, principal, input.Body.CurrentPassword, input.Body.PIN)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidCredentials):
				return nil, huma.Error403Forbidden("Invalid password.")
			case errors.Is(err, auth.ErrPINNotAllowed):
				return nil, huma.Error403Forbidden("Only cashiers can use a PIN.")
			case errors.Is(err, auth.ErrInvalidPINFormat):
				return nil, huma.Error422UnprocessableEntity("PIN must be 4 to 6 digits.")
			default:
				return nil, huma.Error500InternalServerError("Could not set PIN.")
			}
		}
		return nil, nil
	})
}
