package cash

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// MaxCountedCashCents catches mistyped amounts: a count cannot be edited.
	MaxCountedCashCents = MaxOpeningCashCents

	maxNoteLength = 500

	methodCash = "cash"
)

// ErrSessionNotClosed is returned when adding a note to an open session.
var ErrSessionNotClosed = errors.New("cash: session is still open")

type (
	// PaymentTotal is what a session received, or gave back, with one payment
	// method.
	PaymentTotal = store.ListSessionPaymentTotalsRow
	// Note explains something about a closed session.
	Note = store.ListCashSessionNotesRow
)

// Count is the cash counted at the end of a session.
type Count struct {
	CashCents int64
	// Note is optional.
	Note *string
}

// Closing is what anyone who closes a session may read. It has nothing that
// reveals the expected cash: neither it, nor the discrepancy, nor any total of
// sales or cash.
type Closing struct {
	Session SessionInfo
	// Payments and Refunds have every method except cash.
	Payments []PaymentTotal
	Refunds  []PaymentTotal
}

// Close ends an open session with the cash counted, without telling the caller
// how much was expected. The count is final: repeating the same request returns
// the same closing, and any other count fails with ErrSessionClosed. The note is
// saved only by the request that closes: a repeated one ignores its note, even a
// different one. Use AddNote to add another.
func Close(ctx context.Context, db database.Beginner, sessionID uuid.UUID, in Count) (Closing, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return Closing{}, ErrNoPrincipal
	}
	if in.CashCents < 0 || in.CashCents > MaxCountedCashCents {
		return Closing{}, &ValidationError{
			Field: "counted_cash_cents", Message: fmt.Sprintf("must be between 0 and %d", int64(MaxCountedCashCents)),
		}
	}
	if in.Note != nil {
		note := strings.TrimSpace(*in.Note)
		if err := checkText("note", note, maxNoteLength); err != nil {
			return Closing{}, err
		}
		in.Note = &note
	}

	var closing Closing
	err := database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Waits for sales and movements in progress, and makes later ones fail.
		session, err := q.LockCashSession(ctx, store.LockCashSessionParams{TenantID: principal.TenantID, ID: sessionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSessionNotFound
		}
		if err != nil {
			return fmt.Errorf("cash: lock session: %w", err)
		}

		if session.ClosedAt == nil {
			if err := closeLocked(ctx, q, principal, session, in); err != nil {
				return err
			}
		} else if *session.ClosedBy != principal.UserID || *session.CountedCashCents != in.CashCents {
			return ErrSessionClosed
		}
		closing, err = loadClosing(ctx, q, principal.TenantID, sessionID)
		return err
	})
	if err != nil {
		return Closing{}, err
	}
	return closing, nil
}

// closeLocked needs the session locked by an earlier statement, so the total
// never misses a concurrent sale or movement.
func closeLocked(ctx context.Context, q *store.Queries, principal auth.Principal, session store.CashRegisterSession, in Count) error {
	totals, err := sumCash(ctx, q, principal.TenantID, session.ID, session.OpeningCashCents)
	if err != nil {
		return err
	}
	if err := q.CloseCashSession(ctx, store.CloseCashSessionParams{
		TenantID:          principal.TenantID,
		ID:                session.ID,
		ExpectedCashCents: totals.ExpectedCents,
		CountedCashCents:  in.CashCents,
		ClosedBy:          principal.UserID,
	}); err != nil {
		return fmt.Errorf("cash: close session: %w", err)
	}
	if in.Note == nil {
		return nil
	}
	if _, err := q.CreateCashSessionNote(ctx, store.CreateCashSessionNoteParams{
		TenantID: principal.TenantID, SessionID: session.ID, Note: *in.Note, CreatedBy: principal.UserID,
	}); err != nil {
		return fmt.Errorf("cash: create closing note: %w", err)
	}
	return nil
}

func loadClosing(ctx context.Context, q *store.Queries, tenantID, sessionID uuid.UUID) (Closing, error) {
	session, err := loadSession(ctx, q, tenantID, sessionID)
	if err != nil {
		return Closing{}, err
	}
	totals, err := q.ListSessionPaymentTotals(ctx, store.ListSessionPaymentTotalsParams{TenantID: tenantID, SessionID: sessionID})
	if err != nil {
		return Closing{}, fmt.Errorf("cash: sum payments: %w", err)
	}
	refunds, err := sumRefunds(ctx, q, tenantID, sessionID)
	if err != nil {
		return Closing{}, err
	}
	isCash := func(t PaymentTotal) bool { return t.Method == methodCash }
	return Closing{
		Session:  session.SessionInfo,
		Payments: slices.DeleteFunc(totals, isCash),
		Refunds:  slices.DeleteFunc(refunds, isCash),
	}, nil
}

// AddNote explains a closed session, whose count can no longer change.
func AddNote(ctx context.Context, db database.Beginner, sessionID uuid.UUID, note string) (Note, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return Note{}, ErrNoPrincipal
	}
	note = strings.TrimSpace(note)
	if err := checkText("note", note, maxNoteLength); err != nil {
		return Note{}, err
	}

	var saved Note
	err := database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		session, err := loadSession(ctx, q, principal.TenantID, sessionID)
		if err != nil {
			return err
		}
		if session.ClosedAt == nil {
			return ErrSessionNotClosed
		}
		created, err := q.CreateCashSessionNote(ctx, store.CreateCashSessionNoteParams{
			TenantID: principal.TenantID, SessionID: sessionID, Note: note, CreatedBy: principal.UserID,
		})
		if err != nil {
			return fmt.Errorf("cash: create note: %w", err)
		}
		saved = Note{ID: created.ID, Note: created.Note, CreatedAt: created.CreatedAt, CreatedByName: principal.FullName}
		return nil
	})
	return saved, err
}
