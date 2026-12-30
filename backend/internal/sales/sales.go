// Package sales implements transactional POS sale registration integrated
// with the immutable inventory kardex, fiscal profile snapshots, cash register
// sessions, and idempotent client retries.
package sales

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	maxSaleItems     = 200
	maxPicksPerItem  = 100
	maxSalePayments  = 20
	maxBuyerIDLen    = 32
	maxBuyerNameLen  = 200
	maxBuyerEmailLen = 254
	maxRefCodeLen    = 100

	maxFutureSkew = 5 * time.Minute
	maxPastAge    = 30 * 24 * time.Hour
)

var (
	// ErrNoPrincipal is returned when the context has no authenticated user.
	ErrNoPrincipal = errors.New("sales: no authenticated user in context")
	// ErrNotFound is returned when a sale does not exist in the tenant.
	ErrNotFound = errors.New("sales: sale not found")
	// ErrSessionNotFound is returned when the cash session does not exist in the tenant.
	ErrSessionNotFound = errors.New("sales: cash session not found")
	// ErrSessionClosed is returned when creating a sale in a closed cash session.
	ErrSessionClosed = errors.New("sales: cash session is closed")
	// ErrCustomerNotFound is returned when the customer does not exist or is suppressed.
	ErrCustomerNotFound = errors.New("sales: customer not found")
	// ErrPresentationNotFound is returned when a requested presentation does not exist.
	ErrPresentationNotFound = errors.New("sales: presentation not found")
	// ErrPresentationInactive is returned when a requested presentation or its product is inactive.
	ErrPresentationInactive = errors.New("sales: presentation or product is inactive")
	// ErrIdempotencyConflict is returned when client_sale_id was already used with a different payload.
	ErrIdempotencyConflict = errors.New("sales: client_sale_id already used with a different request")
	// ErrPaymentMismatch is returned when payments do not match the server-computed total plus cash rounding.
	ErrPaymentMismatch = errors.New("sales: payments do not match total plus cash rounding")
	// ErrDiscountTooLarge is returned when a line or sale discount exceeds the amount it applies to.
	ErrDiscountTooLarge = errors.New("sales: discount exceeds the amount it applies to")

	errConcurrentDuplicate = errors.New("sales: concurrent duplicate client_sale_id")
	errSessionClosedCheck  = errors.New("sales: session closed, recheck idempotency")
)

// ValidationError reports an input field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "sales: " + e.Field + ": " + e.Message }

// IdempotencyConflictError names the sale that already used a client_sale_id
// with a different request. It matches ErrIdempotencyConflict.
type IdempotencyConflictError struct {
	SaleID     uuid.UUID
	SaleNumber int64
}

func (e *IdempotencyConflictError) Error() string { return ErrIdempotencyConflict.Error() }

// Is reports whether target is ErrIdempotencyConflict.
func (e *IdempotencyConflictError) Is(target error) bool { return target == ErrIdempotencyConflict }

// InactivePresentationError names the first line whose presentation or product
// is inactive. It matches ErrPresentationInactive.
type InactivePresentationError struct {
	// Line is the index of the line in the request.
	Line int
}

func (e *InactivePresentationError) Error() string {
	return fmt.Sprintf("sales: items[%d]: presentation or product is inactive", e.Line)
}

// Is reports whether target is ErrPresentationInactive.
func (e *InactivePresentationError) Is(target error) bool { return target == ErrPresentationInactive }

// SupervisorPIN is what an owner or admin enters to approve a sale.
type SupervisorPIN struct {
	UserID uuid.UUID
	PIN    string
}

// BuyerInput is an optional buyer snapshot stored on the sale.
type BuyerInput struct {
	IDType   string
	IDNumber string
	Name     string
	Email    *string
}

// BatchPickInput selects a quantity (in base units) from a specific lot.
type BatchPickInput struct {
	BatchID  uuid.UUID
	Quantity string
}

// SaleItemInput is one line of a sale request.
type SaleItemInput struct {
	PresentationID uuid.UUID
	Quantity       string
	DiscountCents  int64
	// DiscountPercent replaces DiscountCents.
	DiscountPercent *string
	Picks           []BatchPickInput
}

// PaymentInput is one payment entry in a sale request.
type PaymentInput struct {
	Method        pos.PaymentMethod
	AmountCents   int64
	TenderedCents *int64
	ReferenceCode *string
}

// CreateSaleInput is the payload for creating a POS sale.
type CreateSaleInput struct {
	ClientSaleID  uuid.UUID
	SessionID     uuid.UUID
	OccurredAt    *time.Time
	CustomerID    *uuid.UUID
	Buyer         *BuyerInput
	DiscountCents int64
	// DiscountPercent replaces DiscountCents. It applies after the discounts of
	// the lines.
	DiscountPercent *string
	Items           []SaleItemInput
	Payments        []PaymentInput
	Approval        *SupervisorPIN
	// TotalCents is the total the client showed, before cash rounding. When set,
	// a sale with any other total fails with a TotalMismatchError.
	TotalCents *int64
}

// SaleItemTaxDetail is one tax row recorded on a sale item.
type SaleItemTaxDetail struct {
	ID               uuid.UUID
	TaxCode          string
	BaseCents        *int64
	Rate             *string
	FixedAmountCents *int64
	AmountCents      int64
}

// SaleItemAllocationDetail is one stock allocation recorded on a sale item.
type SaleItemAllocationDetail struct {
	ID           uuid.UUID
	ProductID    uuid.UUID
	BatchID      *uuid.UUID
	MovementID   uuid.UUID
	BaseQuantity string
	CogsCents    int64
}

