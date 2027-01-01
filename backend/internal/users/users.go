// Package users manages the people of a business and how they enter: owners,
// admins, and warehouse staff with email and password, cashiers with a PIN.
package users

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

var (
	// ErrNoPrincipal is returned when the context has no authenticated user.
	ErrNoPrincipal = errors.New("users: no authenticated user in context")
	// ErrNotAllowed is returned when the principal does not manage users, or no
	// longer does.
	ErrNotAllowed = errors.New("users: not allowed to manage users")
	// ErrNotFound is returned when the user does not exist in the tenant.
	ErrNotFound = errors.New("users: user not found")
	// ErrOwnerOnly is returned when someone else creates or changes an owner.
	ErrOwnerOnly = errors.New("users: only an owner can manage owners")
	// ErrLastOwner is returned when a change would leave no owner who can enter.
	// One who has not set a password yet does not count.
	ErrLastOwner = errors.New("users: the business needs an active owner with a password")
	// ErrAdminLimit is returned when a change would add an active user who is
	// not a cashier over the limit of the business.
	ErrAdminLimit = errors.New("users: limit of active users who are not cashiers reached")
)

// ValidationError reports an input field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "users: " + e.Field + ": " + e.Message }

// User is a person of the business. It never carries hashes.
type User = store.ListUsersRow

// Team is everyone in the business with the limit that applies to it.
type Team struct {
	Users []User
	// AdminLimit is how many active users who are not cashiers are allowed, or
	// nil without a limit. AdminCount can exceed it after it is lowered.
	AdminLimit *int32
	AdminCount int64
}

// Input holds the data of a new user. Email and PIN are only sent to give
// access: see checkAccess.
type Input struct {
	FullName string
	Role     string
	Email    *string
	PIN      *string
}

// Change holds what to change of a user; nil fields stay as they are, so it
// never undoes a change that the caller has not seen.
type Change struct {
	FullName *string
	Role     *string
	IsActive *bool
	Email    *string
	PIN      *string
}

// target is how a user must end up after a change.
type target struct {
	Input
	IsActive bool
}

// apply returns u with the changes of c.
func (c Change) apply(u User) target {
	to := target{
		Input:    Input{FullName: u.FullName, Role: u.Role, Email: c.Email, PIN: c.PIN},
		IsActive: u.IsActive,
	}
	if c.FullName != nil {
		to.FullName = *c.FullName
	}
	if c.Role != nil {
		to.Role = *c.Role
	}
	if c.IsActive != nil {
		to.IsActive = *c.IsActive
	}
	return to
}

func (in *Input) normalize() error {
	var err error
	if in.FullName, err = auth.NormalizeFullName(in.FullName); err != nil {
		return &ValidationError{Field: "full_name", Message: err.Error()}
	}
	if !auth.IsValidRole(in.Role) {
		return &ValidationError{Field: "role", Message: "is not a known role"}
	}
	if in.Email != nil {
		email, err := auth.NormalizeEmail(*in.Email)
		if err != nil {
			return &ValidationError{Field: "email", Message: err.Error()}
		}
		in.Email = &email
	}
	return nil
}

// checkAccess requires the access the role needs and rejects the other one.
// before is the zero User when creating.
func (in *Input) checkAccess(before User) error {
	if in.Role == auth.RoleCashier {
		if in.Email != nil {
			return &ValidationError{Field: "email", Message: "a cashier enters with a PIN"}
		}
		if in.PIN == nil && before.Role != auth.RoleCashier {
			return &ValidationError{Field: "pin", Message: "is required for a cashier"}
		}
		return nil
	}

	if in.PIN != nil {
		return &ValidationError{Field: "pin", Message: "only a cashier can be given a PIN"}
	}
	if in.Email == nil && before.Email == nil {
		return &ValidationError{Field: "email", Message: "is required for this role"}
	}
	if in.Email != nil && before.Email != nil && !strings.EqualFold(*in.Email, *before.Email) {
		return &ValidationError{Field: "email", Message: "cannot be changed"}
	}
	return nil
}

