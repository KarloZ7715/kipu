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
	"github.com/KarloZ7715/kipu/backend/internal/users"
)

// UserBody is a person of the business.
type UserBody struct {
	ID               uuid.UUID `json:"id" doc:"User ID."`
	FullName         string    `json:"full_name" doc:"User display name."`
	Role             string    `json:"role" enum:"owner,admin,cashier,warehouse" doc:"Fixed user role."`
	IsActive         bool      `json:"is_active" doc:"Whether the user can enter."`
	Email            *string   `json:"email" doc:"Login email, or null for a cashier who only uses a PIN."`
	HasPIN           bool      `json:"has_pin" doc:"Whether the user has a PIN."`
	AwaitingPassword bool      `json:"awaiting_password" doc:"Whether the user still has to choose a password."`
	PolicyAccepted   bool      `json:"policy_accepted" doc:"Whether the user accepted the current privacy policy."`
}

// UserAccessBody is a one-time access. The API cannot show it again.
type UserAccessBody struct {
	_         struct{}  `nullable:"true"`
	Token     string    `json:"token" doc:"One-time token for POST /auth/password-setup."`
	ExpiresAt time.Time `json:"expires_at" doc:"When the token stops working."`
}

// UserSavedOutput wraps a user after a change.
type UserSavedOutput struct {
	Body struct {
		User   UserBody        `json:"user" doc:"The user after the change."`
		Access *UserAccessBody `json:"access" doc:"One-time access to pass on to the user, or null when they do not need one."`
	}
}

// UserListOutput wraps the users of the business.
type UserListOutput struct {
	Body struct {
		Items      []UserBody `json:"items" nullable:"false" doc:"Active users first, by name."`
		AdminLimit *int32     `json:"admin_limit" doc:"How many active users who are not cashiers are allowed, or null without a limit."`
		AdminCount int64      `json:"admin_count" doc:"Active users who are not cashiers."`
	}
}

type userCreateInput struct {
	Body struct {
		FullName string  `json:"full_name" minLength:"1" maxLength:"120" doc:"User display name."`
		Role     string  `json:"role" enum:"owner,admin,cashier,warehouse" doc:"Fixed user role. Only an owner can assign owner."`
		Email    *string `json:"email,omitempty" format:"email" maxLength:"254" doc:"Login email. Every role but cashier requires one; it cannot be changed later."`
		PIN      *string `json:"pin,omitempty" pattern:"^[0-9]{4,6}$" doc:"PIN of a cashier, who requires one. No other role accepts it."`
	}
}

type userUpdateInput struct {
	ID   uuid.UUID `path:"id" doc:"User ID."`
	Body struct {
		FullName *string `json:"full_name,omitempty" minLength:"1" maxLength:"120" doc:"User display name."`
		Role     *string `json:"role,omitempty" enum:"owner,admin,cashier,warehouse" doc:"Fixed user role. Only an owner can assign or remove owner."`
		IsActive *bool   `json:"is_active,omitempty" doc:"False deactivates the user and closes their sessions."`
		Email    *string `json:"email,omitempty" format:"email" maxLength:"254" doc:"Login email, required to give another role to a cashier without one. It cannot be changed later."`
		PIN      *string `json:"pin,omitempty" pattern:"^[0-9]{4,6}$" doc:"New PIN of a cashier, required when the user becomes one."`
	}
}

type userIDInput struct {
	ID uuid.UUID `path:"id" doc:"User ID."`
}

