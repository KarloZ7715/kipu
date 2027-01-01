package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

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
		PIN             string `json:"pin" pattern:"^[0-9]{4,6}$" doc:"New PIN: 6 digits for an owner or admin, neither repeated nor consecutive, and 4 to 6 for a cashier."`
	}
}

// PINUserBody is an active user with a PIN.
type PINUserBody struct {
	UserID   uuid.UUID `json:"user_id" doc:"User ID."`
	FullName string    `json:"full_name" doc:"User display name."`
}

// PINUsersOutput is the response of GET /auth/pin-users and GET /auth/supervisors.
type PINUsersOutput struct {
	Body struct {
		Users []PINUserBody `json:"users" nullable:"false" doc:"Active users with a PIN, ordered by name."`
	}
}

func registerPIN(api huma.API, db auth.DB, sessions *scs.SessionManager, policy policyCheck) {
	posRoles := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier)

	huma.Register(api, huma.Operation{
		OperationID: "list-pin-users",
		Method:      http.MethodGet,
		Path:        "/auth/pin-users",
		Summary:     "List cashiers available for PIN switching",
		Description: "Returns the active cashiers of the session's tenant that have a PIN set, for the POS cashier picker.",
		Tags:        []string{"Auth"},
		Security:    posRoles,
		Metadata:    allowWhilePolicyDue(),
	}, func(ctx context.Context, _ *struct{}) (*PINUsersOutput, error) {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}

		return pinUsersOutput(auth.ListPINUsers(ctx, db, principal.TenantID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-supervisors",
		Method:      http.MethodGet,
		Path:        "/auth/supervisors",
		Summary:     "List supervisors who can approve with a PIN",
		Description: "Returns the active owners and admins of the session's tenant that have a PIN set, for the approval picker. They cannot be switched to with it.",
		Tags:        []string{"Auth"},
		Security:    requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier, auth.RoleWarehouse),
	}, func(ctx context.Context, _ *struct{}) (*PINUsersOutput, error) {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}

		return pinUsersOutput(auth.ListSupervisors(ctx, db, principal.TenantID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "switch-cashier-by-pin",
		Method:      http.MethodPost,
		Path:        "/auth/pin-switch",
		Summary:     "Switch the active cashier with a PIN",
		Description: fmt.Sprintf(
			"Makes another cashier of the session's tenant the active user without a full logout, and rotates the session token. After %d wrong PINs in a row the cashier's PIN is locked for %d minutes.",
			auth.PINMaxAttempts, int(auth.PINLockout.Minutes()),
		),
		Tags:     []string{"Auth"},
		Security: posRoles,
		Metadata: allowWhilePolicyDue(),
		Errors: []int{
			http.StatusUnauthorized, http.StatusForbidden,
			http.StatusTooManyRequests, http.StatusServiceUnavailable,
		},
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
			case errors.Is(err, auth.ErrLoginBusy):
				return nil, errPINBusy()
			default:
				return nil, huma.Error500InternalServerError("Could not switch cashier.")
			}
		}

		if err := policy.mark(ctx, &next); err != nil {
			return nil, huma.Error500InternalServerError("Could not switch cashier.")
		}

		// The terminal stays the same whoever uses it.
		if err := auth.PutSession(ctx, sessions, next, auth.SessionDeviceID(ctx, sessions)); err != nil {
			return nil, huma.Error500InternalServerError("Could not update session.")
		}
		next.EnabledModules = current.EnabledModules
		next.Device = current.Device
		return principalOutput(next), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "set-my-pin",
		Method:        http.MethodPut,
		Path:          "/auth/me/pin",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Set my PIN",
		Description:   "Sets the authenticated user's PIN after confirming their password, and clears any PIN lockout. Cashiers switch the active user with it; owners and admins approve operations with it.",
		Tags:          []string{"Auth"},
		Security:      posRoles,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden},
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
				return nil, huma.Error403Forbidden("Your role cannot have a PIN.")
			case errors.Is(err, auth.ErrInvalidPINFormat):
				return nil, huma.Error422UnprocessableEntity("Invalid PIN format.", &huma.ErrorDetail{
					Location: "body.pin", Message: "must be 6 digits, or 4 to 6 for a cashier",
				})
			case errors.Is(err, auth.ErrGuessablePIN):
				return nil, huma.Error422UnprocessableEntity("The PIN is too easy to guess.", &huma.ErrorDetail{
					Location: "body.pin", Message: "must not repeat one digit or have consecutive digits",
				})
			default:
				return nil, huma.Error500InternalServerError("Could not set PIN.")
			}
		}
		return nil, nil
	})
}

// errPINBusy answers a PIN check that found no free slot. No attempt was
// counted, so it can be retried right away.
func errPINBusy() error {
	return retryLater(huma.Error503ServiceUnavailable("The server is busy. Try again."), time.Second)
}

func pinUsersOutput(users []auth.PINUser, err error) (*PINUsersOutput, error) {
	if err != nil {
		return nil, huma.Error500InternalServerError("Could not list users.")
	}

	out := &PINUsersOutput{}
	out.Body.Users = make([]PINUserBody, 0, len(users))
	for _, u := range users {
		out.Body.Users = append(out.Body.Users, PINUserBody(u))
	}
	return out, nil
}
