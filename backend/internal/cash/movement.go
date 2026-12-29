package cash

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

const (
	// MaxMovementCents catches mistyped amounts: a movement cannot be edited.
	MaxMovementCents = MaxOpeningCashCents

	maxReasonLength = 200

	movementCashIn  = "cash_in"
	movementCashOut = "cash_out"
)

var (
	// ErrSessionNotFound is returned when the session does not exist in the
	// tenant.
	ErrSessionNotFound = errors.New("cash: session not found")
	// ErrSessionClosed is returned when moving cash in a closed session.
	ErrSessionClosed = errors.New("cash: session is closed")
	// ErrDuplicateMovement is returned when a movement with the same ID exists,
	// such as when the client repeats a request that did succeed.
	ErrDuplicateMovement = errors.New("cash: movement already exists")
	// ErrApprovalRequired is returned when a cashier withdraws cash without a
	// supervisor's PIN.
	ErrApprovalRequired = errors.New("cash: a supervisor must approve the withdrawal")
)

// Movement is cash that went in or out of a session.
type Movement = store.CashMovement

// Withdrawal is cash to take out of an open session.
type Withdrawal struct {
	// ID is chosen by the client, so a repeated request is not recorded twice.
	ID          uuid.UUID
	AmountCents int64
	Reason      string
	// Approval is required from a cashier. Owners and admins withdraw on their
	// own, so it is ignored for them.
	Approval *SupervisorPIN
}

// SupervisorPIN is what an owner or admin enters to approve an operation.
type SupervisorPIN struct {
	UserID uuid.UUID
	PIN    string
}

// Deposit is cash to put in an open session.
type Deposit struct {
	// ID is chosen by the client, so a repeated request is not recorded twice.
	ID          uuid.UUID
	AmountCents int64
	Reason      string
}

func (d *Deposit) normalize() error {
	if d.ID == uuid.Nil {
		return &ValidationError{Field: "id", Message: "must not be the nil UUID"}
	}
	if d.AmountCents < 1 || d.AmountCents > MaxMovementCents {
		return &ValidationError{
			Field: "amount_cents", Message: fmt.Sprintf("must be between 1 and %d", int64(MaxMovementCents)),
		}
	}
	d.Reason = strings.TrimSpace(d.Reason)
	return checkText("reason", d.Reason, maxReasonLength)
}

// PutIn adds cash to an open session of the principal's tenant.
func PutIn(ctx context.Context, db database.Beginner, sessionID uuid.UUID, in Deposit) (Movement, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return Movement{}, ErrNoPrincipal
	}
	if err := in.normalize(); err != nil {
		return Movement{}, err
	}
	return recordMovement(ctx, db, principal, sessionID, movementCashIn, in, nil)
}

// Withdraw takes cash out of an open session of the principal's tenant. It
// returns auth.ErrInvalidPIN or auth.ErrPINLocked when the approval fails. It
// does not compare the amount with the cash in the drawer, because telling a
// cashier that it is too much would reveal the expected cash.
func Withdraw(ctx context.Context, db database.Beginner, sessionID uuid.UUID, in Withdrawal) (Movement, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return Movement{}, ErrNoPrincipal
	}
	// Before the PIN, so invalid input never counts as an attempt.
	movement := Deposit{ID: in.ID, AmountCents: in.AmountCents, Reason: in.Reason}
	if err := movement.normalize(); err != nil {
		return Movement{}, err
	}

	var approval *auth.Approval
	if !auth.HasRole(principal.Role, auth.RoleOwner, auth.RoleAdmin) {
		if in.Approval == nil {
			return Movement{}, ErrApprovalRequired
		}
		approved, err := auth.ApproveByPIN(ctx, db, principal.TenantID, in.Approval.UserID, in.Approval.PIN)
		if err != nil {
			return Movement{}, err
		}
		approval = &approved
	}
	return recordMovement(ctx, db, principal, sessionID, movementCashOut, movement, approval)
}

// recordMovement saves in, already normalized, in an open session.
func recordMovement(ctx context.Context, db database.Beginner, principal auth.Principal, sessionID uuid.UUID,
	movementType string, in Deposit, approval *auth.Approval,
) (Movement, error) {
	var movement Movement
	err := database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		session, err := q.LockCashSessionForMovement(ctx, store.LockCashSessionForMovementParams{TenantID: principal.TenantID, ID: sessionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSessionNotFound
		}
		if err != nil {
			return fmt.Errorf("cash: lock session: %w", err)
		}
		// Before the closing check, so repeating a request that did succeed says
		// so even after the session closed.
		exists, err := q.CashMovementExists(ctx, store.CashMovementExistsParams{TenantID: principal.TenantID, ID: in.ID})
		if err != nil {
			return fmt.Errorf("cash: find movement: %w", err)
		}
		if exists {
			return ErrDuplicateMovement
		}
		if session.ClosedAt != nil {
			return ErrSessionClosed
		}

		var authorizedBy *uuid.UUID
		if approval != nil {
			supervisorID, err := approval.Confirm(ctx, tx)
			if err != nil {
				return err
			}
			authorizedBy = &supervisorID
		}
		movement, err = q.CreateCashMovement(ctx, store.CreateCashMovementParams{
			TenantID:     principal.TenantID,
			ID:           in.ID,
			SessionID:    sessionID,
			MovementType: movementType,
			AmountCents:  in.AmountCents,
			Reason:       in.Reason,
			CreatedBy:    principal.UserID,
			AuthorizedBy: authorizedBy,
		})
		if err != nil {
			return mapWriteError("create movement", err)
		}
		return nil
	})
	if err != nil {
		return Movement{}, err
	}
	return movement, nil
}