func registerUsers(api huma.API, db database.Beginner) {
	managers := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	const rules = " Only an owner can manage owners (403). A taken email, removing the last active owner, and exceeding the limit of users who are not cashiers return 409."

	huma.Register(api, huma.Operation{
		OperationID: "list-users",
		Method:      http.MethodGet,
		Path:        "/users",
		Summary:     "List the users of the business",
		Tags:        []string{"Users"},
		Security:    managers,
	}, func(ctx context.Context, _ *struct{}) (*UserListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		team, err := users.List(ctx, db, p.TenantID)
		if err != nil {
			return nil, mapUserError(err)
		}
		out := &UserListOutput{}
		out.Body.Items = make([]UserBody, len(team.Users))
		for i, u := range team.Users {
			out.Body.Items[i] = userToBody(u)
		}
		out.Body.AdminLimit = team.AdminLimit
		out.Body.AdminCount = team.AdminCount
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-user",
		Method:        http.MethodPost,
		Path:          "/users",
		Summary:       "Create a user",
		Description:   "Creates a cashier with a PIN, or another role with an email and a one-time access to choose a password." + rules,
		Tags:          []string{"Users"},
		Security:      managers,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *userCreateInput) (*UserSavedOutput, error) {
		return userSavedOutput(users.Create(ctx, db, users.Input(input.Body)))
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-user",
		Method:      http.MethodPatch,
		Path:        "/users/{id}",
		Summary:     "Change, deactivate, or reactivate a user",
		Description: "Changes only the fields sent. Users are never deleted. A cashier who gets another role loses the PIN, and so does anyone who moves to warehouse." + rules,
		Tags:        []string{"Users"},
		Security:    managers,
	}, func(ctx context.Context, input *userUpdateInput) (*UserSavedOutput, error) {
		return userSavedOutput(users.Update(ctx, db, input.ID, users.Change(input.Body)))
	})

	huma.Register(api, huma.Operation{
		OperationID: "renew-user-access",
		Method:      http.MethodPost,
		Path:        "/users/{id}/access",
		Summary:     "Renew a one-time access",
		Description: "Replaces the access of an active user who has not chosen a password yet. It cannot reset an existing password (409).",
		Tags:        []string{"Users"},
		Security:    managers,
	}, func(ctx context.Context, input *userIDInput) (*UserSavedOutput, error) {
		return userSavedOutput(users.RenewAccess(ctx, db, input.ID))
	})
}

func userToBody(u users.User) UserBody {
	return UserBody{
		ID: u.ID, FullName: u.FullName, Role: u.Role, IsActive: u.IsActive,
		Email: u.Email, HasPIN: u.HasPin, AwaitingPassword: u.AwaitingPassword,
		PolicyAccepted: u.PolicyAccepted,
	}
}

func userSavedOutput(saved users.Saved, err error) (*UserSavedOutput, error) {
	if err != nil {
		return nil, mapUserError(err)
	}
	out := &UserSavedOutput{}
	out.Body.User = userToBody(saved.User)
	if saved.Access != nil {
		out.Body.Access = &UserAccessBody{Token: saved.Access.Token, ExpiresAt: saved.Access.ExpiresAt}
	}
	return out, nil
}

func mapUserError(err error) error {
	var valErr *users.ValidationError
	switch {
	case errors.As(err, &valErr):
		return huma.Error422UnprocessableEntity("Invalid user.", &huma.ErrorDetail{
			Location: "body." + valErr.Field, Message: valErr.Message,
		})
	case errors.Is(err, users.ErrNotFound):
		return huma.Error404NotFound("User not found.")
	case errors.Is(err, users.ErrNotAllowed):
		return huma.Error403Forbidden("Insufficient permissions.")
	case errors.Is(err, users.ErrOwnerOnly):
		return huma.Error403Forbidden("Only an owner can manage owners.")
	case errors.Is(err, users.ErrLastOwner):
		return huma.Error409Conflict("The business needs an active owner with a password.")
	case errors.Is(err, users.ErrAdminLimit):
		return huma.Error409Conflict("The limit of active users who are not cashiers was reached.")
	case errors.Is(err, auth.ErrEmailTaken):
		return huma.Error409Conflict("Email already in use.", &huma.ErrorDetail{
			Location: "body.email", Message: "is already in use",
		})
	case errors.Is(err, auth.ErrNoPendingPasswordSetup):
		return huma.Error409Conflict("The user is inactive or already has a password.")
	case errors.Is(err, users.ErrNoPrincipal):
		return huma.Error401Unauthorized("Authentication required.")
	default:
		return huma.Error500InternalServerError("Could not process the user.")
	}
}
