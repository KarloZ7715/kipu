package inventory

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func validSource() Source {
	id := uuid.New()
	return Source{Type: SourceSale, ID: &id}
}

func TestApplyMovementsRequiresPrincipal(t *testing.T) {
	if _, err := ApplyMovements(t.Context(), nil, validSource(), []Movement{validMovement()}); !errors.Is(err, ErrNoPrincipal) {
		t.Fatalf("missing principal: err = %v, want ErrNoPrincipal", err)
	}
	zeroCtx := auth.WithPrincipal(t.Context(), auth.Principal{})
	if _, err := ApplyMovements(zeroCtx, nil, validSource(), []Movement{validMovement()}); !errors.Is(err, ErrNoPrincipal) {
		t.Fatalf("zero principal: err = %v, want ErrNoPrincipal", err)
	}
}

func ptr(v int64) *int64 { return &v }

func validMovement() Movement {
	return Movement{
		LocationID: uuid.New(),
		ProductID:  uuid.New(),
		Type:       MovementSaleOut,
		QtyMilli:   -1500,
	}
}

func TestApplyMovementsRejectsInvalidMovementsBeforeTouchingTheDatabase(t *testing.T) {
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{TenantID: uuid.New(), UserID: uuid.New()})

	tests := map[string]func(m *Movement){
		"unknown type":            func(m *Movement) { m.Type = "transfer" },
		"missing location":        func(m *Movement) { m.LocationID = uuid.Nil },
		"missing product":         func(m *Movement) { m.ProductID = uuid.Nil },
		"zero batch pointer":      func(m *Movement) { z := uuid.Nil; m.BatchID = &z },
		"outbound with positive":  func(m *Movement) { m.QtyMilli = 1500 },
		"outbound with zero":      func(m *Movement) { m.QtyMilli = 0 },
		"inbound with negative":   func(m *Movement) { m.Type = MovementPurchaseIn },
		"quantity out of range":   func(m *Movement) { m.QtyMilli = -maxQtyMilli - 1 },
		"outbound with unit cost": func(m *Movement) { m.UnitCostMicros = ptr(1) },
		"purchase without cost":   func(m *Movement) { m.Type = MovementPurchaseIn; m.QtyMilli = 1000 },
		"return without cost":     func(m *Movement) { m.Type = MovementReturnIn; m.QtyMilli = 1000 },
		"initial without cost":    func(m *Movement) { m.Type = MovementInitialStock; m.QtyMilli = 1000 },
		"negative unit cost":      func(m *Movement) { m.Type = MovementReturnIn; m.QtyMilli = 1000; m.UnitCostMicros = ptr(-1) },
		"unit cost out of range": func(m *Movement) {
			m.Type = MovementReturnIn
			m.QtyMilli = 1000
			m.UnitCostMicros = ptr(maxCostMicros + 1)
		},
		"cost adjustment":           func(m *Movement) { r := "typo"; m.Type = MovementCostAdjustment; m.QtyMilli = 0; m.Reason = &r },
		"purchase reversal":         func(m *Movement) { r := "typo"; m.Type = MovementPurchaseReversal; m.Reason = &r },
		"inbound quantity too big":  func(m *Movement) { m.Type = MovementPurchaseIn; m.QtyMilli = maxQtyMilli + 1 },
		"adjustment without reason": func(m *Movement) { m.Type = MovementAdjustmentIn; m.QtyMilli = 1000; m.Reason = nil },
		"writeoff without reason":   func(m *Movement) { m.Type = MovementWriteoff; m.QtyMilli = -1000; m.Reason = nil },
		"blank reason":              func(m *Movement) { r := "   "; m.Reason = &r },
		"reason too long":           func(m *Movement) { r := strings.Repeat("a", MaxReasonLength+1); m.Reason = &r },
		"reason with control char":  func(m *Movement) { r := "bad\x00reason"; m.Reason = &r },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			bad := validMovement()
			mutate(&bad)
			// A nil tx proves validation fails before any query runs.
			_, err := ApplyMovements(ctx, nil, validSource(), []Movement{validMovement(), bad})
			if !errors.Is(err, ErrInvalidMovement) {
				t.Fatalf("err = %v, want ErrInvalidMovement", err)
			}
		})
	}
}

