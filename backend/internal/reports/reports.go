// Package reports adds up sales, returns, and stock for the people who run a
// business. Everything here shows totals or costs, so only owners and admins
// may read it.
package reports

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 200
	// maxPeriodDays covers a leap year.
	maxPeriodDays = 366
)

// ValidationError reports an invalid filter.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "reports: " + e.Field + " " + e.Message }

// Period is a range of days in Colombia, as YYYY-MM-DD, both included.
type Period struct {
	From string
	To   string
}

func (p Period) parse() (from, to pgtype.Date, err error) {
	for _, f := range []struct {
		field, raw string
		day        *pgtype.Date
	}{{"date_from", p.From, &from}, {"date_to", p.To, &to}} {
		t, err := time.Parse(time.DateOnly, f.raw)
		if err != nil {
			return from, to, &ValidationError{Field: f.field, Message: "must be a valid YYYY-MM-DD date"}
		}
		*f.day = pgtype.Date{Time: t, Valid: true}
	}
	switch days := to.Time.Sub(from.Time).Hours()/24 + 1; {
	case days < 1:
		return from, to, &ValidationError{Field: "date_from", Message: "must not be after date_to"}
	case days > maxPeriodDays:
		return from, to, &ValidationError{Field: "date_to", Message: fmt.Sprintf("must be at most %d days after date_from", maxPeriodDays-1)}
	}
	return from, to, nil
}

// Page selects part of a list.
type Page struct {
	// Limit is 50 when zero.
	Limit  int32
	Offset int32
}

// everything is the page of a file with the whole report.
var everything = Page{Limit: math.MaxInt32}

func (p Page) check() (Page, error) {
	if p == everything {
		return p, nil
	}
	if p.Limit == 0 {
		p.Limit = defaultPageLimit
	}
	switch {
	case p.Limit < 1 || p.Limit > maxPageLimit:
		return p, &ValidationError{Field: "limit", Message: fmt.Sprintf("must be between 1 and %d", maxPageLimit)}
	case p.Offset < 0:
		return p, &ValidationError{Field: "offset", Message: "must be >= 0"}
	}
	return p, nil
}

// SalesFigures is what a business sold in some days, less what came back in
// those same days, whenever it had been sold.
type SalesFigures struct {
	SaleCount   int64
	ReturnCount int64
	// SoldCents and ReturnedCents include taxes.
	SoldCents     int64
	ReturnedCents int64
	// TotalCents is SoldCents less ReturnedCents.
	TotalCents int64
	// NetCents is TotalCents without taxes, which are not the business's money.
	NetCents int64
	// CostCents is the cost of what was sold less that of what went back to the
	// shelf. Goods returned damaged stay as a cost.
	CostCents int64
	// ProfitCents is NetCents less CostCents.
	ProfitCents int64
	// CashRoundingCents is what rounding cash to $50 added to TotalCents:
	// payments less refunds are TotalCents plus this.
	CashRoundingCents int64
}

func (f *SalesFigures) add(d SalesFigures) {
	f.SaleCount += d.SaleCount
	f.ReturnCount += d.ReturnCount
	f.SoldCents += d.SoldCents
	f.ReturnedCents += d.ReturnedCents
	f.TotalCents += d.TotalCents
	f.NetCents += d.NetCents
	f.CostCents += d.CostCents
	f.ProfitCents += d.ProfitCents
	f.CashRoundingCents += d.CashRoundingCents
}

// PaymentFigures is what came in and went back with a payment method.
type PaymentFigures struct {
	Method        string
	PaymentCount  int64
	PaidCents     int64
	RefundedCents int64
}

// SalesDay is one day of a sales report.
type SalesDay struct {
	// Day is YYYY-MM-DD.
	Day string
	SalesFigures
	Payments []PaymentFigures
}

// SalesReport has every day of its period, also those without sales.
type SalesReport struct {
	Days     []SalesDay
	Totals   SalesFigures
	Payments []PaymentFigures
}

