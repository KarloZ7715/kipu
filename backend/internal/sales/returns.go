package sales

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	maxReturnReasonLen = 200
	maxReturnItems     = 400

	costExp int32 = 6
)

// ReturnKind tells a void from any other return.
type ReturnKind string

const (
	ReturnPartial ReturnKind = "return"
	// ReturnVoid undoes a whole sale that has no other returns.
	ReturnVoid ReturnKind = "void"
)

// ReturnDestination is where returned stock goes.
type ReturnDestination string

const (
	DestinationRestock ReturnDestination = "restock"
	// DestinationWriteoff is for stock that cannot be sold again.
	DestinationWriteoff ReturnDestination = "writeoff"
)

var (
	// ErrReturnApprovalRequired is returned when a cashier returns a sale
	// without a supervisor's PIN.
	ErrReturnApprovalRequired = errors.New("sales: a supervisor must approve the return")
	// ErrReturnConflict is returned when the ID belongs to a different return.
	ErrReturnConflict = errors.New("sales: return ID already used with a different request")
)

// ReturnTooLargeError is returned when a lot would get back more than the sale
// took from it.
type ReturnTooLargeError struct {
	AllocationID uuid.UUID
	// Remaining is what can still be returned, in base units.
	Remaining string
}

func (e *ReturnTooLargeError) Error() string {
	return fmt.Sprintf("sales: only %s left to return of allocation %s", e.Remaining, e.AllocationID)
}

// RefundMismatchError is returned when the refunds are not what the return
// gives back.
type RefundMismatchError struct{ Due RefundDue }

func (e *RefundMismatchError) Error() string { return "sales: refunds do not match what is due" }

// ReturnItemInput is stock to return to one lot of a sale line.
type ReturnItemInput struct {
	// AllocationID is one of the sale item's, which names its lot.
	AllocationID uuid.UUID
	// Quantity is in base units, with up to 3 decimals.
	Quantity    string
	Destination ReturnDestination
}

// RefundInput is money given back with one method.
type RefundInput struct {
	Method        pos.PaymentMethod
	AmountCents   int64
	ReferenceCode *string
}

// CreateReturnInput is a return of a sale.
type CreateReturnInput struct {
	// ID is chosen by the client, so a repeated request is not recorded twice.
	ID     uuid.UUID
	SaleID uuid.UUID
	// SessionID is the open session the money leaves, not the sale's.
	SessionID uuid.UUID
	Kind      ReturnKind
	Reason    string
	Items     []ReturnItemInput
	// Refunds add up to what PreviewReturn answers.
	Refunds []RefundInput
	// Approval is required from a cashier, and ignored for owners and admins.
	Approval *SupervisorPIN
}

// RefundDue is the money a return gives back.
type RefundDue struct {
	// OnAccountCents lowers the customer's debt: what was never paid is not
	// given back.
	OnAccountCents int64
	// MoneyCents is the rest, with any other methods.
	MoneyCents int64
	// CashCents is MoneyCents rounded to $50 COP, when all of it is in cash.
	CashCents int64
}

// ReturnPreview is what a return would give back.
type ReturnPreview struct {
	// TotalCents is what the items cost, with their discounts and taxes.
	TotalCents int64
	Due        RefundDue
}

// ReturnItemDetail is a recorded item of a return.
type ReturnItemDetail struct {
	SaleItemID     uuid.UUID
	AllocationID   uuid.UUID
	Destination    string
	BaseQuantity   string
	TaxBaseCents   int64
	TaxAmountCents int64
	TotalCents     int64
}

// RefundDetail is recorded money given back.
type RefundDetail struct {
	Method        string
	AmountCents   int64
	ReferenceCode *string
}

// ReturnDetail is a recorded return.
type ReturnDetail struct {
	ID               uuid.UUID
	SaleID           uuid.UUID
	Sequence         int32
	Kind             string
	SessionID        uuid.UUID
	Reason           string
	SubtotalCents    int64
	TaxTotalCents    int64
	TotalCents       int64
	RoundingCents    int64
	CreatedAt        time.Time
	CreatedByName    string
	AuthorizedByName *string
	Items            []ReturnItemDetail
	Refunds          []RefundDetail
}