// SaleItemDetail is one line of a stored sale with its taxes and stock allocations.
type SaleItemDetail struct {
	ID                uuid.UUID
	LineNumber        int32
	ProductID         uuid.UUID
	PresentationID    uuid.UUID
	ProductName       string
	PresentationName  string
	ConversionFactor  string
	Quantity          string
	BaseQuantity      string
	ListPriceCents    int64
	PriceIncludesTax  bool
	DiscountCents     int64
	SaleDiscountCents int64
	TaxType           string
	TaxBaseCents      int64
	TaxAmountCents    int64
	LineTotalCents    int64
	CogsCents         int64
	CreatedAt         time.Time
	Taxes             []SaleItemTaxDetail
	Allocations       []SaleItemAllocationDetail
}

// SalePaymentDetail is one payment row recorded on a sale.
type SalePaymentDetail struct {
	ID            uuid.UUID
	Method        string
	AmountCents   int64
	TenderedCents *int64
	ChangeCents   *int64
	ReferenceCode *string
	CreatedAt     time.Time
}

// Seller is the business as it was registered when it made a sale.
type Seller struct {
	LegalName         string
	DocumentType      string
	DocumentNumber    string
	VerificationDigit *int16
	TaxRegime         string
	IsSimpleRegime    bool
}

// SaleDetail is a complete persisted sale with its items, taxes, allocations,
// and payments. It holds everything a receipt prints.
type SaleDetail struct {
	ID                uuid.UUID
	ClientSaleID      uuid.UUID
	SaleNumber        int64
	LocationID        uuid.UUID
	RegisterID        uuid.UUID
	SessionID         uuid.UUID
	FiscalProfileID   uuid.UUID
	CustomerID        *uuid.UUID
	BuyerIDType       *string
	BuyerIDNumber     *string
	BuyerName         *string
	BuyerEmail        *string
	SubtotalCents     int64
	TaxTotalCents     int64
	TotalCents        int64
	DiscountCents     int64
	CashRoundingCents int64
	LineCount         int32
	OccurredAt        time.Time
	ReceivedAt        time.Time
	CreatedBy         uuid.UUID
	AuthorizedBy      *uuid.UUID
	CashierName       string
	RegisterCode      string
	Seller            Seller
	Items             []SaleItemDetail
	Payments          []SalePaymentDetail
}

type normalizedBuyer struct {
	idType   string
	idNumber string
	name     string
	email    *string
}

type normalizedPick struct {
	BatchID  uuid.UUID
	QtyMilli int64
}

type normalizedItem struct {
	presentationID uuid.UUID
	qtyMilli       int64
	discountCents  int64
	discountBps    int64
	picks          []normalizedPick
}

type normalizedPayment struct {
	method        pos.PaymentMethod
	amountCents   int64
	tenderedCents *int64
	changeCents   *int64
	referenceCode *string
}

type normalizedSaleInput struct {
	clientSaleID        uuid.UUID
	sessionID           uuid.UUID
	occurredAt          time.Time
	hasClientOccurredAt bool
	clientOccurredAt    string
	customerID          *uuid.UUID
	buyer               *normalizedBuyer
	discountCents       int64
	discountBps         int64
	items               []normalizedItem
	payments            []normalizedPayment
	approval            *SupervisorPIN
	totalCents          *int64
}

var validBuyerIDTypes = []string{"cc", "ce", "nit", "ti", "passport", "pep", "ppt"}

func normalizeInput(in CreateSaleInput, now time.Time) (normalizedSaleInput, error) {
	if in.ClientSaleID == uuid.Nil {
		return normalizedSaleInput{}, &ValidationError{Field: "client_sale_id", Message: "must not be the nil UUID"}
	}
	if in.SessionID == uuid.Nil {
		return normalizedSaleInput{}, &ValidationError{Field: "session_id", Message: "must not be the nil UUID"}
	}

	out := normalizedSaleInput{
		clientSaleID:  in.ClientSaleID,
		sessionID:     in.SessionID,
		occurredAt:    now.UTC(),
		discountCents: in.DiscountCents,
		totalCents:    in.TotalCents,
	}

	if in.OccurredAt != nil {
		occ := in.OccurredAt.UTC()
		out.occurredAt = occ
		out.hasClientOccurredAt = true
		out.clientOccurredAt = occ.Format(time.RFC3339Nano)
	}

	if in.CustomerID != nil {
		if *in.CustomerID == uuid.Nil {
			return normalizedSaleInput{}, &ValidationError{Field: "customer_id", Message: "must not be the nil UUID"}
		}
		id := *in.CustomerID
		out.customerID = &id
	}

	if in.Buyer != nil {
		b, err := normalizeBuyer(*in.Buyer)
		if err != nil {
			return normalizedSaleInput{}, err
		}
		out.buyer = &b
	}

	var err error
	if out.discountBps, err = parseDiscount("", in.DiscountCents, in.DiscountPercent); err != nil {
		return normalizedSaleInput{}, err
	}

	if len(in.Items) == 0 || len(in.Items) > maxSaleItems {
		return normalizedSaleInput{}, &ValidationError{
			Field:   "items",
			Message: fmt.Sprintf("must contain between 1 and %d items", maxSaleItems),
		}
	}
	out.items = make([]normalizedItem, len(in.Items))
	for i, it := range in.Items {
		norm, err := normalizeItem(i, it)
		if err != nil {
			return normalizedSaleInput{}, err
		}
		out.items[i] = norm
	}

	if len(in.Payments) > maxSalePayments {
		return normalizedSaleInput{}, &ValidationError{
			Field:   "payments",
			Message: fmt.Sprintf("must contain at most %d payments", maxSalePayments),
		}
	}
	out.payments = make([]normalizedPayment, len(in.Payments))
	needsCustomer := false
	for i, p := range in.Payments {
		norm, err := normalizePayment(i, p)
		if err != nil {
			return normalizedSaleInput{}, err
		}
		if norm.method == pos.PaymentStoreCredit || norm.method == pos.PaymentOnAccount {
			needsCustomer = true
		}
		out.payments[i] = norm
	}
	if needsCustomer && out.customerID == nil {
		return normalizedSaleInput{}, &ValidationError{
			Field:   "customer_id",
			Message: "is required for store_credit or on_account payments",
		}
	}

	if in.Approval != nil {
		if in.Approval.UserID == uuid.Nil {
			return normalizedSaleInput{}, &ValidationError{Field: "approval.user_id", Message: "must not be the nil UUID"}
		}
		if !isSixDigits(in.Approval.PIN) {
			return normalizedSaleInput{}, &ValidationError{Field: "approval.pin", Message: "must be 6 digits"}
		}
		app := *in.Approval
		out.approval = &app
	}

	return out, nil
}

