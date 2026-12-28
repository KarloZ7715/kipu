package purchasing

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// rateExp is the scale of tax_rate, a percentage, so its digits are basis
// points.
const rateExp int32 = 2

// lineLot is the lot a line receives.
type lineLot struct {
	code      string
	expiresOn time.Time
}

func lineField(i int, name string) string { return fmt.Sprintf("items[%d].%s", i, name) }

// parseLineTax returns the tax type and rate of line i.
func parseLineTax(i int, item PurchaseItemInput) (pos.TaxType, int64, error) {
	taxType := cmp.Or(pos.TaxType(item.TaxType), pos.TaxExcluido)
	if !pos.IsValidTaxType(taxType) {
		return "", 0, invalid(lineField(i, "tax_type"), "must be excluido, exento, iva_5, iva_19, or inc")
	}

	rateBps, fixed := pos.FixedTaxRate(taxType)
	switch {
	case item.TaxRate != "":
		milli, _, err := parseQtyMilli(item.TaxRate)
		if err != nil || milli%10 != 0 {
			return "", 0, invalid(lineField(i, "tax_rate"), "must be a percentage with at most 2 fractional digits")
		}
		rateBps = milli / 10
	case !fixed:
		return "", 0, invalid(lineField(i, "tax_rate"), "is required for inc")
	}
	if pos.ValidateTax(taxType, rateBps) != nil {
		return "", 0, invalid(lineField(i, "tax_rate"), fmt.Sprintf("is not a valid rate for %s", taxType))
	}

	if item.TaxDeductible != nil && *item.TaxDeductible && (taxType == pos.TaxExcluido || taxType == pos.TaxINC) {
		return "", 0, invalid(lineField(i, "tax_deductible"), fmt.Sprintf("%s is never deductible", taxType))
	}
	return taxType, rateBps, nil
}

// deductibleTax reports whether a responsable_iva business deducts the tax of a
// line. IVA is deducted unless the caller says otherwise.
func deductibleTax(taxType pos.TaxType, requested *bool) bool {
	if requested != nil {
		return *requested
	}
	return taxType == pos.TaxIVA5 || taxType == pos.TaxIVA19
}

// parseLineLot returns the lot of line i, or nil for a product that is not
// tracked by lot. A lot that already expired cannot be received.
func parseLineLot(ctx context.Context, q *store.Queries, i int, item PurchaseItemInput, requiresLot bool) (*lineLot, error) {
	if !requiresLot {
		switch {
		case item.LotCode != nil:
			return nil, invalid(lineField(i, "lot_code"), "product is not tracked by lot")
		case item.ExpiresOn != nil:
			return nil, invalid(lineField(i, "expires_on"), "product is not tracked by lot")
		}
		return nil, nil
	}
	if item.LotCode == nil || strings.TrimSpace(*item.LotCode) == "" {
		return nil, invalid(lineField(i, "lot_code"), "is required for a product tracked by lot")
	}
	if item.ExpiresOn == nil {
		return nil, invalid(lineField(i, "expires_on"), "is required for a product tracked by lot")
	}

	code, err := inventory.NormalizeLotCode(*item.LotCode)
	if err != nil {
		return nil, lotError(i, err)
	}
	expiresOn, err := parseDate(lineField(i, "expires_on"), *item.ExpiresOn)
	if err != nil {
		return nil, err
	}
	if err := inventory.ValidateExpiresOn(expiresOn); err != nil {
		return nil, lotError(i, err)
	}
	expired, err := q.LotIsExpired(ctx, pgtype.Date{Time: expiresOn, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("purchasing: check expiry: %w", err)
	}
	if expired {
		return nil, invalid(lineField(i, "expires_on"),
			fmt.Sprintf("lot %s expired on %s and cannot be received", code, *item.ExpiresOn))
	}
	return &lineLot{code: code, expiresOn: expiresOn}, nil
}

// lotError names the line of an inventory validation error.
func lotError(i int, err error) error {
	var ve *inventory.ValidationError
	if errors.As(err, &ve) {
		return invalid(lineField(i, ve.Field), ve.Message)
	}
	return err
}

// createBatches creates or reuses the lot of each line that has one, and sets
// it on the line's movement. It goes in (product, lot code) order to avoid
// deadlocks. Two lines that give one lot different expiry dates conflict, like a
// line that contradicts a registered lot.
func createBatches(ctx context.Context, tx pgx.Tx, movements []inventory.Movement, lots []*lineLot) error {
	order := make([]int, 0, len(lots))
	for i, lot := range lots {
		if lot != nil {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(
			bytes.Compare(movements[a].ProductID[:], movements[b].ProductID[:]),
			strings.Compare(lots[a].code, lots[b].code),
		)
	})

	for _, i := range order {
		batch, err := inventory.GetOrCreateBatch(ctx, tx, movements[i].ProductID, lots[i].code, lots[i].expiresOn)
		switch {
		case errors.Is(err, inventory.ErrBatchExpiryConflict):
			return &ConflictError{Field: lineField(i, "expires_on"), Err: err}
		case errors.Is(err, inventory.ErrProductNotFound):
			return ErrCatalogChanged
		case err != nil:
			return fmt.Errorf("purchasing: lot of line %d: %w", i+1, err)
		}
		movements[i].BatchID = &batch.ID
	}
	return nil
}