// ReturnableStock is what a sale line took from one lot. Quantities are in base
// units.
type ReturnableStock struct {
	AllocationID uuid.UUID
	SaleItemID   uuid.UUID
	// LotCode and ExpiresOn (YYYY-MM-DD) are nil without lots.
	LotCode   *string
	ExpiresOn *string
	// Expired stock can only be written off.
	Expired   bool
	Sold      string
	Returned  string
	Remaining string
}

// SaleReturns is what came back from a sale and what still can.
type SaleReturns struct {
	Stock   []ReturnableStock
	Returns []ReturnDetail
}

type normalizedReturnItem struct {
	AllocationID uuid.UUID         `json:"allocation_id"`
	QtyMilli     int64             `json:"qty_milli"`
	Destination  ReturnDestination `json:"destination"`
}

func normalizeReturnItems(items []ReturnItemInput) ([]normalizedReturnItem, error) {
	if len(items) == 0 || len(items) > maxReturnItems {
		return nil, &ValidationError{Field: "items", Message: fmt.Sprintf("must have 1 to %d items", maxReturnItems)}
	}
	type key struct {
		id          uuid.UUID
		destination ReturnDestination
	}
	seen := make(map[key]bool, len(items))
	out := make([]normalizedReturnItem, len(items))
	for i, item := range items {
		field := func(name string) string { return fmt.Sprintf("items[%d].%s", i, name) }
		if item.Destination != DestinationRestock && item.Destination != DestinationWriteoff {
			return nil, &ValidationError{Field: field("destination"), Message: "must be restock or writeoff"}
		}
		qty, err := parseQtyMilli(item.Quantity)
		if err != nil {
			return nil, &ValidationError{Field: field("quantity"), Message: err.Error()}
		}
		k := key{item.AllocationID, item.Destination}
		if seen[k] {
			return nil, &ValidationError{Field: field("allocation_id"), Message: "is repeated with the same destination"}
		}
		seen[k] = true
		out[i] = normalizedReturnItem{AllocationID: item.AllocationID, QtyMilli: qty, Destination: item.Destination}
	}
	return out, nil
}

func normalizeRefunds(refunds []RefundInput) ([]RefundInput, error) {
	seen := make(map[pos.PaymentMethod]bool, len(refunds))
	out := make([]RefundInput, len(refunds))
	for i, r := range refunds {
		field := func(name string) string { return fmt.Sprintf("refunds[%d].%s", i, name) }
		if !isValidPaymentMethod(r.Method) {
			return nil, &ValidationError{Field: field("method"), Message: "must be a valid payment method"}
		}
		if seen[r.Method] {
			return nil, &ValidationError{Field: field("method"), Message: "is repeated"}
		}
		seen[r.Method] = true
		if r.AmountCents <= 0 || r.AmountCents > MaxMoneyCents {
			return nil, &ValidationError{Field: field("amount_cents"), Message: fmt.Sprintf("must be between 1 and %d", MaxMoneyCents)}
		}
		if r.ReferenceCode != nil {
			code, err := cleanText(field("reference_code"), *r.ReferenceCode, maxRefCodeLen)
			if err != nil {
				return nil, err
			}
			r.ReferenceCode = &code
		}
		out[i] = r
	}
	return out, nil
}

