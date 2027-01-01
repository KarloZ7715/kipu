package sales

import (
	"bytes"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/pos"
)

func TestComputeRequestHashCanonicalAndExcludesApproval(t *testing.T) {
	now := time.Now().UTC()
	sessionID := uuid.New()
	presID := uuid.New()
	batchA := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	batchB := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	clientID := uuid.New()
	tendered := int64(500_000)

	base := CreateSaleInput{
		ClientSaleID: clientID,
		SessionID:    sessionID,
		Items: []SaleItemInput{{
			PresentationID: presID,
			Quantity:       "2",
			Picks: []BatchPickInput{
				{BatchID: batchB, Quantity: "1"},
				{BatchID: batchA, Quantity: "1.000"},
			},
		}},
		Payments: []PaymentInput{{
			Method:        pos.PaymentCash,
			AmountCents:   200_000,
			TenderedCents: &tendered,
		}},
		Approval: &SupervisorPIN{UserID: uuid.New(), PIN: "123456"},
	}

	equivalent := CreateSaleInput{
		ClientSaleID: clientID,
		SessionID:    sessionID,
		Items: []SaleItemInput{{
			PresentationID: presID,
			Quantity:       "2.000",
			Picks: []BatchPickInput{
				{BatchID: batchA, Quantity: "1"},
				{BatchID: batchB, Quantity: "1.0"},
			},
		}},
		Payments: []PaymentInput{{
			Method:        pos.PaymentCash,
			AmountCents:   200_000,
			TenderedCents: &tendered,
		}},
		Approval: nil,
	}

	n1, err := normalizeInput(base, now)
	if err != nil {
		t.Fatalf("normalize base: %v", err)
	}
	n2, err := normalizeInput(equivalent, now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("normalize equivalent: %v", err)
	}

	h1, err := computeRequestHash(n1)
	if err != nil {
		t.Fatalf("hash 1: %v", err)
	}
	h2, err := computeRequestHash(n2)
	if err != nil {
		t.Fatalf("hash 2: %v", err)
	}
	if len(h1) != 32 || !bytes.Equal(h1, h2) {
		t.Fatalf("expected identical 32-byte hashes, got len=%d equal=%v", len(h1), bytes.Equal(h1, h2))
	}

	// Changing quantity must change the hash.
	equivalent.Items[0].Quantity = "3"
	n3, err := normalizeInput(equivalent, now)
	if err != nil {
		t.Fatalf("normalize modified: %v", err)
	}
	h3, err := computeRequestHash(n3)
	if err != nil {
		t.Fatalf("hash 3: %v", err)
	}
	if bytes.Equal(h1, h3) {
		t.Fatalf("expected different hash when quantity changed")
	}
}

func TestComputeAllocCogsCentsHalfUp(t *testing.T) {
	// 1.500 units * $1,000.005000 = $1,500.0075 -> 150,000.75 cents -> rounds half-up to 150,001 cents.
	got, err := computeAllocCogsCents(1_500, 1_000_005_000)
	if err != nil || got != 150_001 {
		t.Fatalf("computeAllocCogsCents = (%d, %v), want 150001", got, err)
	}
	// Exact .5 tie: 1.000 * $0.005000 -> 0.5 cents -> rounds half-up to 1 cent.
	got, err = computeAllocCogsCents(1_000, 5_000)
	if err != nil || got != 1 {
		t.Fatalf("computeAllocCogsCents exact tie = (%d, %v), want 1", got, err)
	}
}

func TestOccurredAtWindowRunsAfterNormalize(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-31 * 24 * time.Hour)
	future := now.Add(10 * time.Minute)

	makeIn := func(occ time.Time) CreateSaleInput {
		return CreateSaleInput{
			ClientSaleID: uuid.New(),
			SessionID:    uuid.New(),
			OccurredAt:   &occ,
			Items:        []SaleItemInput{{PresentationID: uuid.New(), Quantity: "1"}},
			Payments:     []PaymentInput{{Method: pos.PaymentNequi, AmountCents: 100}},
		}
	}

	for _, tc := range []struct {
		name string
		occ  time.Time
	}{
		{name: "older than 30 days", occ: old},
		{name: "more than 5 minutes in the future", occ: future},
	} {
		t.Run(tc.name, func(t *testing.T) {
			norm, err := normalizeInput(makeIn(tc.occ), now)
			if err != nil {
				t.Fatalf("normalizeInput must keep old/future occurred_at for replay hashing, got: %v", err)
			}
			err = validateOccurredAt(norm, now)
			if err == nil {
				t.Fatalf("validateOccurredAt(%s) = nil, want ValidationError", tc.name)
			}
		})
	}
}

// A retry is recognized by this hash, so the one of a sale without a customer
// must not change between releases.
func TestRequestHashOfAnAnonymousSaleIsStable(t *testing.T) {
	tendered := int64(5000)
	hash, err := computeRequestHash(normalizedSaleInput{
		sessionID:        uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		clientOccurredAt: "2026-01-02T03:04:05Z",
		items: []normalizedItem{{
			presentationID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), qtyMilli: 2000,
		}},
		payments: []normalizedPayment{{method: pos.PaymentCash, amountCents: 5000, tenderedCents: &tendered}},
	})
	if err != nil {
		t.Fatalf("computeRequestHash() error = %v", err)
	}
	const want = "e41925cac37b8c930837616af1210f1e296cdd79fc3593d728b35766cf576c2a"
	if got := hex.EncodeToString(hash); got != want {
		t.Errorf("hash = %s, want %s", got, want)
	}
}