// Sales reports sales and payments by day.
func Sales(ctx context.Context, db database.Beginner, tenantID uuid.UUID, period Period) (SalesReport, error) {
	from, to, err := period.parse()
	if err != nil {
		return SalesReport{}, err
	}
	var days []store.ReportSalesByDayRow
	var payments []store.ReportPaymentsByDayRow
	err = readSnapshot(ctx, db, tenantID, func(q *store.Queries) error {
		var err error
		if days, err = q.ReportSalesByDay(ctx, store.ReportSalesByDayParams{TenantID: tenantID, DateFrom: from, DateTo: to}); err != nil {
			return fmt.Errorf("reports: sales by day: %w", err)
		}
		if payments, err = q.ReportPaymentsByDay(ctx, store.ReportPaymentsByDayParams{TenantID: tenantID, DateFrom: from, DateTo: to}); err != nil {
			return fmt.Errorf("reports: payments by day: %w", err)
		}
		return nil
	})
	if err != nil {
		return SalesReport{}, err
	}

	report := SalesReport{Days: make([]SalesDay, len(days))}
	index := make(map[string]int, len(days))
	for i, d := range days {
		net := d.SoldNetCents - d.ReturnedNetCents
		cost := d.SoldCogsCents - d.RestockedCogsCents
		day := SalesDay{Day: d.Day.Time.Format(time.DateOnly), SalesFigures: SalesFigures{
			SaleCount: d.SaleCount, ReturnCount: d.ReturnCount,
			SoldCents: d.SoldCents, ReturnedCents: d.ReturnedCents, TotalCents: d.SoldCents - d.ReturnedCents,
			NetCents: net, CostCents: cost, ProfitCents: net - cost,
			CashRoundingCents: d.SoldRoundingCents - d.ReturnedRoundingCents,
		}}
		report.Days[i] = day
		report.Totals.add(day.SalesFigures)
		index[day.Day] = i
	}
	byMethod := make(map[string]int)
	for _, p := range payments {
		figures := PaymentFigures{Method: p.Method, PaymentCount: p.PaymentCount, PaidCents: p.PaidCents, RefundedCents: p.RefundedCents}
		day := &report.Days[index[p.Day.Time.Format(time.DateOnly)]]
		day.Payments = append(day.Payments, figures)

		i, seen := byMethod[p.Method]
		if !seen {
			byMethod[p.Method] = len(report.Payments)
			report.Payments = append(report.Payments, figures)
			continue
		}
		total := &report.Payments[i]
		total.PaymentCount += figures.PaymentCount
		total.PaidCents += figures.PaidCents
		total.RefundedCents += figures.RefundedCents
	}
	return report, nil
}

// ProductSort is the figure that orders a product report, highest first.
type ProductSort string

// The orders of Products.
const (
	SortQuantity ProductSort = "quantity"
	SortNet      ProductSort = "net"
	SortProfit   ProductSort = "profit"
)

// Product identifies a product in a report, as it is named today.
type Product struct {
	ID       uuid.UUID
	Name     string
	BaseUnit string
	IsActive bool
}

// ProductSales is what a product sold less what came back.
type ProductSales struct {
	Product
	// Quantity is in base units.
	Quantity    string
	NetCents    int64
	CostCents   int64
	ProfitCents int64
	// OnHand is the stock today, in base units.
	OnHand string
}

// ProductSalesPage is a page of products with how many there are.
type ProductSalesPage struct {
	Items []ProductSales
	Total int64
}

// Products reports the products sold or returned in a period.
func Products(ctx context.Context, db database.Beginner, tenantID uuid.UUID, period Period, sort ProductSort, page Page) (ProductSalesPage, error) {
	from, to, err := period.parse()
	if err != nil {
		return ProductSalesPage{}, err
	}
	if sort != SortQuantity && sort != SortNet && sort != SortProfit {
		return ProductSalesPage{}, &ValidationError{Field: "sort", Message: "must be quantity, net, or profit"}
	}
	if page, err = page.check(); err != nil {
		return ProductSalesPage{}, err
	}
	params := store.ReportProductsParams{
		TenantID: tenantID, DateFrom: from, DateTo: to, Sort: string(sort), RowLimit: page.Limit, RowOffset: page.Offset,
	}
	var out ProductSalesPage
	err = readSnapshot(ctx, db, tenantID, func(q *store.Queries) error {
		rows, err := q.ReportProducts(ctx, params)
		if err != nil {
			return fmt.Errorf("reports: products: %w", err)
		}
		out.Items = make([]ProductSales, len(rows))
		for i, r := range rows {
			out.Total = r.RowCount
			out.Items[i] = ProductSales{
				Product:  Product{r.ProductID, r.ProductName, r.BaseUnit, r.IsActive},
				Quantity: r.Quantity, NetCents: r.NetCents, CostCents: r.CogsCents,
				ProfitCents: r.NetCents - r.CogsCents, OnHand: r.OnHand,
			}
		}
		// Past the last page there is no row to carry the total.
		if len(rows) == 0 && page.Offset > 0 {
			params.RowLimit, params.RowOffset = 1, 0
			first, err := q.ReportProducts(ctx, params)
			if err != nil {
				return fmt.Errorf("reports: count products: %w", err)
			}
			if len(first) > 0 {
				out.Total = first[0].RowCount
			}
		}
		return nil
	})
	return out, err
}

// UnsoldProduct is a product with stock and no sales in a period.
type UnsoldProduct struct {
	Product
	OnHand string
	// ValueCents is its stock at average cost.
	ValueCents int64
	// LastSoldAt is nil when it was never sold.
	LastSoldAt *time.Time
}

// UnsoldPage is a page of unsold products with how many there are.
type UnsoldPage struct {
	Items []UnsoldProduct
	Total int64
}

