package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

// CashSessionInfoFields identify a session. Cashiers read them, so they must
// never include the expected cash or anything that reveals it.
type CashSessionInfoFields struct {
	ID               uuid.UUID  `json:"id" doc:"Cash session ID."`
	RegisterID       uuid.UUID  `json:"register_id" doc:"Cash register ID."`
	RegisterCode     string     `json:"register_code" doc:"Short code of the register."`
	RegisterName     string     `json:"register_name" doc:"Display name of the register."`
	OpenedAt         time.Time  `json:"opened_at" doc:"Opening timestamp."`
	OpenedByName     string     `json:"opened_by_name" doc:"Full name of the user that opened it."`
	ClosedAt         *time.Time `json:"closed_at" doc:"Closing timestamp, or null while it is open."`
	ClosedByName     *string    `json:"closed_by_name" doc:"Full name of the user that closed it, or null while it is open."`
	CountedCashCents *int64     `json:"counted_cash_cents" doc:"Cash counted at closing in minor units (cents), or null while it is open."`
}

// CashSessionBody is a session with its result, for owners and admins.
type CashSessionBody struct {
	CashSessionInfoFields
	OpeningCashCents  int64  `json:"opening_cash_cents" doc:"Cash at opening in minor units (cents)."`
	ExpectedCashCents *int64 `json:"expected_cash_cents" doc:"Cash that should be in the drawer at closing, or null while it is open."`
	DiscrepancyCents  *int64 `json:"discrepancy_cents" doc:"Counted minus expected: negative when cash is missing. Null while it is open."`
}

// PaymentTotalBody adds up one payment method.
type PaymentTotalBody struct {
	Method       string `json:"method" enum:"cash,nequi,daviplata,bre_b,bank_transfer,debit_card,credit_card,store_credit,on_account" doc:"Payment method."`
	PaymentCount int64  `json:"payment_count" doc:"Number of payments."`
	TotalCents   int64  `json:"total_cents" doc:"Amount in minor units (cents)."`
}

// CashSessionNoteBody explains a closed session.
type CashSessionNoteBody struct {
	ID            uuid.UUID `json:"id" doc:"Note ID."`
	Note          string    `json:"note" doc:"Explanation."`
	CreatedByName string    `json:"created_by_name" doc:"Full name of its author."`
	CreatedAt     time.Time `json:"created_at" doc:"Creation timestamp."`
}

// CashTotalsBody explains the expected cash.
type CashTotalsBody struct {
	OpeningCents  int64 `json:"opening_cents" doc:"Cash at opening."`
	SalesCents    int64 `json:"sales_cents" doc:"Cash received for sales, without the change."`
	InCents       int64 `json:"in_cents" doc:"Cash added by hand."`
	OutCents      int64 `json:"out_cents" doc:"Cash withdrawn."`
	RefundCents   int64 `json:"refund_cents" doc:"Cash given back for returns, also of sales of other sessions."`
	ExpectedCents int64 `json:"expected_cents" doc:"opening + sales + in - out - refund. While the session is open, the cash that should be in the drawer now."`
}

// SessionSalesBody adds up the sales of a session.
type SessionSalesBody struct {
	SaleCount         int64 `json:"sale_count" doc:"Number of sales."`
	TotalCents        int64 `json:"total_cents" doc:"Sales total with tax, before cash rounding."`
	CashRoundingCents int64 `json:"cash_rounding_cents" doc:"Signed total of the rounding to $50 COP."`
	DiscountCents     int64 `json:"discount_cents" doc:"Discounts on lines and on whole sales."`
}

// DigitalPaymentBody is a payment to check against the bank or the wallet.
type DigitalPaymentBody struct {
	ID            uuid.UUID `json:"id" doc:"Payment ID."`
	SaleID        uuid.UUID `json:"sale_id" doc:"Sale ID."`
	SaleNumber    int64     `json:"sale_number" doc:"Internal sale number."`
	OccurredAt    time.Time `json:"occurred_at" doc:"When the sale was made."`
	Method        string    `json:"method" enum:"nequi,daviplata,bre_b,bank_transfer,debit_card,credit_card" doc:"Payment method."`
	AmountCents   int64     `json:"amount_cents" doc:"Amount in minor units (cents)."`
	ReferenceCode *string   `json:"reference_code" doc:"Transaction reference, or null when none was recorded."`
}

// SessionMovementBody is a cash movement of a session report.
type SessionMovementBody struct {
	ID               uuid.UUID `json:"id" doc:"Movement ID."`
	MovementType     string    `json:"movement_type" enum:"cash_in,cash_out" doc:"Whether the cash went in or out."`
	AmountCents      int64     `json:"amount_cents" doc:"Amount in minor units (cents)."`
	Reason           string    `json:"reason" doc:"Why the cash moved."`
	CreatedByName    string    `json:"created_by_name" doc:"Full name of the user that recorded it."`
	AuthorizedByName *string   `json:"authorized_by_name" doc:"Full name of the supervisor that approved it, or null."`
	CreatedAt        time.Time `json:"created_at" doc:"Creation timestamp."`
}

