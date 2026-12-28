package catalogimport

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

// lotKey identifies a lot of the file. code is empty for stock without a lot.
type lotKey struct {
	productID uuid.UUID
	code      string
}

// plannedLot is a lot to create.
type plannedLot struct {
	lotKey
	expiresOn time.Time
}

// compareLotKeys orders lots by product and code, the lock order of
// inventory_batches.
func compareLotKeys(a, b lotKey) int {
	if c := bytes.Compare(a.productID[:], b.productID[:]); c != 0 {
		return c
	}
	return strings.Compare(a.code, b.code)
}

// createLots creates the planned lots and puts each stock item in its own.
func (p *importPlan) createLots(ctx context.Context, tx pgx.Tx) error {
	slices.SortFunc(p.lots, func(a, b plannedLot) int { return compareLotKeys(a.lotKey, b.lotKey) })
	batches := make([]inventory.NewBatch, len(p.lots))
	for i, l := range p.lots {
		batches[i] = inventory.NewBatch{ProductID: l.productID, LotCode: l.code, ExpiresOn: l.expiresOn}
	}
	created, err := inventory.CreateInitialBatches(ctx, tx, batches)
	if err != nil {
		return err
	}
	ids := make(map[lotKey]*uuid.UUID, len(p.lots))
	for i, l := range p.lots {
		ids[l.lotKey] = &created[i]
	}
	for i, key := range p.stockLots {
		p.stockItems[i].BatchID = ids[key]
	}
	return nil
}

// usesLots reports whether importing the row needs the lots module.
func (r *parsedRow) usesLots() bool {
	return r.hasLotCell || r.hasExpiryCell || isTrue(r.requiresLot) || isTrue(r.isMedicine)
}

func isTrue(b *bool) bool { return b != nil && *b }

// firstFlag returns the first row that sets a flag, and reports the rows that
// contradict it.
func (g *productGroup) firstFlag(col ColumnKey, flag func(*parsedRow) *bool, ec *errorCollector) *parsedRow {
	var first *parsedRow
	for _, r := range g.rows {
		value := flag(r)
		switch {
		case value == nil:
		case first == nil:
			first = r
		case *value != *flag(first):
			ec.addError(RowError{
				Row: r.rowNum, Column: string(col), Code: "conflicting_" + string(col), RelatedRow: first.rowNum,
			})
		}
	}
	return first
}

// resolveLots decides whether the product is tracked by lot, and validates the
// lots of its rows. today is the business day.
func (g *productGroup) resolveLots(today time.Time, ec *errorCollector) {
	requires := g.firstFlag(ColRequiresLot, func(r *parsedRow) *bool { return r.requiresLot }, ec)
	medicine := g.firstFlag(ColIsMedicine, func(r *parsedRow) *bool { return r.isMedicine }, ec)
	refusesLots := requires != nil && !*requires.requiresLot
	g.isMedicine = medicine != nil && *medicine.isMedicine

	if g.isMedicine && refusesLots {
		e := RowError{Row: requires.rowNum, Column: string(ColRequiresLot), Code: "medicine_requires_lot"}
		if medicine.rowNum > requires.rowNum {
			e.Row, e.Column = medicine.rowNum, string(ColIsMedicine)
		}
		if other := min(medicine.rowNum, requires.rowNum); other != e.Row {
			e.RelatedRow = other
		}
		ec.addError(e)
	}
	if refusesLots && !g.isMedicine {
		for _, r := range g.rows {
			if !r.hasLotCell && !r.hasExpiryCell {
				continue
			}
			e := RowError{Row: r.rowNum, Column: string(ColLotCode), Code: "lot_not_allowed", Value: r.lotCode}
			if !r.hasLotCell {
				e.Column = string(ColExpiresOn)
			}
			if r != requires {
				e.RelatedRow = requires.rowNum
			}
			ec.addError(e)
		}
		return
	}
	g.requiresLot = slices.ContainsFunc(g.rows, (*parsedRow).usesLots)
	if !g.requiresLot {
		return
	}

	firstOfLot := make(map[string]*parsedRow)
	for _, r := range g.rows {
		if !r.hasLotCell && (r.stockMilli > 0 || r.hasExpiryCell) {
			ec.addError(RowError{Row: r.rowNum, Column: string(ColLotCode), Code: "required"})
		}
		if !r.hasExpiryCell && (r.stockMilli > 0 || r.hasLotCell) {
			ec.addError(RowError{Row: r.rowNum, Column: string(ColExpiresOn), Code: "required"})
		}
		if r.lotCode != "" && !r.expiresOn.IsZero() {
			first, repeated := firstOfLot[r.lotCode]
			if !repeated {
				firstOfLot[r.lotCode] = r
			} else if !r.expiresOn.Equal(first.expiresOn) {
				ec.addError(RowError{
					Row: r.rowNum, Column: string(ColExpiresOn), Code: "conflicting_expiry",
					Value: r.expiresOn.Format(time.DateOnly), RelatedRow: first.rowNum,
				})
			}
		}

		if r.stockMilli > 0 && !r.expiresOn.IsZero() && r.expiresOn.Before(today) {
			ec.addWarning(RowWarning{
				Row: r.rowNum, Column: string(ColExpiresOn), Code: "expired_initial_stock",
				Value: r.expiresOn.Format(time.DateOnly),
			})
		}
		if r.costMicros > 0 && r.stockMilli == 0 && !r.failed[ColInitialStock] {
			ec.addWarning(RowWarning{Row: r.rowNum, Column: string(ColInitialCost), Code: "cost_ignored_for_lot_product"})
		}
	}
}