// Unsold reports the products with stock that nobody bought in a period, the
// most money held in them first.
func Unsold(ctx context.Context, db database.Beginner, tenantID uuid.UUID, period Period, page Page) (UnsoldPage, error) {
	from, to, err := period.parse()
	if err != nil {
		return UnsoldPage{}, err
	}
	if page, err = page.check(); err != nil {
		return UnsoldPage{}, err
	}
	params := store.ReportUnsoldProductsParams{
		TenantID: tenantID, DateFrom: from, DateTo: to, RowLimit: page.Limit, RowOffset: page.Offset,
	}
	var out UnsoldPage
	err = readSnapshot(ctx, db, tenantID, func(q *store.Queries) error {
		rows, err := q.ReportUnsoldProducts(ctx, params)
		if err != nil {
			return fmt.Errorf("reports: unsold products: %w", err)
		}
		out.Items = make([]UnsoldProduct, len(rows))
		for i, r := range rows {
			out.Total = r.RowCount
			out.Items[i] = UnsoldProduct{
				Product: Product{r.ProductID, r.ProductName, r.BaseUnit, r.IsActive},
				OnHand:  r.OnHand, ValueCents: r.ValueCents, LastSoldAt: r.LastSoldAt,
			}
		}
		if len(rows) == 0 && page.Offset > 0 {
			params.RowLimit, params.RowOffset = 1, 0
			first, err := q.ReportUnsoldProducts(ctx, params)
			if err != nil {
				return fmt.Errorf("reports: count unsold products: %w", err)
			}
			if len(first) > 0 {
				out.Total = first[0].RowCount
			}
		}
		return nil
	})
	return out, err
}

// StockFigures is stock at its average cost, over every location.
type StockFigures struct {
	// ValueCents is the stock at hand, expired lots included.
	ValueCents   int64
	ExpiredCents int64
	// NegativeCents is zero or less: the cost of what was sold without stock.
	// It is not part of ValueCents.
	NegativeCents int64
}

// ProductStock is the stock of one product.
type ProductStock struct {
	Product
	OnHand string
	StockFigures
}

// StockReport is a page of products and the totals of all of them.
type StockReport struct {
	Items  []ProductStock
	Total  int64
	Totals StockFigures
}

// Stock values the stock of today, the most valuable products first. Products
// without stock are left out.
func Stock(ctx context.Context, db database.Beginner, tenantID uuid.UUID, page Page) (StockReport, error) {
	page, err := page.check()
	if err != nil {
		return StockReport{}, err
	}
	var rows []store.ReportStockValueRow
	if err := readSnapshot(ctx, db, tenantID, func(q *store.Queries) error {
		var err error
		if rows, err = q.ReportStockValue(ctx, tenantID); err != nil {
			return fmt.Errorf("reports: stock value: %w", err)
		}
		return nil
	}); err != nil {
		return StockReport{}, err
	}

	// Totals add up the rounded value of each product, so the list matches them.
	report := StockReport{Items: []ProductStock{}, Total: int64(len(rows))}
	for i, r := range rows {
		report.Totals.ValueCents += r.ValueCents
		report.Totals.ExpiredCents += r.ExpiredCents
		report.Totals.NegativeCents += r.NegativeCents
		if at := int64(i) - int64(page.Offset); at >= 0 && at < int64(page.Limit) {
			report.Items = append(report.Items, ProductStock{
				Product: Product{r.ProductID, r.ProductName, r.BaseUnit, r.IsActive},
				OnHand:  r.OnHand, StockFigures: StockFigures{r.ValueCents, r.ExpiredCents, r.NegativeCents},
			})
		}
	}
	return report, nil
}

// readSnapshot runs fn with every query seeing the same moment, so that the
// parts of a report add up even while sales keep coming in.
func readSnapshot(ctx context.Context, db database.Beginner, tenantID uuid.UUID, fn func(q *store.Queries) error) error {
	return database.WithTenant(ctx, snapshot{db}, tenantID, func(tx pgx.Tx) error {
		// After some uses PostgreSQL would keep one plan for every period, and the
		// one for a day took over 30 s for a year. Compiling these queries takes
		// several times longer than running them.
		if _, err := tx.Exec(ctx, "SELECT set_config('plan_cache_mode', 'force_custom_plan', true), set_config('jit', 'off', true)"); err != nil {
			return fmt.Errorf("reports: set planner options: %w", err)
		}
		return fn(store.New(tx))
	})
}

// snapshot begins read-only transactions that see a single moment. One that
// already runs inside a transaction, as in tests, keeps that one's isolation.
type snapshot struct{ database.Beginner }

func (s snapshot) Begin(ctx context.Context) (pgx.Tx, error) {
	if db, ok := s.Beginner.(interface {
		BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	}
	return s.Beginner.Begin(ctx)
}