func normalizeBuyer(in BuyerInput) (normalizedBuyer, error) {
	if !slices.Contains(validBuyerIDTypes, in.IDType) {
		return normalizedBuyer{}, &ValidationError{
			Field:   "buyer.id_type",
			Message: "must be one of: " + strings.Join(validBuyerIDTypes, ", "),
		}
	}
	idNum, err := cleanText("buyer.id_number", in.IDNumber, maxBuyerIDLen)
	if err != nil {
		return normalizedBuyer{}, err
	}
	name, err := cleanText("buyer.name", in.Name, maxBuyerNameLen)
	if err != nil {
		return normalizedBuyer{}, err
	}
	var email *string
	if in.Email != nil {
		e, err := cleanText("buyer.email", *in.Email, maxBuyerEmailLen)
		if err != nil {
			return normalizedBuyer{}, err
		}
		email = &e
	}
	return normalizedBuyer{idType: in.IDType, idNumber: idNum, name: name, email: email}, nil
}

func normalizeItem(idx int, in SaleItemInput) (normalizedItem, error) {
	prefix := fmt.Sprintf("items[%d]", idx)
	if in.PresentationID == uuid.Nil {
		return normalizedItem{}, &ValidationError{Field: prefix + ".presentation_id", Message: "must not be the nil UUID"}
	}
	qtyMilli, err := parseQtyMilli(in.Quantity)
	if err != nil {
		return normalizedItem{}, &ValidationError{Field: prefix + ".quantity", Message: err.Error()}
	}
	discountBps, err := parseDiscount(prefix+".", in.DiscountCents, in.DiscountPercent)
	if err != nil {
		return normalizedItem{}, err
	}
	if len(in.Picks) > maxPicksPerItem {
		return normalizedItem{}, &ValidationError{
			Field:   prefix + ".picks",
			Message: fmt.Sprintf("must contain at most %d picks", maxPicksPerItem),
		}
	}
	var picks []normalizedPick
	if len(in.Picks) > 0 {
		picks = make([]normalizedPick, len(in.Picks))
		seen := make(map[uuid.UUID]bool, len(in.Picks))
		for j, p := range in.Picks {
			pPrefix := fmt.Sprintf("%s.picks[%d]", prefix, j)
			if p.BatchID == uuid.Nil {
				return normalizedItem{}, &ValidationError{Field: pPrefix + ".batch_id", Message: "must not be the nil UUID"}
			}
			if seen[p.BatchID] {
				return normalizedItem{}, &ValidationError{Field: pPrefix + ".batch_id", Message: "duplicate batch_id in picks"}
			}
			seen[p.BatchID] = true
			pQty, err := parseQtyMilli(p.Quantity)
			if err != nil {
				return normalizedItem{}, &ValidationError{Field: pPrefix + ".quantity", Message: err.Error()}
			}
			picks[j] = normalizedPick{BatchID: p.BatchID, QtyMilli: pQty}
		}
	}
	return normalizedItem{
		presentationID: in.PresentationID,
		qtyMilli:       qtyMilli,
		discountCents:  in.DiscountCents,
		discountBps:    discountBps,
		picks:          picks,
	}, nil
}

func normalizePayment(idx int, in PaymentInput) (normalizedPayment, error) {
	prefix := fmt.Sprintf("payments[%d]", idx)
	if !isValidPaymentMethod(in.Method) {
		return normalizedPayment{}, &ValidationError{Field: prefix + ".method", Message: "invalid payment method"}
	}
	if in.AmountCents <= 0 || in.AmountCents > MaxMoneyCents {
		return normalizedPayment{}, &ValidationError{
			Field:   prefix + ".amount_cents",
			Message: fmt.Sprintf("must be between 1 and %d", MaxMoneyCents),
		}
	}

	var tendered, change *int64
	if in.Method == pos.PaymentCash {
		if in.TenderedCents == nil {
			return normalizedPayment{}, &ValidationError{Field: prefix + ".tendered_cents", Message: "is required for cash payments"}
		}
		t := *in.TenderedCents
		if t < in.AmountCents || t > MaxMoneyCents {
			return normalizedPayment{}, &ValidationError{
				Field:   prefix + ".tendered_cents",
				Message: "must be at least amount_cents and within range",
			}
		}
		c := t - in.AmountCents
		tendered = &t
		change = &c
	} else if in.TenderedCents != nil {
		return normalizedPayment{}, &ValidationError{
			Field:   prefix + ".tendered_cents",
			Message: "must be omitted for non-cash payments",
		}
	}

	var refCode *string
	if in.ReferenceCode != nil {
		r, err := cleanText(prefix+".reference_code", *in.ReferenceCode, maxRefCodeLen)
		if err != nil {
			return normalizedPayment{}, err
		}
		refCode = &r
	}
	return normalizedPayment{
		method:        in.Method,
		amountCents:   in.AmountCents,
		tenderedCents: tendered,
		changeCents:   change,
		referenceCode: refCode,
	}, nil
}