// Saved is a user after a change. Access is set when the user has to choose a
// password; it cannot be read again.
type Saved struct {
	User   User
	Access *auth.PasswordSetup
}

// List returns the users of tenantID, active ones first.
func List(ctx context.Context, db database.Beginner, tenantID uuid.UUID) (Team, error) {
	var team Team
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if team.Users, err = q.ListUsers(ctx, store.ListUsersParams{
			TenantID: tenantID, PolicyVersion: auth.CurrentUserPolicyVersion,
		}); err != nil {
			return fmt.Errorf("users: list: %w", err)
		}
		tenant, err := q.GetTenant(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("users: get tenant: %w", err)
		}
		team.AdminLimit = tenant.AdminUserLimit
		for _, u := range team.Users {
			if usesLimit(u.Role, u.IsActive) {
				team.AdminCount++
			}
		}
		return nil
	})
	return team, err
}

func usesLimit(role string, isActive bool) bool {
	return isActive && role != auth.RoleCashier
}

// Create adds an active user to the principal's business.
func Create(ctx context.Context, db database.Beginner, in Input) (Saved, error) {
	return save(ctx, db, nil, func(User) target { return target{Input: in, IsActive: true} })
}

// Update changes the name or role of a user, or deactivates or reactivates
// them. Users are never deleted, because sales and movements refer to them. A
// deactivated user loses every open session.
func Update(ctx context.Context, db database.Beginner, id uuid.UUID, change Change) (Saved, error) {
	return save(ctx, db, &id, change.apply)
}

// save creates a user, or changes the one with id, to end up as to returns.
func save(ctx context.Context, db database.Beginner, id *uuid.UUID, to func(before User) target) (Saved, error) {
	var saved Saved
	err := asPrincipal(ctx, db, func(tx pgx.Tx, principal auth.Principal) error {
		q := store.New(tx)
		var before User
		var err error
		if id != nil {
			if before, err = load(ctx, q, principal.TenantID, *id); err != nil {
				return err
			}
		}
		in := to(before)
		if err := in.normalize(); err != nil {
			return err
		}
		if principal.Role != auth.RoleOwner && (before.Role == auth.RoleOwner || in.Role == auth.RoleOwner) {
			return ErrOwnerOnly
		}
		if err := in.checkAccess(before); err != nil {
			return err
		}
		if err := checkCounts(ctx, q, principal.TenantID, before, in); err != nil {
			return err
		}

		userID := before.ID
		if id == nil {
			if userID, err = auth.CreateUser(ctx, tx, principal.TenantID, in.FullName, in.Role); err != nil {
				return err
			}
		} else if err := q.UpdateUser(ctx, store.UpdateUserParams{
			TenantID: principal.TenantID, ID: userID, FullName: in.FullName, Role: in.Role, IsActive: in.IsActive,
			// A terminal left open with a PIN must not gain a promoted cashier's
			// permissions.
			EndSessions: before.IsActive && !in.IsActive || before.Role == auth.RoleCashier && in.Role != auth.RoleCashier,
		}); err != nil {
			return fmt.Errorf("users: update: %w", err)
		}

		if saved.Access, err = giveAccess(ctx, tx, principal.TenantID, userID, before, in.Input); err != nil {
			return err
		}
		saved.User, err = load(ctx, q, principal.TenantID, userID)
		return err
	})
	if err != nil {
		return Saved{}, err
	}
	return saved, nil
}