func hashReturn(in CreateReturnInput, items []normalizedReturnItem) ([]byte, error) {
	raw, err := json.Marshal(struct {
		SaleID    uuid.UUID              `json:"sale_id"`
		SessionID uuid.UUID              `json:"session_id"`
		Kind      ReturnKind             `json:"kind"`
		Reason    string                 `json:"reason"`
		Items     []normalizedReturnItem `json:"items"`
		Refunds   []RefundInput          `json:"refunds"`
	}{in.SaleID, in.SessionID, in.Kind, in.Reason, items, in.Refunds})
	if err != nil {
		return nil, fmt.Errorf("sales: marshal return: %w", err)
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

// prorate returns amount * part / whole, rounded half away from zero. Taking
// the difference between two parts makes any number of partial returns add up
// to the whole amount.
func prorate(amount, part, whole int64) int64 {
	if whole == 0 {
		return 0
	}
	num := new(big.Int).Mul(big.NewInt(amount), big.NewInt(2*part))
	den := new(big.Int).Mul(big.NewInt(2), big.NewInt(whole))
	half := big.NewInt(whole)
	if num.Sign() < 0 {
		half.Neg(half)
	}
	return num.Quo(num.Add(num, half), den).Int64()
}

type plannedItem struct {
	stock       store.ListReturnableStockRow
	costMicros  int64
	qtyMilli    int64
	destination ReturnDestination
	baseCents   int64
	taxCents    int64
	cogsCents   int64
}

type returnPlan struct {
	items         []plannedItem
	subtotalCents int64
	taxTotalCents int64
	due           RefundDue
	sequence      int32
}

func (p returnPlan) totalCents() int64 { return p.subtotalCents + p.taxTotalCents }

// planReturn works out what items give back, after the earlier returns of sale.
// sale comes from lockSale.
func planReturn(ctx context.Context, q *store.Queries, sale store.Sale, kind ReturnKind, items []normalizedReturnItem) (returnPlan, error) {
	lines, err := q.ListSaleItems(ctx, store.ListSaleItemsParams{TenantID: sale.TenantID, SaleID: sale.ID})
	if err != nil {
		return returnPlan{}, fmt.Errorf("sales: list items: %w", err)
	}
	stock, err := q.ListReturnableStock(ctx, store.ListReturnableStockParams{TenantID: sale.TenantID, SaleID: sale.ID})
	if err != nil {
		return returnPlan{}, fmt.Errorf("sales: list returnable stock: %w", err)
	}

	type line struct{ soldMilli, returnedMilli, baseCents, taxCents, totalCents int64 }
	byID := make(map[uuid.UUID]*line, len(lines))
	for _, l := range lines {
		sold, err := fromNumeric(l.BaseQuantity, qtyExp)
		if err != nil {
			return returnPlan{}, fmt.Errorf("sales: read base_quantity: %w", err)
		}
		byID[l.ID] = &line{soldMilli: sold, baseCents: l.TaxBaseCents, taxCents: l.TaxAmountCents, totalCents: l.LineTotalCents}
	}
	type source struct {
		row                      store.ListReturnableStockRow
		soldMilli, returnedMilli int64
		costMicros               int64
	}
	sources := make(map[uuid.UUID]*source, len(stock))
	for _, row := range stock {
		s := &source{row: row}
		if s.soldMilli, err = fromNumeric(row.SoldQuantity, qtyExp); err != nil {
			return returnPlan{}, fmt.Errorf("sales: read sold quantity: %w", err)
		}
		if s.returnedMilli, err = fromNumeric(row.ReturnedQuantity, qtyExp); err != nil {
			return returnPlan{}, fmt.Errorf("sales: read returned quantity: %w", err)
		}
		if s.costMicros, err = fromNumeric(row.UnitCost, costExp); err != nil {
			return returnPlan{}, fmt.Errorf("sales: read unit cost: %w", err)
		}
		sources[row.AllocationID] = s
		byID[row.SaleItemID].returnedMilli += s.returnedMilli
	}

	// What the returned part of the lines cost. Prorating the total, and not its
	// base and tax apart, gives back the price of one unit to the cent.
	returnedCents := func() (sum int64) {
		for _, l := range byID {
			sum += prorate(l.totalCents, l.returnedMilli, l.soldMilli)
		}
		return sum
	}
	plan := returnPlan{items: make([]plannedItem, len(items))}
	for i, item := range items {
		s, ok := sources[item.AllocationID]
		if !ok {
			return returnPlan{}, &ValidationError{Field: fmt.Sprintf("items[%d].allocation_id", i), Message: "does not belong to the sale"}
		}
		if left := s.soldMilli - s.returnedMilli; item.QtyMilli > left {
			return returnPlan{}, &ReturnTooLargeError{AllocationID: item.AllocationID, Remaining: inventory.FormatQuantity(left)}
		}
		if s.row.IsExpired && item.Destination != DestinationWriteoff {
			return returnPlan{}, fmt.Errorf("sales: item %d: %w", i, inventory.ErrBatchExpired)
		}
		l := byID[s.row.SaleItemID]
		lineAfter, lotAfter := l.returnedMilli+item.QtyMilli, s.returnedMilli+item.QtyMilli
		p := plannedItem{
			stock: s.row, costMicros: s.costMicros, qtyMilli: item.QtyMilli, destination: item.Destination,
			baseCents: prorate(l.baseCents, lineAfter, l.soldMilli) - prorate(l.baseCents, l.returnedMilli, l.soldMilli),
			taxCents:  prorate(l.taxCents, lineAfter, l.soldMilli) - prorate(l.taxCents, l.returnedMilli, l.soldMilli),
			cogsCents: prorate(s.row.CogsCents, lotAfter, s.soldMilli) - prorate(s.row.CogsCents, s.returnedMilli, s.soldMilli),
		}
		l.returnedMilli, s.returnedMilli = lineAfter, lotAfter
		plan.items[i] = p
		plan.subtotalCents += p.baseCents
		plan.taxTotalCents += p.taxCents
	}
	isWhole := true
	for _, s := range sources {
		isWhole = isWhole && s.returnedMilli == s.soldMilli
	}
	previous, err := q.ListSaleReturns(ctx, store.ListSaleReturnsParams{TenantID: sale.TenantID, SaleID: sale.ID})
	if err != nil {
		return returnPlan{}, fmt.Errorf("sales: list returns: %w", err)
	}
	if kind == ReturnVoid && (!isWhole || len(previous) > 0) {
		return returnPlan{}, &ValidationError{Field: "kind", Message: "a void returns everything of a sale without other returns"}
	}
	plan.sequence = int32(len(previous)) + 1 //nolint:gosec // G115: far below the limit.
	plan.due, err = refundDue(ctx, q, sale, returnedCents())
	return plan, err
}

// refundDue returns what is still owed for returnedCents, the total of every
// return so far with the current one.
func refundDue(ctx context.Context, q *store.Queries, sale store.Sale, returnedCents int64) (RefundDue, error) {
	payments, err := q.ListSalePayments(ctx, store.ListSalePaymentsParams{TenantID: sale.TenantID, SaleID: sale.ID})
	if err != nil {
		return RefundDue{}, fmt.Errorf("sales: list payments: %w", err)
	}
	refunds, err := q.ListSaleReturnRefunds(ctx, store.ListSaleReturnRefundsParams{TenantID: sale.TenantID, SaleID: sale.ID})
	if err != nil {
		return RefundDue{}, fmt.Errorf("sales: list refunds: %w", err)
	}
	// What was paid for the returned part, with its share of the rounding.
	due := returnedCents + prorate(sale.CashRoundingCents, returnedCents, sale.TotalCents)
	var debt int64
	for _, p := range payments {
		if p.Method == string(pos.PaymentOnAccount) {
			debt += p.AmountCents
		}
	}
	for _, r := range refunds {
		due -= r.AmountCents
		if r.Method == string(pos.PaymentOnAccount) {
			debt -= r.AmountCents
		}
	}
	// Rounding an earlier refund up may have given back more than this return is
	// worth.
	if due <= 0 {
		return RefundDue{}, nil
	}
	out := RefundDue{OnAccountCents: min(due, debt)}
	out.MoneyCents = due - out.OnAccountCents
	out.CashCents = out.MoneyCents + pos.RoundCash50Delta(out.MoneyCents)
	return out, nil
}

// check returns an error unless refunds give back exactly what is due.
func (d RefundDue) check(refunds []RefundInput) error {
	var cash, onAccount, other int64
	for _, r := range refunds {
		switch r.Method {
		case pos.PaymentCash:
			cash = r.AmountCents
		case pos.PaymentOnAccount:
			onAccount = r.AmountCents
		default:
			other += r.AmountCents
			if other > MaxMoneyCents {
				return &RefundMismatchError{Due: d}
			}
		}
	}
	inCash := d.MoneyCents - other
	if cash > 0 {
		inCash += pos.RoundCash50Delta(inCash)
	}
	if onAccount != d.OnAccountCents || inCash != cash {
		return &RefundMismatchError{Due: d}
	}
	return nil
}

// PreviewReturn returns what a return of items would give back. createdBy limits
// the sale as in GetSale.
func PreviewReturn(ctx context.Context, db database.Beginner, tenantID, saleID uuid.UUID, createdBy *uuid.UUID, items []ReturnItemInput) (ReturnPreview, error) {
	normalized, err := normalizeReturnItems(items)
	if err != nil {
		return ReturnPreview{}, err
	}
	var preview ReturnPreview
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		sale, err := lockSale(ctx, q, tenantID, saleID, createdBy)
		if err != nil {
			return err
		}
		plan, err := planReturn(ctx, q, sale, ReturnPartial, normalized)
		preview = ReturnPreview{TotalCents: plan.totalCents(), Due: plan.due}
		return err
	})
	return preview, err
}

