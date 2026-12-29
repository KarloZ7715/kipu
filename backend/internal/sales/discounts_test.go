package sales

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestParsePercentBps(t *testing.T) {
	for raw, want := range map[string]int64{"0": 0, "5": 500, "12.5": 1_250, "0.01": 1, "100": 10_000, "100.00": 10_000, "007": 700} {
		if got, err := parsePercentBps(raw); err != nil || got != want {
			t.Errorf("parsePercentBps(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", ".", ".5", "5.", "-1", "+1", "1,5", "1.234", "100.01", "101", "1000", "1.2.3", " 1", "1e1", "٣"} {
		if got, err := parsePercentBps(raw); err == nil {
			t.Errorf("parsePercentBps(%q) = %d, want an error", raw, got)
		}
	}
	for bps, want := range map[int64]string{0: "0.00", 1: "0.01", 1_250: "12.50", 10_000: "100.00"} {
		if got := formatPercentBps(bps); got != want {
			t.Errorf("formatPercentBps(%d) = %q, want %q", bps, got, want)
		}
	}
}

func TestDiscountsInTheRequest(t *testing.T) {
	ten, wrong := "10", "101"
	input := func(change func(*CreateSaleInput)) CreateSaleInput {
		in := CreateSaleInput{
			ClientSaleID: uuid.New(), SessionID: uuid.MustParse("00000000-0000-0000-0000-000000000001"),
			Items: []SaleItemInput{{PresentationID: uuid.MustParse("00000000-0000-0000-0000-000000000002"), Quantity: "1"}},
		}
		change(&in)
		return in
	}
	hash := func(t *testing.T, change func(*CreateSaleInput)) []byte {
		t.Helper()
		norm, err := normalizeInput(input(change), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		h, err := computeRequestHash(norm)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	for field, change := range map[string]func(*CreateSaleInput){
		"discount_percent":          func(in *CreateSaleInput) { in.DiscountPercent, in.DiscountCents = &ten, 1 },
		"items[0].discount_percent": func(in *CreateSaleInput) { in.Items[0].DiscountPercent, in.Items[0].DiscountCents = &ten, 1 },
		"items[0].discount_cents":   func(in *CreateSaleInput) { in.Items[0].DiscountCents = -1 },
		"discount_cents":            func(in *CreateSaleInput) { in.DiscountCents = MaxMoneyCents + 1 },
	} {
		var ve *ValidationError
		if _, err := normalizeInput(input(change), time.Now()); !errors.As(err, &ve) || ve.Field != field {
			t.Errorf("error = %v, want one at %s", err, field)
		}
	}
	var ve *ValidationError
	if _, err := normalizeInput(input(func(in *CreateSaleInput) { in.DiscountPercent = &wrong }), time.Now()); !errors.As(err, &ve) || ve.Field != "discount_percent" {
		t.Errorf("error = %v, want one at discount_percent", err)
	}

	plain := hash(t, func(*CreateSaleInput) {})
	// Stored sales are compared with this hash, so it must never change.
	const stored = "bd0b2eab1ebb913511785e28cc09ac5b75b7497e737eaf85495ec5f7712f5817"
	if got := hex.EncodeToString(plain); got != stored {
		t.Errorf("hash without discounts = %s, want %s", got, stored)
	}
	total := int64(5)
	if !bytes.Equal(plain, hash(t, func(in *CreateSaleInput) { in.TotalCents = &total })) {
		t.Error("the expected total changes the hash")
	}
	bySale := hash(t, func(in *CreateSaleInput) { in.DiscountPercent = &ten })
	byLine := hash(t, func(in *CreateSaleInput) { in.Items[0].DiscountPercent = &ten })
	if bytes.Equal(plain, bySale) || bytes.Equal(plain, byLine) || bytes.Equal(bySale, byLine) {
		t.Error("a percentage does not change the hash")
	}
}
