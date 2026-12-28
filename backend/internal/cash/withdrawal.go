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
	// MaxWithdrawalCents catches mistyped amounts: a movement cannot be edited.
	MaxWithdrawalCents = MaxOpeningCashCents

	maxReasonLength = 200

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

func (w *Withdrawal) normalize() error {
	if w.ID == uuid.Nil {
		return &ValidationError{Field: "id", Message: "must not be the nil UUID"}
	}
	if w.AmountCents < 1 || w.AmountCents > MaxWithdrawalCents {
		return &ValidationError{
			Field: "amount_cents", Message: fmt.Sprintf("must be between 1 and %d", int64(MaxWithdrawalCents)),
		}
	}
	w.Reason = strings.TrimSpace(w.Reason)
	return checkText("reason", w.Reason, maxReasonLength)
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
	if err := in.normalize(); err != nil {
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
			MovementType: movementCashOut,
			AmountCents:  in.AmountCents,
			Reason:       in.Reason,
			CreatedBy:    principal.UserID,
			AuthorizedBy: authorizedBy,
		})
		if err != nil {
			return mapWriteError("create withdrawal", err)
		}
		return nil
	})
	if err != nil {
		return Movement{}, err
	}
	return movement, nil
}