// CreateReturn records a return with its stock and refunds, and reports whether
// it is new: repeating a request returns the stored one, also after the session
// closed. A cashier returns only sales they recorded; any other is ErrNotFound.
// It returns auth.ErrInvalidPIN or auth.ErrPINLocked when the approval
// fails.
func CreateReturn(ctx context.Context, db database.Beginner, in CreateReturnInput) (ReturnDetail, bool, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil {
		return ReturnDetail{}, false, ErrNoPrincipal
	}

	// Before the PIN, so invalid input never counts as an attempt.
	if in.ID == uuid.Nil {
		return ReturnDetail{}, false, &ValidationError{Field: "id", Message: "must not be the nil UUID"}
	}
	if in.Kind != ReturnPartial && in.Kind != ReturnVoid {
		return ReturnDetail{}, false, &ValidationError{Field: "kind", Message: "must be return or void"}
	}
	var err error
	if in.Reason, err = cleanText("reason", in.Reason, maxReturnReasonLen); err != nil {
		return ReturnDetail{}, false, err
	}
	items, err := normalizeReturnItems(in.Items)
	if err != nil {
		return ReturnDetail{}, false, err
	}
	if in.Refunds, err = normalizeRefunds(in.Refunds); err != nil {
		return ReturnDetail{}, false, err
	}
	hash, err := hashReturn(in, items)
	if err != nil {
		return ReturnDetail{}, false, err
	}

	needsApproval := !auth.HasRole(principal.Role, auth.RoleOwner, auth.RoleAdmin)
	var createdBy *uuid.UUID
	if needsApproval {
		createdBy = &principal.UserID
	}
	var detail ReturnDetail
	var found bool
	if err := database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := lockSale(ctx, q, principal.TenantID, in.SaleID, createdBy); err != nil {
			return err
		}
		detail, found, err = findReturn(ctx, q, principal.TenantID, in, hash)
		return err
	}); err != nil || found {
		return detail, false, err
	}

	var approval *auth.Approval
	if needsApproval {
		if in.Approval == nil {
			return ReturnDetail{}, false, ErrReturnApprovalRequired
		}
		approved, err := auth.ApproveByPIN(ctx, db, principal.TenantID, in.Approval.UserID, in.Approval.PIN)
		if err != nil {
			return ReturnDetail{}, false, err
		}
		approval = &approved
	}

	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		detail, found, err = recordReturn(ctx, tx, principal, approval, in, items, hash)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "sale_returns_pkey" {
		return ReturnDetail{}, false, ErrReturnConflict
	}
	if err != nil {
		return ReturnDetail{}, false, err
	}
	return detail, !found, nil
}

