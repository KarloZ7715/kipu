// Package signup creates new businesses and chooses their optional modules. The
// operator command uses it today, and public registration will reuse it.
package signup

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const mainLocationName = "Sede principal"

// ValidationError reports an owner field that breaks a rule. Fiscal fields
// report a fiscal.ValidationError.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "signup: " + e.Field + ": " + e.Message }

// Input is the data needed to open a business.
type Input struct {
	Fiscal     fiscal.FirstProfile
	OwnerName  string
	OwnerEmail string
}

func (in *Input) normalize() error {
	var err error
	if in.OwnerName, err = auth.NormalizeFullName(in.OwnerName); err != nil {
		return &ValidationError{Field: "owner_name", Message: err.Error()}
	}
	if in.OwnerEmail, err = auth.NormalizeEmail(in.OwnerEmail); err != nil {
		return &ValidationError{Field: "owner_email", Message: err.Error()}
	}
	return nil
}

// Business is a new business with the access its owner uses to set a password.
type Business struct {
	TenantID uuid.UUID
	OwnerID  uuid.UUID
	Setup    auth.PasswordSetup
}

// CreateBusiness creates a business with its first fiscal profile, main
// location, first cash register, and owner. Either everything is created or
// nothing is, such as when the email is taken (auth.ErrEmailTaken).
func CreateBusiness(ctx context.Context, db database.Beginner, in Input) (Business, error) {
	return createBusiness(ctx, db, uuid.New(), in)
}

func createBusiness(ctx context.Context, db database.Beginner, tenantID uuid.UUID, in Input) (Business, error) {
	if err := in.normalize(); err != nil {
		return Business{}, err
	}

	business := Business{TenantID: tenantID}
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, tenantID); err != nil {
			return fmt.Errorf("signup: create tenant: %w", err)
		}
		if err := fiscal.CreateFirstProfile(ctx, tx, tenantID, in.Fiscal); err != nil {
			return err
		}
		location, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: tenantID, Name: mainLocationName})
		if err != nil {
			return fmt.Errorf("signup: create location: %w", err)
		}
		if _, err := cash.CreateFirstRegister(ctx, tx, tenantID, location.ID); err != nil {
			return err
		}
		business.OwnerID, err = auth.CreateUser(ctx, tx, tenantID, in.OwnerName, auth.RoleOwner)
		if err != nil {
			return err
		}
		business.Setup, err = auth.GrantPasswordAccess(ctx, tx, tenantID, business.OwnerID, in.OwnerEmail)
		return err
	})
	if err != nil {
		return Business{}, err
	}
	return business, nil
}

var (
	// ErrBusinessNotFound is returned for an unknown tenant.
	ErrBusinessNotFound = errors.New("signup: business not found")
	// ErrUnknownModule is returned for a module that Kipu does not have.
	ErrUnknownModule = errors.New("signup: unknown module")
)

// SetModule turns an optional module of a business on or off, and returns the
// ones left on. Turning off inventory.ModuleLots only keeps more products from
// being tracked by lot; the ones that already are stay that way.
func SetModule(ctx context.Context, db database.Beginner, tenantID uuid.UUID, module string, enabled bool) ([]string, error) {
	if module != inventory.ModuleLots {
		return nil, fmt.Errorf("%w %q; use %s", ErrUnknownModule, module, inventory.ModuleLots)
	}
	var modules []string
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		modules, err = store.New(tx).SetTenantModule(ctx, store.SetTenantModuleParams{
			TenantID: tenantID, Module: module, Enabled: enabled,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBusinessNotFound
		}
		if err != nil {
			return fmt.Errorf("signup: set module: %w", err)
		}
		return nil
	})
	return modules, err
}