// CashSessionListOutput is a page of sessions.
type CashSessionListOutput struct {
	Body struct {
		Items []CashSessionBody `json:"items" nullable:"false" doc:"Sessions, newest first."`
		Total int64             `json:"total" doc:"Total sessions matching the filter."`
	}
}

// CashSessionReportOutput is everything about a session.
type CashSessionReportOutput struct {
	Body struct {
		Session         CashSessionBody       `json:"session" doc:"The session with its result."`
		Cash            CashTotalsBody        `json:"cash" doc:"Where the expected cash comes from, in minor units (cents)."`
		Sales           SessionSalesBody      `json:"sales" doc:"Sales totals in minor units (cents)."`
		Payments        []PaymentTotalBody    `json:"payments" nullable:"false" doc:"Totals by payment method, including cash."`
		Refunds         []PaymentTotalBody    `json:"refunds" nullable:"false" doc:"Money given back in this session by method, including cash."`
		DigitalPayments []DigitalPaymentBody  `json:"digital_payments" nullable:"false" doc:"Payments to check by reference, by method and sale."`
		Movements       []SessionMovementBody `json:"movements" nullable:"false" doc:"Cash in and out by hand, oldest first."`
		Notes           []CashSessionNoteBody `json:"notes" nullable:"false" doc:"Explanations, oldest first."`
	}
}

// CashClosingOutput is the answer to a closing, the same for every role. It
// must never include the expected cash or anything that reveals it.
type CashClosingOutput struct {
	Body struct {
		CashSessionInfoFields
		Payments []PaymentTotalBody `json:"payments" nullable:"false" doc:"Totals by payment method, without cash."`
		Refunds  []PaymentTotalBody `json:"refunds" nullable:"false" doc:"Money given back by method, without cash."`
	}
}

// CashSessionNoteOutput wraps a single note.
type CashSessionNoteOutput struct {
	Body CashSessionNoteBody
}

type depositCashInput struct {
	ID   uuid.UUID `path:"id" doc:"Cash session ID."`
	Body struct {
		ID          uuid.UUID `json:"id" doc:"Movement ID, a UUID generated by the client. Repeating it returns 409 instead of moving the cash twice."`
		AmountCents int64     `json:"amount_cents" minimum:"1" maximum:"100000000000" doc:"Cash put in the drawer, in minor units (cents)."`
		Reason      string    `json:"reason" minLength:"1" maxLength:"200" doc:"Where the cash comes from."`
	}
}

type closeCashSessionInput struct {
	ID   uuid.UUID `path:"id" doc:"Cash session ID."`
	Body struct {
		CountedCashCents int64   `json:"counted_cash_cents" minimum:"0" maximum:"100000000000" doc:"Cash counted in the drawer, in minor units (cents). It cannot be changed later."`
		Note             *string `json:"note,omitempty" minLength:"1" maxLength:"500" doc:"Optional explanation."`
	}
}

type addCashSessionNoteInput struct {
	ID   uuid.UUID `path:"id" doc:"Cash session ID."`
	Body struct {
		Note string `json:"note" minLength:"1" maxLength:"500" doc:"Explanation. It cannot be changed later."`
	}
}