func TestSourceValidation(t *testing.T) {
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{TenantID: uuid.New(), UserID: uuid.New()})
	id := uuid.New()
	zero := uuid.Nil

	invalidSources := map[string]Source{
		"empty type":          {},
		"unknown type":        {Type: "transfer"},
		"purchase without id": {Type: SourcePurchase},
		"sale without id":     {Type: SourceSale},
		"import with id":      {Type: SourceCatalogImport, ID: &id},
		"adjustment zero id":  {Type: SourceAdjustment, ID: &zero},
		"purchase zero id":    {Type: SourcePurchase, ID: &zero},
		"reversal without id": {Type: SourcePurchaseReversal},
	}
	for name, src := range invalidSources {
		t.Run(name, func(t *testing.T) {
			if _, err := ApplyMovements(ctx, nil, src, []Movement{validMovement()}); !errors.Is(err, ErrInvalidMovement) {
				t.Fatalf("ApplyMovements(%+v) = %v, want ErrInvalidMovement", src, err)
			}
			if err := ApplyInitialStock(ctx, nil, src, nil); !errors.Is(err, ErrInvalidMovement) {
				t.Fatalf("ApplyInitialStock(%+v) = %v, want ErrInvalidMovement", src, err)
			}
		})
	}
}

func TestEveryMovementTypeHasADirection(t *testing.T) {
	reason := "physical count"
	for _, typ := range []MovementType{
		MovementInitialStock, MovementPurchaseIn, MovementReturnIn, MovementAdjustmentIn,
		MovementSaleOut, MovementAdjustmentOut, MovementWriteoff,
	} {
		in, ok := inbound[typ]
		if !ok {
			t.Fatalf("%s has no direction", typ)
		}
		m := validMovement()
		m.Type = typ
		if requiresReason(typ) {
			m.Reason = &reason
		}
		if in {
			m.QtyMilli = 1
			m.UnitCostMicros = ptr(0)
		} else {
			m.QtyMilli = -1
		}
		if _, err := m.validate(); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
	}
}

func TestLockOrderSortsByProductThenBatchThenLocation(t *testing.T) {
	id := func(b byte) uuid.UUID { return uuid.UUID{b} }
	batch := func(b byte) *uuid.UUID { u := id(b); return &u }

	movements := []Movement{
		{ProductID: id(2), LocationID: id(1)},                    // 0
		{ProductID: id(1), BatchID: batch(9), LocationID: id(1)}, // 1
		{ProductID: id(1), LocationID: id(2)},                    // 2
		{ProductID: id(1), BatchID: batch(3), LocationID: id(1)}, // 3
		{ProductID: id(1), LocationID: id(1)},                    // 4
		{ProductID: id(1), LocationID: id(2)},                    // 5, same key as 2
	}

	got := lockOrder(movements)
	want := []int{4, 2, 5, 3, 1, 0}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("lockOrder = %v, want %v", got, want)
		}
	}
}

func TestNumericRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		n    pgtype.Numeric
		exp  int32
		want int64
	}{
		{"same scale", pgtype.Numeric{Int: big.NewInt(6500), Exp: -3, Valid: true}, 3, 6500},
		{"fewer decimals", pgtype.Numeric{Int: big.NewInt(65), Exp: -1, Valid: true}, 3, 6500},
		{"positive exponent", pgtype.Numeric{Int: big.NewInt(12), Exp: 2, Valid: true}, 3, 1_200_000},
		{"extra zero decimals", pgtype.Numeric{Int: big.NewInt(-6_500_000), Exp: -6, Valid: true}, 3, -6500},
		{"zero without Int", pgtype.Numeric{Valid: true}, 3, 0},
		{"zero with huge exp", pgtype.Numeric{Int: big.NewInt(0), Exp: 100000, Valid: true}, 3, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := fromNumeric(tt.n, tt.exp)
			if err != nil || got != tt.want {
				t.Fatalf("fromNumeric = %d, %v; want %d", got, err, tt.want)
			}
			back, err := fromNumeric(toNumeric(got, tt.exp), tt.exp)
			if err != nil || back != got {
				t.Fatalf("round trip = %d, %v; want %d", back, err, got)
			}
		})
	}
}

func TestNumericRejectsLossyOrInvalidValues(t *testing.T) {
	tests := map[string]struct {
		n    pgtype.Numeric
		want error
	}{
		"null":          {pgtype.Numeric{}, errNotFinite},
		"NaN":           {pgtype.Numeric{NaN: true, Valid: true}, errNotFinite},
		"infinite":      {pgtype.Numeric{InfinityModifier: pgtype.Infinity, Valid: true}, errNotFinite},
		"extra decimal": {pgtype.Numeric{Int: big.NewInt(65001), Exp: -4, Valid: true}, errPrecision},
		"too large":     {pgtype.Numeric{Int: big.NewInt(1), Exp: 30, Valid: true}, errOutOfRange},
		"huge exponent": {pgtype.Numeric{Int: big.NewInt(1), Exp: 100000, Valid: true}, errOutOfRange},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := fromNumeric(tt.n, 3); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestMovingAverageCost(t *testing.T) {
	tests := []struct {
		name     string
		qty      int64
		avg      int64
		inQty    int64
		inCost   int64
		wantCost int64
	}{
		{
			name: "exact blend",
			qty:  10 * QtyScale, avg: 100 * CostScale,
			inQty: 5 * QtyScale, inCost: 130 * CostScale,
			wantCost: 110 * CostScale,
		},
		{
			name: "rounds down below half",
			qty:  2 * QtyScale, avg: 1 * CostScale,
			inQty: 1 * QtyScale, inCost: 2 * CostScale,
			wantCost: 1_333_333,
		},
		{
			name: "rounds up above half",
			qty:  1 * QtyScale, avg: 1 * CostScale,
			inQty: 2 * QtyScale, inCost: 2 * CostScale,
			wantCost: 1_666_667,
		},
		{
			name: "half tie rounds up",
			qty:  1 * QtyScale, avg: 1,
			inQty: 1 * QtyScale, inCost: 2,
			wantCost: 2,
		},
		{
			name: "zero prior stock adopts incoming cost",
			qty:  0, avg: 999 * CostScale,
			inQty: 5 * QtyScale, inCost: 100 * CostScale,
			wantCost: 100 * CostScale,
		},
		{
			name: "negative prior stock adopts incoming cost",
			qty:  -5 * QtyScale, avg: 999 * CostScale,
			inQty: 2 * QtyScale, inCost: 200 * CostScale,
			wantCost: 200 * CostScale,
		},
		{
			name: "zero-cost purchase lowers average",
			qty:  10 * QtyScale, avg: 100 * CostScale,
			inQty: 10 * QtyScale, inCost: 0,
			wantCost: 50 * CostScale,
		},
		{
			name: "max quantity and max cost without overflow",
			qty:  maxQtyMilli - QtyScale, avg: maxCostMicros,
			inQty: QtyScale, inCost: maxCostMicros,
			wantCost: maxCostMicros,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := movingAverageCost(tt.qty, tt.avg, tt.inQty, tt.inCost)
			if err != nil {
				t.Fatalf("movingAverageCost: %v", err)
			}
			if got != tt.wantCost {
				t.Fatalf("got %d, want %d", got, tt.wantCost)
			}
		})
	}
}
