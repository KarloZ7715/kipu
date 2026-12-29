// Package cash manages cash registers, their sessions, and the cash that goes in
// and out of them by hand.
package cash

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// MaxOpeningCashCents is $1,000,000,000 COP. An opening cannot be edited,
	// so the limit catches mistyped amounts.
	MaxOpeningCashCents = 100_000_000_000

	maxNameLength = 60

	pgUniqueViolation      = "23505"
	constraintRegisterCode = "cash_registers_code_key"
	constraintOneOpen      = "cash_register_sessions_one_open_key"
	constraintMovementPK   = "cash_movements_pkey"
	constraintMovementID   = "cash_movements_tenant_id_id_key"
	firstRegisterCode      = "CAJA-1"
	firstRegisterName      = "Caja 1"
)

var (
	// ErrNoPrincipal is returned when the context has no authenticated user.
	ErrNoPrincipal = errors.New("cash: no authenticated user in context")
	// ErrNotFound is returned when the register does not exist in the tenant.
	ErrNotFound = errors.New("cash: register not found")
	// ErrDuplicateCode is returned when another register has the same code.
	ErrDuplicateCode = errors.New("cash: register code already exists")
	// ErrSessionOpen is returned when the register already has an open session,
	// both when opening another one and when deactivating the register.
	ErrSessionOpen = errors.New("cash: register has an open session")
	// ErrRegisterInactive is returned when opening a session on a deactivated
	// register.
	ErrRegisterInactive = errors.New("cash: register is inactive")
)

var registerCode = regexp.MustCompile(`^[A-Z0-9-]{1,10}$`)

// ValidationError reports an input field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "cash: " + e.Field + ": " + e.Message }

// Register is a cash register with its open session, if any. It never carries
// the expected cash.
type Register = store.ListCashRegistersRow

// RegisterInput holds the editable fields of a register.
type RegisterInput struct {
	Code     string
	Name     string
	IsActive bool
}

func (in *RegisterInput) normalize() error {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if !registerCode.MatchString(in.Code) {
		return &ValidationError{Field: "code", Message: "must have 1 to 10 letters, digits, or hyphens"}
	}
	in.Name = strings.TrimSpace(in.Name)
	return checkText("name", in.Name, maxNameLength)
}

// checkText checks a trimmed text of field.
func checkText(field, text string, maxLength int) error {
	switch {
	case text == "":
		return &ValidationError{Field: field, Message: "must not be blank"}
	case utf8.RuneCountInString(text) > maxLength:
		return &ValidationError{Field: field, Message: fmt.Sprintf("must have at most %d characters", maxLength)}
	case !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl):
		return &ValidationError{Field: field, Message: "must not contain control characters"}
	}
	return nil
}

// ListRegisters returns the registers of tenantID ordered by code.
func ListRegisters(ctx context.Context, db database.Beginner, tenantID uuid.UUID) ([]Register, error) {
	var registers []Register
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		registers, err = store.New(tx).ListCashRegisters(ctx, store.ListCashRegistersParams{TenantID: tenantID})
		if err != nil {
			return fmt.Errorf("cash: list registers: %w", err)
		}
		return nil
	})
	return registers, err
}

// CreateRegister adds an active register. A nil locationID means the tenant's
// only location.
func CreateRegister(ctx context.Context, db database.Beginner, tenantID uuid.UUID, locationID *uuid.UUID, code, name string) (Register, error) {
	in := RegisterInput{Code: code, Name: name}
	if err := in.normalize(); err != nil {
		return Register{}, err
	}

	var register Register
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		location, err := resolveLocation(ctx, q, tenantID, locationID)
		if err != nil {
			return err
		}
		created, err := q.CreateCashRegister(ctx, store.CreateCashRegisterParams{
			TenantID: tenantID, LocationID: location, Code: in.Code, Name: in.Name,
		})
		if err != nil {
			return mapWriteError("create register", err)
		}
		register, err = loadRegister(ctx, q, tenantID, created.ID)
		return err
	})
	return register, err
}

// CreateFirstRegister adds the register every new business starts with. It
// runs in the signup transaction, which must be scoped to tenantID.
func CreateFirstRegister(ctx context.Context, tx pgx.Tx, tenantID, locationID uuid.UUID) (store.CashRegister, error) {
	register, err := store.New(tx).CreateCashRegister(ctx, store.CreateCashRegisterParams{
		TenantID: tenantID, LocationID: locationID, Code: firstRegisterCode, Name: firstRegisterName,
	})
	if err != nil {
		return store.CashRegister{}, mapWriteError("create first register", err)
	}
	return register, nil
}