func isValidPaymentMethod(m pos.PaymentMethod) bool {
	switch m {
	case pos.PaymentCash, pos.PaymentNequi, pos.PaymentDaviplata, pos.PaymentBreB,
		pos.PaymentBankTransfer, pos.PaymentDebitCard, pos.PaymentCreditCard,
		pos.PaymentStoreCredit, pos.PaymentOnAccount:
		return true
	default:
		return false
	}
}

func cleanText(field, raw string, maxLen int) (string, error) {
	s := strings.TrimSpace(raw)
	switch {
	case s == "":
		return "", &ValidationError{Field: field, Message: "must not be blank"}
	case utf8.RuneCountInString(s) > maxLen:
		return "", &ValidationError{Field: field, Message: fmt.Sprintf("must have at most %d characters", maxLen)}
	case !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl):
		return "", &ValidationError{Field: field, Message: "must not contain control characters"}
	}
	return s, nil
}

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := range 6 {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func validateOccurredAt(norm normalizedSaleInput, now time.Time) error {
	if !norm.hasClientOccurredAt {
		return nil
	}
	if norm.occurredAt.After(now.UTC().Add(maxFutureSkew)) {
		return &ValidationError{Field: "occurred_at", Message: "must not be more than 5 minutes in the future"}
	}
	if norm.occurredAt.Before(now.UTC().Add(-maxPastAge)) {
		return &ValidationError{Field: "occurred_at", Message: "must not be older than 30 days"}
	}
	return nil
}

// CreateSale atomically registers a POS sale, deducts stock from the kardex,
// and returns (detail, true, nil) when a new sale is created or
// (detail, false, nil) on an idempotent retry with the same client_sale_id and
// request payload.
func CreateSale(ctx context.Context, db database.Beginner, in CreateSaleInput) (SaleDetail, bool, error) {
	return createSaleAt(ctx, db, in, time.Now())
}

func createSaleAt(ctx context.Context, db database.Beginner, in CreateSaleInput, now time.Time) (SaleDetail, bool, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil {
		return SaleDetail{}, false, ErrNoPrincipal
	}

	// 1. Validate shape and normalize all fields before touching PIN or DB.
	norm, err := normalizeInput(in, now)
	if err != nil {
		return SaleDetail{}, false, err
	}
	reqHash, err := computeRequestHash(norm)
	if err != nil {
		return SaleDetail{}, false, err
	}

	// 2. Fast-path idempotency check (read-only) before time-window or PIN checks
	// so delayed offline retries still receive the stored sale.
	if existing, found, err := loadSaleByClientSaleID(ctx, db, principal.TenantID, norm.clientSaleID, reqHash); err != nil {
		return SaleDetail{}, false, err
	} else if found {
		return existing, false, nil
	}

	if err := validateOccurredAt(norm, now); err != nil {
		return SaleDetail{}, false, err
	}

	// 3. Verify supervisor PIN BEFORE opening the business transaction so wrong
	// PIN attempts survive any rollback.
	var approval *auth.Approval
	if norm.approval != nil {
		approved, err := auth.ApproveByPIN(ctx, db, principal.TenantID, norm.approval.UserID, norm.approval.PIN)
		if err != nil {
			return SaleDetail{}, false, err
		}
		approval = &approved
	}

	// 4. Single ACID transaction.
	var detail SaleDetail
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)

		session, err := q.LockCashSessionForMovement(ctx, store.LockCashSessionForMovementParams{
			TenantID: principal.TenantID,
			ID:       norm.sessionID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSessionNotFound
		}
		if err != nil {
			return fmt.Errorf("sales: lock cash session: %w", err)
		}
		if session.ClosedAt != nil {
			return errSessionClosedCheck
		}

		reg, err := q.GetCashRegister(ctx, store.GetCashRegisterParams{
			TenantID: principal.TenantID,
			ID:       session.RegisterID,
		})
		if err != nil {
			return fmt.Errorf("sales: load cash register: %w", err)
		}

		var authorizedBy *uuid.UUID
		if approval != nil {
			supervisorID, err := approval.Confirm(ctx, tx)
			if err != nil {
				return err
			}
			authorizedBy = &supervisorID
		}

		if norm.customerID != nil {
			if _, err := q.LockCustomerForSale(ctx, store.LockCustomerForSaleParams{
				TenantID: principal.TenantID,
				ID:       *norm.customerID,
			}); errors.Is(err, pgx.ErrNoRows) {
				return ErrCustomerNotFound
			} else if err != nil {
				return fmt.Errorf("sales: lock customer: %w", err)
			}
		}

		profile, err := fiscal.ProfileOn(ctx, tx, principal.TenantID, fiscal.DateOf(norm.occurredAt))
		if err != nil {
			return err
		}

		// Load all referenced presentations in one query.
		presIDs := uniquePresentationIDs(norm.items)
		presRows, err := q.ListPresentationsForSale(ctx, store.ListPresentationsForSaleParams{
			TenantID:        principal.TenantID,
			PresentationIds: presIDs,
		})
		if err != nil {
			return fmt.Errorf("sales: list presentations: %w", err)
		}
		presByID := make(map[uuid.UUID]store.ListPresentationsForSaleRow, len(presRows))
		for _, r := range presRows {
			presByID[r.PresentationID] = r
		}

		type preparedLine struct {
			pres         store.ListPresentationsForSaleRow
			qtyMilli     int64
			baseQtyMilli int64
			discount     int64
			picks        []inventory.BatchPick
		}
		prepared := make([]preparedLine, len(norm.items))
		posLines := make([]pos.LineInput, len(norm.items))
		saleLines := make([]inventory.SaleLine, len(norm.items))

		for i, it := range norm.items {
			pres, ok := presByID[it.presentationID]
			if !ok {
				return ErrPresentationNotFound
			}
			if !pres.PresentationIsActive || !pres.ProductIsActive {
				return &InactivePresentationError{Line: i}
			}
			factorMilli, err := fromNumeric(pres.ConversionFactor, qtyExp)
			if err != nil {
				return fmt.Errorf("sales: item %d conversion_factor: %w", i, err)
			}
			baseQtyMilli, err := computeBaseQtyMilli(it.qtyMilli, factorMilli)
			if err != nil {
				return &ValidationError{Field: fmt.Sprintf("items[%d].quantity", i), Message: err.Error()}
			}
			taxRateBps, err := fromNumeric(pres.TaxRate, 2)
			if err != nil {
				return fmt.Errorf("sales: item %d tax_rate: %w", i, err)
			}

			gross, err := pos.LineAmountCents(it.qtyMilli, pres.SalePriceCents)
			if err != nil {
				if errors.Is(err, pos.ErrAmountOverflow) {
					return &ValidationError{
						Field:   fmt.Sprintf("items[%d].quantity", i),
						Message: "line amount exceeds maximum supported value",
					}
				}
				return fmt.Errorf("sales: item %d gross: %w", i, err)
			}
			discountCents := it.discountCents
			if it.discountBps > 0 {
				if discountCents, err = pos.PercentCents(gross, it.discountBps); err != nil {
					return fmt.Errorf("sales: item %d discount: %w", i, err)
				}
			}
			if it.discountBps > 0 && discountCents > MaxMoneyCents {
				return &ValidationError{
					Field:   fmt.Sprintf("items[%d].quantity", i),
					Message: "line discount exceeds maximum supported value",
				}
			}
			if discountCents > gross {
				return &ValidationError{
					Field:   fmt.Sprintf("items[%d].discount_cents", i),
					Message: "discount exceeds line amount",
				}
			}

			var invPicks []inventory.BatchPick
			if len(it.picks) > 0 {
				invPicks = make([]inventory.BatchPick, len(it.picks))
				var pickSum int64
				for j, p := range it.picks {
					if p.QtyMilli > math.MaxInt64-pickSum {
						return &ValidationError{
							Field:   fmt.Sprintf("items[%d].picks", i),
							Message: "pick quantities overflow",
						}
					}
					pickSum += p.QtyMilli
					invPicks[j] = inventory.BatchPick{BatchID: p.BatchID, QtyMilli: p.QtyMilli}
				}
				if pickSum != baseQtyMilli {
					return &ValidationError{
						Field:   fmt.Sprintf("items[%d].picks", i),
						Message: "pick quantities must add up to the line base_quantity",
					}
				}
			}

			prepared[i] = preparedLine{
				pres:         pres,
				qtyMilli:     it.qtyMilli,
				baseQtyMilli: baseQtyMilli,
				discount:     discountCents,
				picks:        invPicks,
			}
			posLines[i] = pos.LineInput{
				QtyMilli:         it.qtyMilli,
				UnitPriceCents:   pres.SalePriceCents,
				TaxType:          pos.TaxType(pres.TaxType),
				TaxRateBps:       taxRateBps,
				PriceIncludesTax: pres.PriceIncludesTax,
				DiscountCents:    discountCents,
			}
			saleLines[i] = inventory.SaleLine{
				LocationID: reg.LocationID,
				ProductID:  pres.ProductID,
				QtyMilli:   baseQtyMilli,
				Picks:      invPicks,
			}
		}

		regime := pos.TaxRegime(profile.TaxRegime)
		saleDiscountCents := norm.discountCents
		if norm.discountBps > 0 {
			saleDiscountCents, err = pos.SalePercentCents(posLines, norm.discountBps)
		}
		var totals pos.SaleTotals
		if err == nil {
			totals, err = pos.CalculateDiscountedSale(regime, posLines, saleDiscountCents)
		}
		if err != nil {
			if errors.Is(err, pos.ErrDiscountTooLarge) {
				return ErrDiscountTooLarge
			}
			if errors.Is(err, pos.ErrAmountOverflow) {
				return &ValidationError{
					Field:   "items",
					Message: "sale amounts exceed maximum supported value",
				}
			}
			return fmt.Errorf("sales: calculate pricing: %w", err)
		}
		if totals.SubtotalCents > MaxMoneyCents || totals.TotalCents > MaxMoneyCents || saleDiscountCents > MaxMoneyCents {
			return &ValidationError{
				Field:   "items",
				Message: fmt.Sprintf("sale total and discount must not exceed %d", MaxMoneyCents),
			}
		}

		if norm.totalCents != nil && *norm.totalCents != totals.TotalCents {
			return &TotalMismatchError{TotalCents: totals.TotalCents}
		}

		posPayments := make([]pos.PaymentInput, len(norm.payments))
		for i, p := range norm.payments {
			posPayments[i] = pos.PaymentInput{Method: p.method, AmountCents: p.amountCents}
		}
		paySummary, err := pos.ValidatePayments(totals.TotalCents, posPayments)
		if err != nil {
			if errors.Is(err, pos.ErrPaymentMismatch) || errors.Is(err, pos.ErrEmptyPayments) {
				return ErrPaymentMismatch
			}
			if errors.Is(err, pos.ErrAmountOverflow) {
				return &ValidationError{
					Field:   "payments",
					Message: "payment amounts exceed maximum supported value",
				}
			}
			return fmt.Errorf("sales: validate payments: %w", err)
		}
		if totals.TotalCents+paySummary.CashRoundingCents > MaxMoneyCents {
			return &ValidationError{
				Field:   "items",
				Message: fmt.Sprintf("sale total with cash rounding must not exceed %d", MaxMoneyCents),
			}
		}

		// Take sale_number inside the tx; rolled back cleanly if CreateSale hits
		// ON CONFLICT DO NOTHING or any downstream step fails.
		saleNumber, err := q.NextSaleNumber(ctx, principal.TenantID)
		if err != nil {
			return fmt.Errorf("sales: next sale number: %w", err)
		}

		saleParams := store.CreateSaleParams{
			TenantID:          principal.TenantID,
			ID:                uuid.New(),
			ClientSaleID:      norm.clientSaleID,
			RequestHash:       reqHash,
			SaleNumber:        saleNumber,
			LocationID:        reg.LocationID,
			RegisterID:        reg.ID,
			SessionID:         session.ID,
			FiscalProfileID:   profile.ID,
			CustomerID:        norm.customerID,
			SubtotalCents:     totals.SubtotalCents,
			TaxTotalCents:     totals.TaxTotalCents,
			TotalCents:        totals.TotalCents,
			DiscountCents:     saleDiscountCents,
			CashRoundingCents: paySummary.CashRoundingCents,
			OccurredAt:        norm.occurredAt,
			CreatedBy:         principal.UserID,
			AuthorizedBy:      authorizedBy,
			LineCount:         int32(len(prepared)), //nolint:gosec // G115: len(prepared) <= maxSaleItems (200).
		}
		if norm.buyer != nil {
			saleParams.BuyerIDType = &norm.buyer.idType
			saleParams.BuyerIDNumber = &norm.buyer.idNumber
			saleParams.BuyerName = &norm.buyer.name
			saleParams.BuyerEmail = norm.buyer.email
		}

		saleRow, err := q.CreateSale(ctx, saleParams)
		if errors.Is(err, pgx.ErrNoRows) {
			return errConcurrentDuplicate
		}
		if err != nil {
			return fmt.Errorf("sales: create sale: %w", err)
		}

		// Deduct stock for the entire cart in a single SellStock call.
		allocs, err := inventory.SellStock(ctx, tx, saleRow.ID, saleLines)
		if err != nil {
			if errors.Is(err, inventory.ErrInvalidMovement) {
				return &ValidationError{
					Field:   "items",
					Message: "stock balance exceeds supported range",
				}
			}
			return err
		}

		// After every other check, so a supervisor is only called for a sale that
		// is otherwise right.
		if err := checkDiscountLimit(ctx, q, principal, approval != nil, posLines, totals); err != nil {
			return err
		}

		type pricedAlloc struct {
			alloc     inventory.SaleAllocation
			cogsCents int64
		}
		allocsByLine := make([][]pricedAlloc, len(prepared))
		itemCogs := make([]int64, len(prepared))
		for _, a := range allocs {
			cogs, err := computeAllocCogsCents(a.QtyMilli, a.UnitCostMicros)
			if err != nil {
				return err
			}
			if cogs > math.MaxInt64-itemCogs[a.Line] {
				return errors.New("sales: item COGS overflow")
			}
			itemCogs[a.Line] += cogs
			allocsByLine[a.Line] = append(allocsByLine[a.Line], pricedAlloc{alloc: a, cogsCents: cogs})
		}

		for i, pl := range prepared {
			lt := totals.Lines[i]
			itemRow, err := q.CreateSaleItem(ctx, store.CreateSaleItemParams{
				TenantID:          principal.TenantID,
				SaleID:            saleRow.ID,
				LineNumber:        int32(i + 1), //nolint:gosec // G115: i < maxSaleItems (200).
				ProductID:         pl.pres.ProductID,
				PresentationID:    pl.pres.PresentationID,
				ProductName:       pl.pres.ProductName,
				PresentationName:  pl.pres.PresentationName,
				ConversionFactor:  pl.pres.ConversionFactor,
				Quantity:          toNumeric(pl.qtyMilli, qtyExp),
				BaseQuantity:      toNumeric(pl.baseQtyMilli, qtyExp),
				ListPriceCents:    pl.pres.SalePriceCents,
				PriceIncludesTax:  pl.pres.PriceIncludesTax,
				DiscountCents:     pl.discount,
				SaleDiscountCents: lt.SaleDiscountCents,
				TaxType:           string(lt.TaxType),
				TaxBaseCents:      lt.TaxBaseCents,
				TaxAmountCents:    lt.TaxAmountCents,
				LineTotalCents:    lt.LineTotalCents,
				CogsCents:         itemCogs[i],
			})
			if err != nil {
				return fmt.Errorf("sales: create sale item %d: %w", i, err)
			}

			charged := pos.ChargedTaxes(regime, lt)
			for j, ct := range charged {
				base := ct.BaseCents
				if _, err := q.CreateSaleItemTax(ctx, store.CreateSaleItemTaxParams{
					TenantID:    principal.TenantID,
					SaleItemID:  itemRow.ID,
					TaxCode:     ct.Code,
					BaseCents:   &base,
					Rate:        toNumeric(ct.RateBps*10, 3),
					AmountCents: ct.AmountCents,
				}); err != nil {
					return fmt.Errorf("sales: create sale item %d tax %d: %w", i, j, err)
				}
			}

			for j, pa := range allocsByLine[i] {
				if _, err := q.CreateSaleItemAllocation(ctx, store.CreateSaleItemAllocationParams{
					TenantID:     principal.TenantID,
					SaleItemID:   itemRow.ID,
					ProductID:    pl.pres.ProductID,
					BatchID:      pa.alloc.BatchID,
					MovementID:   pa.alloc.MovementID,
					BaseQuantity: toNumeric(pa.alloc.QtyMilli, qtyExp),
					CogsCents:    pa.cogsCents,
				}); err != nil {
					return fmt.Errorf("sales: create sale item %d allocation %d: %w", i, j, err)
				}
			}
		}

		for i, p := range norm.payments {
			if _, err := q.CreateSalePayment(ctx, store.CreateSalePaymentParams{
				TenantID:      principal.TenantID,
				SaleID:        saleRow.ID,
				Method:        string(p.method),
				AmountCents:   p.amountCents,
				TenderedCents: p.tenderedCents,
				ChangeCents:   p.changeCents,
				ReferenceCode: p.referenceCode,
			}); err != nil {
				return fmt.Errorf("sales: create sale payment %d: %w", i, err)
			}
		}

		// Reload children with the canonical query ordering so 201, 200 replay,
		// and GET /sales/{id} return identical child ordering.
		detail, err = loadSaleChildren(ctx, q, saleRow)
		return err
	})

	if err != nil {
		if ctx.Err() == nil {
			existing, found, loadErr := loadSaleByClientSaleID(ctx, db, principal.TenantID, norm.clientSaleID, reqHash)
			if loadErr != nil {
				return SaleDetail{}, false, loadErr
			}
			if found {
				return existing, false, nil
			}
		}
		switch {
		case errors.Is(err, errConcurrentDuplicate):
			return SaleDetail{}, false, fmt.Errorf("sales: concurrent duplicate sale %s disappeared", norm.clientSaleID)
		case errors.Is(err, errSessionClosedCheck):
			return SaleDetail{}, false, ErrSessionClosed
		default:
			return SaleDetail{}, false, err
		}
	}
	return detail, true, nil
}