type listCashSessionsInput struct {
	RegisterID string `query:"register_id" format:"uuid" doc:"Filter by cash register UUID."`
	Limit      int32  `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset     int32  `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

type cashSessionIDInput struct {
	ID uuid.UUID `path:"id" doc:"Cash session ID."`
}

func registerCashClosing(api huma.API, db database.Beginner) {
	managers := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	registerStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier)
	tags := []string{"Cash"}

	huma.Register(api, huma.Operation{
		OperationID:   "deposit-cash",
		Method:        http.MethodPost,
		Path:          "/cash-sessions/{id}/deposits",
		Summary:       "Put cash in an open session",
		Description:   "Such as change brought from the bank. A closed session returns 409, and so does a repeated ID, with an error at body.id.",
		Tags:          tags,
		Security:      registerStaff,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *depositCashInput) (*CashMovementOutput, error) {
		return cashMovementOutput(cash.PutIn(ctx, db, input.ID, cash.Deposit(input.Body)))
	})

	huma.Register(api, huma.Operation{
		OperationID: "close-cash-session",
		Method:      http.MethodPost,
		Path:        "/cash-sessions/{id}/close",
		Summary:     "Close a session with a blind count",
		Description: "Records the counted cash without telling anyone how much was expected; owners and admins read that in GET /cash-sessions/{id}. The count is final: the same user repeating it gets the same answer, and anything else returns 409.",
		Tags:        tags,
		Security:    registerStaff,
	}, func(ctx context.Context, input *closeCashSessionInput) (*CashClosingOutput, error) {
		closing, err := cash.Close(ctx, db, input.ID, cash.Count{CashCents: input.Body.CountedCashCents, Note: input.Body.Note})
		if err != nil {
			return nil, mapCashError(err)
		}
		out := &CashClosingOutput{}
		out.Body.CashSessionInfoFields = CashSessionInfoFields(closing.Session)
		out.Body.Payments = paymentTotals(closing.Payments)
		out.Body.Refunds = paymentTotals(closing.Refunds)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-cash-sessions",
		Method:      http.MethodGet,
		Path:        "/cash-sessions",
		Summary:     "List cash sessions",
		Tags:        tags,
		Security:    managers,
	}, func(ctx context.Context, input *listCashSessionsInput) (*CashSessionListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		registerID, err := parseOptionalQueryUUID("query.register_id", input.RegisterID)
		if err != nil {
			return nil, err
		}
		page, err := cash.ListSessions(ctx, db, p.TenantID, registerID, input.Limit, input.Offset)
		if err != nil {
			return nil, mapCashError(err)
		}
		out := &CashSessionListOutput{}
		out.Body.Total = page.Total
		out.Body.Items = make([]CashSessionBody, len(page.Items))
		for i, s := range page.Items {
			out.Body.Items[i] = cashSessionToBody(s)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-cash-session",
		Method:      http.MethodGet,
		Path:        "/cash-sessions/{id}",
		Summary:     "Get the report of a session",
		Description: "Also works while the session is open, with the totals so far.",
		Tags:        tags,
		Security:    managers,
	}, func(ctx context.Context, input *cashSessionIDInput) (*CashSessionReportOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		report, err := cash.GetReport(ctx, db, p.TenantID, input.ID)
		if err != nil {
			return nil, mapCashError(err)
		}
		return cashReportOutput(report), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "add-cash-session-note",
		Method:        http.MethodPost,
		Path:          "/cash-sessions/{id}/notes",
		Summary:       "Explain a closed session",
		Description:   "A count never changes, so a correction is a note. An open session returns 409.",
		Tags:          tags,
		Security:      managers,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *addCashSessionNoteInput) (*CashSessionNoteOutput, error) {
		note, err := cash.AddNote(ctx, db, input.ID, input.Body.Note)
		if err != nil {
			return nil, mapCashError(err)
		}
		return &CashSessionNoteOutput{Body: cashNoteToBody(note)}, nil
	})
}

func cashSessionToBody(s cash.Session) CashSessionBody {
	return CashSessionBody{
		CashSessionInfoFields: CashSessionInfoFields(s.SessionInfo),
		OpeningCashCents:      s.OpeningCashCents,
		ExpectedCashCents:     s.ExpectedCashCents,
		DiscrepancyCents:      s.DiscrepancyCents,
	}
}

func paymentTotals(totals []cash.PaymentTotal) []PaymentTotalBody {
	out := make([]PaymentTotalBody, len(totals))
	for i, t := range totals {
		out[i] = PaymentTotalBody(t)
	}
	return out
}

func cashNoteToBody(n cash.Note) CashSessionNoteBody {
	return CashSessionNoteBody{ID: n.ID, Note: n.Note, CreatedByName: n.CreatedByName, CreatedAt: n.CreatedAt}
}

func cashReportOutput(r cash.Report) *CashSessionReportOutput {
	out := &CashSessionReportOutput{}
	out.Body.Session = cashSessionToBody(r.Session)
	out.Body.Cash = CashTotalsBody(r.Cash)
	out.Body.Sales = SessionSalesBody(r.Sales)
	out.Body.Payments = paymentTotals(r.Payments)
	out.Body.Refunds = paymentTotals(r.Refunds)
	out.Body.DigitalPayments = make([]DigitalPaymentBody, len(r.DigitalPayments))
	for i, p := range r.DigitalPayments {
		out.Body.DigitalPayments[i] = DigitalPaymentBody(p)
	}
	out.Body.Movements = make([]SessionMovementBody, len(r.Movements))
	for i, m := range r.Movements {
		out.Body.Movements[i] = SessionMovementBody{
			ID: m.ID, MovementType: m.MovementType, AmountCents: m.AmountCents, Reason: m.Reason,
			CreatedByName: m.CreatedByName, AuthorizedByName: m.AuthorizedByName, CreatedAt: m.CreatedAt,
		}
	}
	out.Body.Notes = make([]CashSessionNoteBody, len(r.Notes))
	for i, n := range r.Notes {
		out.Body.Notes[i] = cashNoteToBody(n)
	}
	return out
}
