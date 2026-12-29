package cash

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

type (
	// SalesTotals adds up the sales of a session.
	SalesTotals = store.SumSessionSalesRow
	// DigitalPayment is a payment to check against the bank or the wallet.
	DigitalPayment = store.ListSessionDigitalPaymentsRow
	// SessionMovement is a cash movement with the names of who made it.
	SessionMovement = store.ListSessionMovementsRow
)

// SessionInfo is what anyone who works on a register may read of a session.
type SessionInfo struct {
	ID           uuid.UUID
	RegisterID   uuid.UUID
	RegisterCode string
	RegisterName string
	OpenedAt     time.Time
	OpenedByName string
	// Nil while the session is open.
	ClosedAt         *time.Time
	ClosedByName     *string
	CountedCashCents *int64
}

// Session is a session with its result. Never return it to a cashier.
type Session struct {
	SessionInfo
	OpeningCashCents int64
	// Nil while the session is open.
	ExpectedCashCents *int64
	DiscrepancyCents  *int64
}

// CashTotals explains the expected cash of a session:
// opening + sales + in - out - refunds. For a closed
// session, ExpectedCents is the amount stored at closing.
type CashTotals struct {
	OpeningCents  int64
	SalesCents    int64
	InCents       int64
	OutCents      int64
	RefundCents   int64
	ExpectedCents int64
}

// Report is everything about a session, also while it is open. Never return it
// to a cashier.
type Report struct {
	Session  Session
	Cash     CashTotals
	Sales    SalesTotals
	Payments []PaymentTotal
	// Refunds are given back in this session, also for sales of others.
	Refunds         []PaymentTotal
	DigitalPayments []DigitalPayment
	Movements       []SessionMovement
	Notes           []Note
}

// SessionPage is a page of sessions, newest first.
type SessionPage struct {
	Items []Session
	Total int64
}

func sessionFromRow(r store.ListCashSessionsRow) Session {
	return Session{
		SessionInfo: SessionInfo{
			ID:               r.ID,
			RegisterID:       r.RegisterID,
			RegisterCode:     r.RegisterCode,
			RegisterName:     r.RegisterName,
			OpenedAt:         r.OpenedAt,
			OpenedByName:     r.OpenedByName,
			ClosedAt:         r.ClosedAt,
			ClosedByName:     r.ClosedByName,
			CountedCashCents: r.CountedCashCents,
		},
		OpeningCashCents:  r.OpeningCashCents,
		ExpectedCashCents: r.ExpectedCashCents,
		DiscrepancyCents:  r.DiscrepancyCents,
	}
}

func loadSession(ctx context.Context, q *store.Queries, tenantID, id uuid.UUID) (Session, error) {
	rows, err := q.ListCashSessions(ctx, store.ListCashSessionsParams{TenantID: tenantID, SessionID: &id, RowLimit: 1})
	if err != nil {
		return Session{}, fmt.Errorf("cash: load session: %w", err)
	}
	if len(rows) == 0 {
		return Session{}, ErrSessionNotFound
	}
	return sessionFromRow(rows[0]), nil
}

func sumCash(ctx context.Context, q *store.Queries, tenantID, sessionID uuid.UUID, openingCents int64) (CashTotals, error) {
	sums, err := q.SumSessionCash(ctx, store.SumSessionCashParams{TenantID: tenantID, SessionID: sessionID})
	if err != nil {
		return CashTotals{}, fmt.Errorf("cash: sum session cash: %w", err)
	}
	return CashTotals{
		OpeningCents:  openingCents,
		SalesCents:    sums.SalesCents,
		InCents:       sums.InCents,
		OutCents:      sums.OutCents,
		RefundCents:   sums.RefundCents,
		ExpectedCents: openingCents + sums.SalesCents + sums.InCents - sums.OutCents - sums.RefundCents,
	}, nil
}

func sumRefunds(ctx context.Context, q *store.Queries, tenantID, sessionID uuid.UUID) ([]PaymentTotal, error) {
	rows, err := q.ListSessionRefundTotals(ctx, store.ListSessionRefundTotalsParams{TenantID: tenantID, SessionID: sessionID})
	if err != nil {
		return nil, fmt.Errorf("cash: sum refunds: %w", err)
	}
	totals := make([]PaymentTotal, len(rows))
	for i, r := range rows {
		totals[i] = PaymentTotal(r)
	}
	return totals, nil
}

// ListSessions returns the sessions of tenantID, or only those of registerID
// when it is not nil.
func ListSessions(ctx context.Context, db database.Beginner, tenantID uuid.UUID, registerID *uuid.UUID, limit, offset int32) (SessionPage, error) {
	page := SessionPage{Items: []Session{}}
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if page.Total, err = q.CountCashSessions(ctx, store.CountCashSessionsParams{TenantID: tenantID, RegisterID: registerID}); err != nil {
			return fmt.Errorf("cash: count sessions: %w", err)
		}
		rows, err := q.ListCashSessions(ctx, store.ListCashSessionsParams{
			TenantID: tenantID, RegisterID: registerID, RowLimit: limit, RowOffset: offset,
		})
		if err != nil {
			return fmt.Errorf("cash: list sessions: %w", err)
		}
		for _, r := range rows {
			page.Items = append(page.Items, sessionFromRow(r))
		}
		return nil
	})
	return page, err
}

// GetReport returns the report of a session of tenantID. While the session is
// open, sales made during the call may be in only some of its totals.
func GetReport(ctx context.Context, db database.Beginner, tenantID, sessionID uuid.UUID) (Report, error) {
	var report Report
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if report.Session, err = loadSession(ctx, q, tenantID, sessionID); err != nil {
			return err
		}
		if report.Cash, err = sumCash(ctx, q, tenantID, sessionID, report.Session.OpeningCashCents); err != nil {
			return err
		}
		// A closed session keeps its result, even if the way of adding it up changes.
		if stored := report.Session.ExpectedCashCents; stored != nil {
			report.Cash.ExpectedCents = *stored
		}
		if report.Sales, err = q.SumSessionSales(ctx, store.SumSessionSalesParams{TenantID: tenantID, SessionID: sessionID}); err != nil {
			return fmt.Errorf("cash: sum sales: %w", err)
		}
		if report.Payments, err = q.ListSessionPaymentTotals(ctx, store.ListSessionPaymentTotalsParams{TenantID: tenantID, SessionID: sessionID}); err != nil {
			return fmt.Errorf("cash: sum payments: %w", err)
		}
		if report.Refunds, err = sumRefunds(ctx, q, tenantID, sessionID); err != nil {
			return err
		}
		if report.DigitalPayments, err = q.ListSessionDigitalPayments(ctx, store.ListSessionDigitalPaymentsParams{TenantID: tenantID, SessionID: sessionID}); err != nil {
			return fmt.Errorf("cash: list digital payments: %w", err)
		}
		if report.Movements, err = q.ListSessionMovements(ctx, store.ListSessionMovementsParams{TenantID: tenantID, SessionID: sessionID}); err != nil {
			return fmt.Errorf("cash: list movements: %w", err)
		}
		if report.Notes, err = q.ListCashSessionNotes(ctx, store.ListCashSessionNotesParams{TenantID: tenantID, SessionID: sessionID}); err != nil {
			return fmt.Errorf("cash: list notes: %w", err)
		}
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	return report, nil
}