// GetSale loads a complete sale by ID inside the given tenant. When createdBy is
// set, a sale recorded by anyone else is ErrNotFound, so its existence does not
// show; it must be set to a cashier's own ID.
func GetSale(ctx context.Context, db database.Beginner, tenantID, saleID uuid.UUID, createdBy *uuid.UUID) (SaleDetail, error) {
	var detail SaleDetail
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		saleRow, err := q.GetSale(ctx, store.GetSaleParams{TenantID: tenantID, ID: saleID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("sales: get sale: %w", err)
		}
		if createdBy != nil && saleRow.CreatedBy != *createdBy {
			return ErrNotFound
		}
		detail, err = loadSaleChildren(ctx, q, saleRow)
		return err
	})
	return detail, err
}

func loadSaleByClientSaleID(
	ctx context.Context,
	db database.Beginner,
	tenantID, clientSaleID uuid.UUID,
	reqHash []byte,
) (SaleDetail, bool, error) {
	var (
		detail SaleDetail
		found  bool
	)
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		saleRow, err := q.GetSaleByClientSaleID(ctx, store.GetSaleByClientSaleIDParams{
			TenantID:     tenantID,
			ClientSaleID: clientSaleID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("sales: lookup client_sale_id: %w", err)
		}
		if !bytes.Equal(saleRow.RequestHash, reqHash) {
			return &IdempotencyConflictError{SaleID: saleRow.ID, SaleNumber: saleRow.SaleNumber}
		}
		detail, err = loadSaleChildren(ctx, q, saleRow)
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	return detail, found, err
}

func loadSaleChildren(ctx context.Context, q *store.Queries, saleRow store.Sale) (SaleDetail, error) {
	items, err := q.ListSaleItems(ctx, store.ListSaleItemsParams{
		TenantID: saleRow.TenantID,
		SaleID:   saleRow.ID,
	})
	if err != nil {
		return SaleDetail{}, fmt.Errorf("sales: list items: %w", err)
	}
	taxes, err := q.ListSaleItemTaxes(ctx, store.ListSaleItemTaxesParams{
		TenantID: saleRow.TenantID,
		SaleID:   saleRow.ID,
	})
	if err != nil {
		return SaleDetail{}, fmt.Errorf("sales: list item taxes: %w", err)
	}
	allocs, err := q.ListSaleItemAllocations(ctx, store.ListSaleItemAllocationsParams{
		TenantID: saleRow.TenantID,
		SaleID:   saleRow.ID,
	})
	if err != nil {
		return SaleDetail{}, fmt.Errorf("sales: list item allocations: %w", err)
	}
	payments, err := q.ListSalePayments(ctx, store.ListSalePaymentsParams{
		TenantID: saleRow.TenantID,
		SaleID:   saleRow.ID,
	})
	if err != nil {
		return SaleDetail{}, fmt.Errorf("sales: list payments: %w", err)
	}

	profile, err := q.GetFiscalProfile(ctx, store.GetFiscalProfileParams{
		TenantID: saleRow.TenantID,
		ID:       saleRow.FiscalProfileID,
	})
	if err != nil {
		return SaleDetail{}, fmt.Errorf("sales: get fiscal profile: %w", err)
	}

	taxesByItem := make(map[uuid.UUID][]store.SaleItemTax, len(items))
	for _, t := range taxes {
		taxesByItem[t.SaleItemID] = append(taxesByItem[t.SaleItemID], t)
	}
	allocsByItem := make(map[uuid.UUID][]store.SaleItemAllocation, len(items))
	for _, a := range allocs {
		allocsByItem[a.SaleItemID] = append(allocsByItem[a.SaleItemID], a)
	}

	itemDetails := make([]SaleItemDetail, len(items))
	for i, it := range items {
		itemDetails[i], err = buildItemDetail(it, taxesByItem[it.ID], allocsByItem[it.ID])
		if err != nil {
			return SaleDetail{}, err
		}
	}
	paymentDetails := make([]SalePaymentDetail, len(payments))
	for i, p := range payments {
		paymentDetails[i] = paymentFromStore(p)
	}
	return saleDetailFromParts(saleRow, profile, itemDetails, paymentDetails), nil
}

func buildItemDetail(
	it store.SaleItem,
	taxes []store.SaleItemTax,
	allocs []store.SaleItemAllocation,
) (SaleItemDetail, error) {
	convFactor, err := formatNumeric(it.ConversionFactor, int(qtyExp))
	if err != nil {
		return SaleItemDetail{}, fmt.Errorf("sales: format conversion_factor: %w", err)
	}
	qty, err := formatNumeric(it.Quantity, int(qtyExp))
	if err != nil {
		return SaleItemDetail{}, fmt.Errorf("sales: format quantity: %w", err)
	}
	baseQty, err := formatNumeric(it.BaseQuantity, int(qtyExp))
	if err != nil {
		return SaleItemDetail{}, fmt.Errorf("sales: format base_quantity: %w", err)
	}

	taxDetails := make([]SaleItemTaxDetail, len(taxes))
	for i, t := range taxes {
		var rate *string
		if t.Rate.Valid {
			r, err := formatNumeric(t.Rate, int(qtyExp))
			if err != nil {
				return SaleItemDetail{}, fmt.Errorf("sales: format tax rate: %w", err)
			}
			rate = &r
		}
		taxDetails[i] = SaleItemTaxDetail{
			ID:               t.ID,
			TaxCode:          t.TaxCode,
			BaseCents:        t.BaseCents,
			Rate:             rate,
			FixedAmountCents: t.FixedAmountCents,
			AmountCents:      t.AmountCents,
		}
	}

	allocDetails := make([]SaleItemAllocationDetail, len(allocs))
	for i, a := range allocs {
		aq, err := formatNumeric(a.BaseQuantity, int(qtyExp))
		if err != nil {
			return SaleItemDetail{}, fmt.Errorf("sales: format allocation base_quantity: %w", err)
		}
		allocDetails[i] = SaleItemAllocationDetail{
			ID:           a.ID,
			ProductID:    a.ProductID,
			BatchID:      a.BatchID,
			MovementID:   a.MovementID,
			BaseQuantity: aq,
			CogsCents:    a.CogsCents,
		}
	}

	return SaleItemDetail{
		ID:                it.ID,
		LineNumber:        it.LineNumber,
		ProductID:         it.ProductID,
		PresentationID:    it.PresentationID,
		ProductName:       it.ProductName,
		PresentationName:  it.PresentationName,
		ConversionFactor:  convFactor,
		Quantity:          qty,
		BaseQuantity:      baseQty,
		ListPriceCents:    it.ListPriceCents,
		PriceIncludesTax:  it.PriceIncludesTax,
		DiscountCents:     it.DiscountCents,
		SaleDiscountCents: it.SaleDiscountCents,
		TaxType:           it.TaxType,
		TaxBaseCents:      it.TaxBaseCents,
		TaxAmountCents:    it.TaxAmountCents,
		LineTotalCents:    it.LineTotalCents,
		CogsCents:         it.CogsCents,
		CreatedAt:         it.CreatedAt,
		Taxes:             taxDetails,
		Allocations:       allocDetails,
	}, nil
}

func paymentFromStore(p store.SalePayment) SalePaymentDetail {
	return SalePaymentDetail{
		ID:            p.ID,
		Method:        p.Method,
		AmountCents:   p.AmountCents,
		TenderedCents: p.TenderedCents,
		ChangeCents:   p.ChangeCents,
		ReferenceCode: p.ReferenceCode,
		CreatedAt:     p.CreatedAt,
	}
}

func saleDetailFromParts(
	s store.Sale,
	profile store.TenantFiscalProfile,
	items []SaleItemDetail,
	payments []SalePaymentDetail,
) SaleDetail {
	return SaleDetail{
		ID:                s.ID,
		ClientSaleID:      s.ClientSaleID,
		SaleNumber:        s.SaleNumber,
		LocationID:        s.LocationID,
		RegisterID:        s.RegisterID,
		SessionID:         s.SessionID,
		FiscalProfileID:   s.FiscalProfileID,
		CustomerID:        s.CustomerID,
		BuyerIDType:       s.BuyerIDType,
		BuyerIDNumber:     s.BuyerIDNumber,
		BuyerName:         s.BuyerName,
		BuyerEmail:        s.BuyerEmail,
		SubtotalCents:     s.SubtotalCents,
		TaxTotalCents:     s.TaxTotalCents,
		TotalCents:        s.TotalCents,
		DiscountCents:     s.DiscountCents,
		CashRoundingCents: s.CashRoundingCents,
		LineCount:         s.LineCount,
		OccurredAt:        s.OccurredAt,
		ReceivedAt:        s.ReceivedAt,
		CreatedBy:         s.CreatedBy,
		AuthorizedBy:      s.AuthorizedBy,
		CashierName:       s.CashierName,
		RegisterCode:      s.RegisterCode,
		Seller: Seller{
			LegalName:         profile.LegalName,
			DocumentType:      profile.DocumentType,
			DocumentNumber:    profile.DocumentNumber,
			VerificationDigit: profile.VerificationDigit,
			TaxRegime:         profile.TaxRegime,
			IsSimpleRegime:    profile.IsSimpleRegime,
		},
		Items:    items,
		Payments: payments,
	}
}

func uniquePresentationIDs(items []normalizedItem) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	seen := make(map[uuid.UUID]bool, len(items))
	for _, it := range items {
		if !seen[it.presentationID] {
			seen[it.presentationID] = true
			ids = append(ids, it.presentationID)
		}
	}
	return ids
}