// checkStoreCredit rejects store credit without a customer who can spend it:
// a suppressed one cannot buy again. The lock makes a suppression wait for the
// return.
func checkStoreCredit(ctx context.Context, q *store.Queries, tenantID uuid.UUID, customerID *uuid.UUID, field string) error {
	if customerID == nil {
		return &ValidationError{Field: field, Message: "store credit needs a sale with a customer"}
	}
	_, err := q.LockCustomerForSale(ctx, store.LockCustomerForSaleParams{TenantID: tenantID, ID: *customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return &ValidationError{Field: field, Message: "store credit needs a customer whose data was not suppressed"}
	}
	if err != nil {
		return fmt.Errorf("sales: lock customer: %w", err)
	}
	return nil
}

func recordReturn(
	ctx context.Context, tx pgx.Tx, principal auth.Principal, approval *auth.Approval,
	in CreateReturnInput, items []normalizedReturnItem, hash []byte,
) (ReturnDetail, bool, error) {
	q := store.New(tx)
	session, err := q.LockCashSessionForMovement(ctx, store.LockCashSessionForMovementParams{TenantID: principal.TenantID, ID: in.SessionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReturnDetail{}, false, ErrSessionNotFound
	}
	if err != nil {
		return ReturnDetail{}, false, fmt.Errorf("sales: lock cash session: %w", err)
	}
	sale, err := lockSale(ctx, q, principal.TenantID, in.SaleID, nil)
	if err != nil {
		return ReturnDetail{}, false, err
	}
	// The same request may have finished while this one waited.
	if detail, found, err := findReturn(ctx, q, principal.TenantID, in, hash); err != nil || found {
		return detail, found, err
	}
	if session.ClosedAt != nil {
		return ReturnDetail{}, false, ErrSessionClosed
	}

	plan, err := planReturn(ctx, q, sale, in.Kind, items)
	if err != nil {
		return ReturnDetail{}, false, err
	}
	if err := plan.due.check(in.Refunds); err != nil {
		return ReturnDetail{}, false, err
	}
	var refunded int64
	for i, r := range in.Refunds {
		if r.Method == pos.PaymentStoreCredit {
			if err := checkStoreCredit(ctx, q, principal.TenantID, sale.CustomerID, fmt.Sprintf("refunds[%d].method", i)); err != nil {
				return ReturnDetail{}, false, err
			}
		}
		refunded += r.AmountCents
	}

	responsible := principal.UserID
	var authorizedBy *uuid.UUID
	if approval != nil {
		if responsible, err = approval.Confirm(ctx, tx); err != nil {
			return ReturnDetail{}, false, err
		}
		authorizedBy = &responsible
	}
	register, err := q.GetCashRegister(ctx, store.GetCashRegisterParams{TenantID: principal.TenantID, ID: session.RegisterID})
	if err != nil {
		return ReturnDetail{}, false, fmt.Errorf("sales: load cash register: %w", err)
	}

	if err := q.CreateSaleReturn(ctx, store.CreateSaleReturnParams{
		TenantID:      principal.TenantID,
		ID:            in.ID,
		RequestHash:   hash,
		SaleID:        sale.ID,
		Sequence:      plan.sequence,
		Kind:          string(in.Kind),
		LocationID:    register.LocationID,
		RegisterID:    register.ID,
		SessionID:     session.ID,
		Reason:        in.Reason,
		SubtotalCents: plan.subtotalCents,
		TaxTotalCents: plan.taxTotalCents,
		TotalCents:    plan.totalCents(),
		RoundingCents: refunded - plan.totalCents(),
		CreatedBy:     principal.UserID,
		AuthorizedBy:  authorizedBy,
	}); err != nil {
		return ReturnDetail{}, false, fmt.Errorf("sales: create return: %w", err)
	}

	stock := make([]inventory.ReturnedStock, len(plan.items))
	for i, p := range plan.items {
		stock[i] = inventory.ReturnedStock{
			LocationID: register.LocationID, ProductID: p.stock.ProductID, BatchID: p.stock.BatchID,
			QtyMilli: p.qtyMilli, UnitCostMicros: p.costMicros, Writeoff: p.destination == DestinationWriteoff,
		}
	}
	movements, err := inventory.ReturnStock(ctx, tx, in.ID, in.Reason, responsible, stock)
	if err != nil {
		return ReturnDetail{}, false, err
	}
	for i, p := range plan.items {
		if err := q.CreateSaleReturnItem(ctx, store.CreateSaleReturnItemParams{
			TenantID:           principal.TenantID,
			ReturnID:           in.ID,
			SaleItemID:         p.stock.SaleItemID,
			AllocationID:       p.stock.AllocationID,
			Destination:        string(p.destination),
			BaseQuantity:       toNumeric(p.qtyMilli, qtyExp),
			TaxBaseCents:       p.baseCents,
			TaxAmountCents:     p.taxCents,
			TotalCents:         p.baseCents + p.taxCents,
			CogsCents:          p.cogsCents,
			MovementID:         movements[i].InID,
			WriteoffMovementID: movements[i].WriteoffID,
		}); err != nil {
			return ReturnDetail{}, false, fmt.Errorf("sales: create return item %d: %w", i, err)
		}
	}
	for i, r := range in.Refunds {
		if err := q.CreateSaleReturnRefund(ctx, store.CreateSaleReturnRefundParams{
			TenantID: principal.TenantID, ReturnID: in.ID, Method: string(r.Method),
			AmountCents: r.AmountCents, ReferenceCode: r.ReferenceCode,
		}); err != nil {
			return ReturnDetail{}, false, fmt.Errorf("sales: create refund %d: %w", i, err)
		}
	}
	detail, _, err := findReturn(ctx, q, principal.TenantID, in, hash)
	return detail, false, err
}

// lockSale returns a sale and keeps its returns from changing until the
// transaction ends, also for reading: a return is several rows, read in several
// statements. createdBy limits the sale as in GetSale.
func lockSale(ctx context.Context, q *store.Queries, tenantID, saleID uuid.UUID, createdBy *uuid.UUID) (store.Sale, error) {
	sale, err := q.GetSale(ctx, store.GetSaleParams{TenantID: tenantID, ID: saleID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Sale{}, ErrNotFound
	}
	if err != nil {
		return store.Sale{}, fmt.Errorf("sales: get sale: %w", err)
	}
	if createdBy != nil && sale.CreatedBy != *createdBy {
		return store.Sale{}, ErrNotFound
	}
	if err := q.LockSaleReturns(ctx, sale.ID); err != nil {
		return store.Sale{}, fmt.Errorf("sales: lock returns: %w", err)
	}
	return sale, nil
}

// findReturn returns the return with the ID of in, if it was already recorded.
func findReturn(ctx context.Context, q *store.Queries, tenantID uuid.UUID, in CreateReturnInput, hash []byte) (ReturnDetail, bool, error) {
	row, err := q.GetSaleReturn(ctx, store.GetSaleReturnParams{TenantID: tenantID, ID: in.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReturnDetail{}, false, nil
	}
	if err != nil {
		return ReturnDetail{}, false, fmt.Errorf("sales: get return: %w", err)
	}
	if !bytes.Equal(row.RequestHash, hash) {
		return ReturnDetail{}, false, ErrReturnConflict
	}
	returns, err := loadReturns(ctx, q, tenantID, row.SaleID)
	if err != nil {
		return ReturnDetail{}, false, err
	}
	for _, r := range returns {
		if r.ID == in.ID {
			return r, true, nil
		}
	}
	return ReturnDetail{}, false, fmt.Errorf("sales: return %s disappeared", in.ID)
}

func loadReturns(ctx context.Context, q *store.Queries, tenantID, saleID uuid.UUID) ([]ReturnDetail, error) {
	rows, err := q.ListSaleReturns(ctx, store.ListSaleReturnsParams{TenantID: tenantID, SaleID: saleID})
	if err != nil {
		return nil, fmt.Errorf("sales: list returns: %w", err)
	}
	items, err := q.ListSaleReturnItems(ctx, store.ListSaleReturnItemsParams{TenantID: tenantID, SaleID: saleID})
	if err != nil {
		return nil, fmt.Errorf("sales: list return items: %w", err)
	}
	refunds, err := q.ListSaleReturnRefunds(ctx, store.ListSaleReturnRefundsParams{TenantID: tenantID, SaleID: saleID})
	if err != nil {
		return nil, fmt.Errorf("sales: list refunds: %w", err)
	}

	out := make([]ReturnDetail, len(rows))
	byID := make(map[uuid.UUID]*ReturnDetail, len(rows))
	for i, r := range rows {
		out[i] = ReturnDetail{
			ID: r.ID, SaleID: r.SaleID, Sequence: r.Sequence, Kind: r.Kind, SessionID: r.SessionID, Reason: r.Reason,
			SubtotalCents: r.SubtotalCents, TaxTotalCents: r.TaxTotalCents, TotalCents: r.TotalCents, RoundingCents: r.RoundingCents,
			CreatedAt: r.CreatedAt, CreatedByName: r.CreatedByName, AuthorizedByName: r.AuthorizedByName,
			Items: []ReturnItemDetail{}, Refunds: []RefundDetail{},
		}
		byID[r.ID] = &out[i]
	}
	for _, item := range items {
		qty, err := formatNumeric(item.BaseQuantity, int(qtyExp))
		if err != nil {
			return nil, fmt.Errorf("sales: format returned quantity: %w", err)
		}
		r := byID[item.ReturnID]
		r.Items = append(r.Items, ReturnItemDetail{
			SaleItemID: item.SaleItemID, AllocationID: item.AllocationID, Destination: item.Destination, BaseQuantity: qty,
			TaxBaseCents: item.TaxBaseCents, TaxAmountCents: item.TaxAmountCents, TotalCents: item.TotalCents,
		})
	}
	for _, f := range refunds {
		r := byID[f.ReturnID]
		r.Refunds = append(r.Refunds, RefundDetail{Method: f.Method, AmountCents: f.AmountCents, ReferenceCode: f.ReferenceCode})
	}
	return out, nil
}

// ListReturns returns what came back from a sale and what still can. createdBy
// limits the sale as in GetSale.
func ListReturns(ctx context.Context, db database.Beginner, tenantID, saleID uuid.UUID, createdBy *uuid.UUID) (SaleReturns, error) {
	var out SaleReturns
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := lockSale(ctx, q, tenantID, saleID, createdBy); err != nil {
			return err
		}
		rows, err := q.ListReturnableStock(ctx, store.ListReturnableStockParams{TenantID: tenantID, SaleID: saleID})
		if err != nil {
			return fmt.Errorf("sales: list returnable stock: %w", err)
		}
		out.Stock = make([]ReturnableStock, len(rows))
		for i, r := range rows {
			sold, err := fromNumeric(r.SoldQuantity, qtyExp)
			if err != nil {
				return fmt.Errorf("sales: read sold quantity: %w", err)
			}
			returned, err := fromNumeric(r.ReturnedQuantity, qtyExp)
			if err != nil {
				return fmt.Errorf("sales: read returned quantity: %w", err)
			}
			out.Stock[i] = ReturnableStock{
				AllocationID: r.AllocationID, SaleItemID: r.SaleItemID, LotCode: r.LotCode, Expired: r.IsExpired,
				Sold:      inventory.FormatQuantity(sold),
				Returned:  inventory.FormatQuantity(returned),
				Remaining: inventory.FormatQuantity(sold - returned),
			}
			if r.ExpiresOn.Valid {
				day := r.ExpiresOn.Time.Format(time.DateOnly)
				out.Stock[i].ExpiresOn = &day
			}
		}
		out.Returns, err = loadReturns(ctx, q, tenantID, saleID)
		return err
	})
	return out, err
}