// giveAccess applies the access that checkAccess accepted.
func giveAccess(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, before User, in Input) (*auth.PasswordSetup, error) {
	if in.PIN != nil {
		err := auth.AssignPIN(ctx, tx, tenantID, userID, in.Role, *in.PIN)
		if errors.Is(err, auth.ErrInvalidPINFormat) {
			return nil, &ValidationError{Field: "pin", Message: "must be 4 to 6 digits"}
		}
		return nil, err
	}

	if in.Role != before.Role && (before.Role == auth.RoleCashier || in.Role == auth.RoleWarehouse) {
		// Whoever assigned a cashier's PIN knows it, so it must not follow a
		// promotion. Warehouse staff have no PIN.
		if err := store.New(tx).SetUserPIN(ctx, store.SetUserPINParams{TenantID: tenantID, ID: userID}); err != nil {
			return nil, fmt.Errorf("users: clear PIN: %w", err)
		}
	}
	if in.Email == nil || before.Email != nil {
		return nil, nil
	}
	setup, err := auth.GrantPasswordAccess(ctx, tx, tenantID, userID, *in.Email)
	if err != nil {
		return nil, err
	}
	return &setup, nil
}

// checkCounts needs LockTenant, so two simultaneous changes cannot both pass.
func checkCounts(ctx context.Context, q *store.Queries, tenantID uuid.UUID, before User, in target) error {
	counts, err := q.CountActiveUsers(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("users: count active: %w", err)
	}

	countedAsOwner := before.Role == auth.RoleOwner && before.IsActive && !before.AwaitingPassword
	staysOwner := in.Role == auth.RoleOwner && in.IsActive
	if countedAsOwner && !staysOwner && counts.Owners <= 1 {
		return ErrLastOwner
	}

	if !usesLimit(in.Role, in.IsActive) || usesLimit(before.Role, before.IsActive) {
		return nil
	}
	tenant, err := q.GetTenant(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("users: get tenant: %w", err)
	}
	if tenant.AdminUserLimit != nil && counts.AdminUsers >= int64(*tenant.AdminUserLimit) {
		return ErrAdminLimit
	}
	return nil
}

// RenewAccess returns a new one-time access for a user who has not set a
// password yet. It never resets an existing password.
func RenewAccess(ctx context.Context, db database.Beginner, id uuid.UUID) (Saved, error) {
	var saved Saved
	err := asPrincipal(ctx, db, func(tx pgx.Tx, principal auth.Principal) error {
		user, err := load(ctx, store.New(tx), principal.TenantID, id)
		if err != nil {
			return err
		}
		if user.Role == auth.RoleOwner && principal.Role != auth.RoleOwner {
			return ErrOwnerOnly
		}
		setup, err := auth.RenewUserPasswordSetup(ctx, tx, principal.TenantID, id)
		if err != nil {
			return err
		}
		saved = Saved{User: user, Access: &setup}
		return nil
	})
	return saved, err
}

// asPrincipal runs fn while nobody else can change the users of the business. It
// reloads the principal after waiting for the lock, because the change it waited
// for may have deactivated or demoted them.
func asPrincipal(ctx context.Context, db database.Beginner, fn func(tx pgx.Tx, principal auth.Principal) error) error {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return ErrNoPrincipal
	}
	return database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		if _, err := store.New(tx).LockTenant(ctx, principal.TenantID); err != nil {
			return fmt.Errorf("users: lock tenant: %w", err)
		}
		current, err := auth.Load(ctx, tx, principal.TenantID, principal.UserID, uuid.Nil)
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return ErrNotAllowed
		}
		if err != nil {
			return fmt.Errorf("users: reload principal: %w", err)
		}
		if !auth.HasRole(current.Role, auth.RoleOwner, auth.RoleAdmin) {
			return ErrNotAllowed
		}
		return fn(tx, current)
	})
}

func load(ctx context.Context, q *store.Queries, tenantID, id uuid.UUID) (User, error) {
	rows, err := q.ListUsers(ctx, store.ListUsersParams{
		TenantID: tenantID, UserID: &id, PolicyVersion: auth.CurrentUserPolicyVersion,
	})
	if err != nil {
		return User{}, fmt.Errorf("users: load: %w", err)
	}
	if len(rows) == 0 {
		return User{}, ErrNotFound
	}
	return rows[0], nil
}