// UpdateRegister renames, deactivates, or reactivates a register. A register
// with an open session cannot be deactivated.
func UpdateRegister(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID, in RegisterInput) (Register, error) {
	if err := in.normalize(); err != nil {
		return Register{}, err
	}

	var register Register
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := lockRegister(ctx, q, tenantID, id); err != nil {
			return err
		}
		if !in.IsActive {
			_, err := q.GetOpenCashSession(ctx, store.GetOpenCashSessionParams{TenantID: tenantID, RegisterID: id})
			if err == nil {
				return ErrSessionOpen
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("cash: get open session: %w", err)
			}
		}
		if err := q.UpdateCashRegister(ctx, store.UpdateCashRegisterParams{
			TenantID: tenantID, ID: id, Code: in.Code, Name: in.Name, IsActive: in.IsActive,
		}); err != nil {
			return mapWriteError("update register", err)
		}
		var err error
		register, err = loadRegister(ctx, q, tenantID, id)
		return err
	})
	return register, err
}

// OpenSession starts a session on an active register of the principal's tenant.
func OpenSession(ctx context.Context, db database.Beginner, registerID uuid.UUID, openingCashCents int64) (Register, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return Register{}, ErrNoPrincipal
	}
	if openingCashCents < 0 || openingCashCents > MaxOpeningCashCents {
		return Register{}, &ValidationError{
			Field: "opening_cash_cents", Message: fmt.Sprintf("must be between 0 and %d", int64(MaxOpeningCashCents)),
		}
	}

	var register Register
	err := database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		locked, err := lockRegister(ctx, q, principal.TenantID, registerID)
		if err != nil {
			return err
		}
		if !locked.IsActive {
			return ErrRegisterInactive
		}
		// The partial unique index rejects a second open session.
		if _, err := q.CreateCashSession(ctx, store.CreateCashSessionParams{
			TenantID:         principal.TenantID,
			RegisterID:       registerID,
			OpeningCashCents: openingCashCents,
			OpenedBy:         principal.UserID,
		}); err != nil {
			return mapWriteError("open session", err)
		}
		register, err = loadRegister(ctx, q, principal.TenantID, registerID)
		return err
	})
	return register, err
}

func lockRegister(ctx context.Context, q *store.Queries, tenantID, id uuid.UUID) (store.CashRegister, error) {
	register, err := q.LockCashRegister(ctx, store.LockCashRegisterParams{TenantID: tenantID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.CashRegister{}, ErrNotFound
	}
	if err != nil {
		return store.CashRegister{}, fmt.Errorf("cash: lock register: %w", err)
	}
	return register, nil
}

func loadRegister(ctx context.Context, q *store.Queries, tenantID, id uuid.UUID) (Register, error) {
	rows, err := q.ListCashRegisters(ctx, store.ListCashRegistersParams{TenantID: tenantID, RegisterID: &id})
	if err != nil {
		return Register{}, fmt.Errorf("cash: load register: %w", err)
	}
	if len(rows) == 0 {
		return Register{}, ErrNotFound
	}
	return rows[0], nil
}

func resolveLocation(ctx context.Context, q *store.Queries, tenantID uuid.UUID, explicit *uuid.UUID) (uuid.UUID, error) {
	if explicit != nil {
		location, err := q.GetLocation(ctx, store.GetLocationParams{TenantID: tenantID, ID: *explicit})
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, &ValidationError{Field: "location_id", Message: "location not found"}
		}
		if err != nil {
			return uuid.Nil, fmt.Errorf("cash: get location: %w", err)
		}
		return location.ID, nil
	}

	locations, err := q.ListLocations(ctx, tenantID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("cash: list locations: %w", err)
	}
	if len(locations) != 1 {
		return uuid.Nil, &ValidationError{Field: "location_id", Message: "is required unless the business has exactly one location"}
	}
	return locations[0].ID, nil
}

func mapWriteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		switch pgErr.ConstraintName {
		case constraintRegisterCode:
			return ErrDuplicateCode
		case constraintOneOpen:
			return ErrSessionOpen
		case constraintMovementPK, constraintMovementID:
			return ErrDuplicateMovement
		}
	}
	return fmt.Errorf("cash: %s: %w", op, err)
}
