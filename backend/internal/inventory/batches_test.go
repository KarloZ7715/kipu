package inventory

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func TestExpiresOnMustBeInRange(t *testing.T) {
	date := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 23, 0, 0, 0, time.UTC) }
	for _, day := range []time.Time{date(2000, 1, 1), date(2100, 12, 31)} {
		if problem := checkExpiresOn(day); problem != "" {
			t.Errorf("checkExpiresOn(%s) = %q, want no problem", day, problem)
		}
	}

	ctx := auth.WithPrincipal(t.Context(), auth.Principal{TenantID: uuid.New(), UserID: uuid.New()})
	for _, day := range []time.Time{{}, date(1, 6, 1), date(1999, 12, 31), date(2101, 1, 1), date(12345, 1, 1)} {
		var invalid *ValidationError
		// Rejected before the database is used.
		if _, err := GetOrCreateBatch(ctx, nil, uuid.New(), "A", day); !errors.As(err, &invalid) || invalid.Field != "expires_on" {
			t.Errorf("GetOrCreateBatch(%s): error = %v, want an expires_on error", day, err)
		}
		in := LotTrackingInput{RequiresLot: true, Assignments: []LotAssignment{
			{LocationID: uuid.New(), LotCode: "A", ExpiresOn: day, QtyMilli: 1},
		}}
		if _, err := in.normalize(); !errors.As(err, &invalid) || invalid.Field != "assignments[0].expires_on" {
			t.Errorf("normalize(%s): error = %v, want an expires_on error", day, err)
		}
	}
}

// TestLotsFromRowsSkipsStockWithoutALot covers lot tracking being turned off
// between the two reads of SuggestFEFO.
func TestLotsFromRowsSkipsStockWithoutALot(t *testing.T) {
	id, createdAt := uuid.New(), time.Now()
	lots, err := lotsFromRows([]store.ListProductBatchesRow{
		{Quantity: toNumeric(5_000, qtyExp)},
		{BatchID: &id, BatchCreatedAt: &createdAt, Quantity: toNumeric(2_000, qtyExp)},
	})
	if err != nil || len(lots) != 1 || lots[0].batchID != id || lots[0].availableMilli != 2_000 {
		t.Fatalf("lotsFromRows() = %+v, %v; want only lot %s", lots, err, id)
	}
}

func TestNormalizeLotCode(t *testing.T) {
	valid := map[string]string{
		"l-123":                             "L-123",
		"  ab \t 12  ":                      "AB 12",
		"7":                                 "7",
		"a/b_c.d-9":                         "A/B_C.D-9",
		strings.Repeat("a", 40):             strings.Repeat("A", 40),
		"ab\u00a012":                        "AB 12",
		"x" + strings.Repeat(" ", 60) + "y": "X Y",
	}
	for raw, want := range valid {
		if got, err := NormalizeLotCode(raw); err != nil || got != want {
			t.Errorf("NormalizeLotCode(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "   ", "-A", "A-", "L#1", "LOTÉ", "LOTE\u0301", "\xff", strings.Repeat("a", 41)} {
		var invalid *ValidationError
		if got, err := NormalizeLotCode(raw); !errors.As(err, &invalid) || invalid.Field != "lot_code" {
			t.Errorf("NormalizeLotCode(%q) = %q, %v; want a lot_code error", raw, got, err)
		}
	}
}

func TestAllocateFEFO(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }
	expired := &lot{batchID: uuid.UUID{1}, expiresOn: day(1), expired: true, availableMilli: 50}
	laterID := &lot{batchID: uuid.UUID{9}, expiresOn: day(5), createdAt: day(1), availableMilli: 10}
	earlierID := &lot{batchID: uuid.UUID{8}, expiresOn: day(5), createdAt: day(1), availableMilli: 10}
	newer := &lot{batchID: uuid.UUID{2}, expiresOn: day(5), createdAt: day(2), availableMilli: 10}
	empty := &lot{batchID: uuid.UUID{3}, expiresOn: day(4)}
	last := &lot{batchID: uuid.UUID{4}, expiresOn: day(9), availableMilli: 10}

	lots := []*lot{last, newer, laterID, empty, earlierID, expired}
	slices.SortFunc(lots, compareFEFO)

	picks, missing := allocateFEFO(lots, 25)
	want := []BatchPick{{earlierID.batchID, 10}, {laterID.batchID, 10}, {newer.batchID, 5}}
	if missing != 0 || !slices.Equal(picks, want) {
		t.Fatalf("allocateFEFO() = %v, %d missing; want %v", picks, missing, want)
	}
	// A second line only gets what the first one left.
	picks, missing = allocateFEFO(lots, 20)
	want = []BatchPick{{newer.batchID, 5}, {last.batchID, 10}}
	if missing != 5 || !slices.Equal(picks, want) {
		t.Fatalf("second allocateFEFO() = %v, %d missing; want %v and 5", picks, missing, want)
	}
}

func TestValidateBatchDisposalInput(t *testing.T) {
	valid := BatchDisposalInput{
		ID: uuid.New(), LocationID: uuid.New(), BatchID: uuid.New(),
		Kind: DisposalWriteoff, QtyMilli: 1, Reason: "expired",
	}
	if err := ValidateBatchDisposalInput(valid); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	for field, mutate := range map[string]func(*BatchDisposalInput){
		"id":          func(in *BatchDisposalInput) { in.ID = uuid.Nil },
		"location_id": func(in *BatchDisposalInput) { in.LocationID = uuid.Nil },
		"batch_id":    func(in *BatchDisposalInput) { in.BatchID = uuid.Nil },
		"kind":        func(in *BatchDisposalInput) { in.Kind = "sale" },
		"quantity":    func(in *BatchDisposalInput) { in.QtyMilli = 0 },
		"reason":      func(in *BatchDisposalInput) { in.Reason = "  " },
	} {
		in := valid
		mutate(&in)
		var invalid *ValidationError
		if err := ValidateBatchDisposalInput(in); !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%s: error = %v, want a ValidationError on it", field, err)
		}
	}
}

func TestSaleLineRejectsBadPicks(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	for name, picks := range map[string][]BatchPick{
		"sum below":    {{a, 4}},
		"sum above":    {{a, 6}, {b, 6}},
		"repeated lot": {{a, 5}, {a, 5}},
		"zero":         {{a, 10}, {b, 0}},
		"negative":     {{a, 12}, {b, -2}},
	} {
		line := SaleLine{LocationID: uuid.New(), ProductID: uuid.New(), QtyMilli: 10, Picks: picks}
		if err := line.validate(); !errors.Is(err, ErrInvalidMovement) {
			t.Errorf("%s: error = %v, want ErrInvalidMovement", name, err)
		}
	}
}

func TestParseQuantity(t *testing.T) {
	for raw, want := range map[string]int64{"1": 1_000, "0.001": 1, "12.5": 12_500, "99999999999.999": maxQtyMilli} {
		if got, err := ParseQuantity(raw); err != nil || got != want {
			t.Errorf("ParseQuantity(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "0", "0.000", "-1", "+1", ".5", "1.", "1.0001", "1,5", "1.2.3", "1e3", "100000000000"} {
		var invalid *ValidationError
		if got, err := ParseQuantity(raw); !errors.As(err, &invalid) || invalid.Field != "quantity" {
			t.Errorf("ParseQuantity(%q) = %d, %v; want a quantity error", raw, got, err)
		}
	}
}