// resolvePresentations groups the rows of each presentation, which can only
// repeat to add stock in another lot. It must run after resolveLots.
func (g *productGroup) resolvePresentations(ec *errorCollector) {
	type presentationLot struct{ presentation, lotCode string }
	firstOf := make(map[string]*parsedRow, len(g.rows))
	firstOfLot := make(map[presentationLot]*parsedRow)

	for _, r := range g.rows {
		if r.presentation == "" {
			continue
		}
		first, repeated := firstOf[r.presentation]
		switch {
		case !repeated:
			firstOf[r.presentation] = r
			g.presentations = append(g.presentations, r)
			if len(g.presentations) > catalog.MaxInitialPresentations {
				ec.addError(RowError{
					Row: r.rowNum, Column: string(ColPresentation), Code: "too_many_presentations", Value: r.presentation,
				})
			}
		case (r.hasLotCell || g.missesLot(r)) && (first.hasLotCell || g.missesLot(first)):
			compareLotRows(first, r, ec)
		default:
			ec.addError(RowError{
				Row: r.rowNum, Column: string(ColPresentation), Code: "duplicate_presentation_in_product",
				Value: r.presentation, RelatedRow: first.rowNum,
			})
		}

		if r.lotCode == "" {
			continue
		}
		key := presentationLot{r.presentation, r.lotCode}
		if first, repeated := firstOfLot[key]; repeated {
			ec.addError(RowError{
				Row: r.rowNum, Column: string(ColLotCode), Code: "duplicate_lot_in_presentation",
				Value: r.lotCode, RelatedRow: first.rowNum,
			})
		} else {
			firstOfLot[key] = r
		}
	}
}

// missesLot reports whether resolveLots asked for the row's lot.
func (g *productGroup) missesLot(r *parsedRow) bool {
	return g.requiresLot && !r.hasLotCell && (r.stockMilli > 0 || r.hasExpiryCell)
}

// compareLotRows reports how a lot's row describes its presentation differently
// from the first one. Values that already have an error are skipped.
func compareLotRows(first, r *parsedRow, ec *errorCollector) {
	barcode := func(r *parsedRow) string {
		if r.barcode == nil {
			return ""
		}
		return *r.barcode
	}
	for _, c := range []struct {
		col    ColumnKey
		differ bool
		value  string
	}{
		{ColFactor, r.factorStr != first.factorStr, r.factorStr},
		{ColSalePrice, r.salePrice != first.salePrice, ""},
		{ColTax, r.taxType != first.taxType || r.taxRate != first.taxRate, r.taxType},
		{ColBarcode, barcode(r) != barcode(first), barcode(r)},
	} {
		if c.differ && !r.failed[c.col] && !first.failed[c.col] {
			ec.addError(RowError{
				Row: r.rowNum, Column: string(c.col), Code: "conflicting_" + string(c.col),
				Value: c.value, RelatedRow: first.rowNum,
			})
		}
	}
}
