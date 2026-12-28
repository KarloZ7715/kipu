package sales

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

type canonicalRequest struct {
	SessionID     uuid.UUID          `json:"session_id"`
	OccurredAt    string             `json:"occurred_at"`
	CustomerID    *uuid.UUID         `json:"customer_id"`
	Buyer         *canonicalBuyer    `json:"buyer"`
	DiscountCents int64              `json:"discount_cents"`
	Items         []canonicalItem    `json:"items"`
	Payments      []canonicalPayment `json:"payments"`
}

type canonicalBuyer struct {
	IDType   string  `json:"id_type"`
	IDNumber string  `json:"id_number"`
	Name     string  `json:"name"`
	Email    *string `json:"email"`
}

type canonicalItem struct {
	PresentationID uuid.UUID       `json:"presentation_id"`
	QtyMilli       int64           `json:"qty_milli"`
	DiscountCents  int64           `json:"discount_cents"`
	Picks          []canonicalPick `json:"picks"`
}

type canonicalPick struct {
	BatchID  uuid.UUID `json:"batch_id"`
	QtyMilli int64     `json:"qty_milli"`
}

type canonicalPayment struct {
	Method        string  `json:"method"`
	AmountCents   int64   `json:"amount_cents"`
	TenderedCents *int64  `json:"tendered_cents"`
	ReferenceCode *string `json:"reference_code"`
}

// computeRequestHash returns the 32-byte SHA-256 digest of the canonical
// semantic fields of a CreateSale request. Supervisor approval (PIN) is
// intentionally excluded so retries with or without a fresh PIN match.
func computeRequestHash(in normalizedSaleInput) ([]byte, error) {
	c := canonicalRequest{
		SessionID:     in.sessionID,
		OccurredAt:    in.clientOccurredAt,
		CustomerID:    in.customerID,
		DiscountCents: in.discountCents,
		Items:         make([]canonicalItem, len(in.items)),
		Payments:      make([]canonicalPayment, len(in.payments)),
	}
	if in.buyer != nil {
		c.Buyer = &canonicalBuyer{
			IDType:   in.buyer.idType,
			IDNumber: in.buyer.idNumber,
			Name:     in.buyer.name,
			Email:    in.buyer.email,
		}
	}
	for i, it := range in.items {
		picks := make([]canonicalPick, len(it.picks))
		for j, p := range it.picks {
			picks[j] = canonicalPick(p)
		}
		slices.SortFunc(picks, func(a, b canonicalPick) int {
			return bytes.Compare(a.BatchID[:], b.BatchID[:])
		})
		c.Items[i] = canonicalItem{
			PresentationID: it.presentationID,
			QtyMilli:       it.qtyMilli,
			DiscountCents:  it.discountCents,
			Picks:          picks,
		}
	}
	for i, p := range in.payments {
		c.Payments[i] = canonicalPayment{
			Method:        string(p.method),
			AmountCents:   p.amountCents,
			TenderedCents: p.tenderedCents,
			ReferenceCode: p.referenceCode,
		}
	}

	raw, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("sales: marshal canonical request: %w", err)
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}
