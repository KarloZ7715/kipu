package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/reports"
)

// ReportPeriodInput is embedded in the input of the reports, so it is exported:
// Huma skips the fields of unexported embedded structs.
type ReportPeriodInput struct {
	DateFrom string `query:"date_from" required:"true" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"First day in Colombia, YYYY-MM-DD."`
	DateTo   string `query:"date_to" required:"true" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Last day in Colombia, included, at most 366 days in all."`
}

func (i ReportPeriodInput) period() reports.Period {
	return reports.Period{From: i.DateFrom, To: i.DateTo}
}

// ReportPageInput selects a page of a report.
type ReportPageInput struct {
	Limit  int32 `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset int32 `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

func (i ReportPageInput) page() reports.Page { return reports.Page{Limit: i.Limit, Offset: i.Offset} }

// ReportSortInput orders the report of products.
type ReportSortInput struct {
	Sort string `query:"sort" default:"quantity" enum:"quantity,net,profit" doc:"Figure to order by, highest first."`
}

// SalesFiguresBody is what was sold in some days less what came back in them.
type SalesFiguresBody struct {
	SaleCount         int64 `json:"sale_count" doc:"Sales made."`
	ReturnCount       int64 `json:"return_count" doc:"Returns and voids made, whatever day the sale was."`
	SoldCents         int64 `json:"sold_cents" doc:"Total of the sales, with taxes."`
	ReturnedCents     int64 `json:"returned_cents" doc:"Total of the returns, with taxes."`
	TotalCents        int64 `json:"total_cents" doc:"Sold less returned, with taxes."`
	NetCents          int64 `json:"net_cents" doc:"total_cents without taxes."`
	CostCents         int64 `json:"cost_cents" doc:"Cost of what was sold, less that of what went back to the shelf. Goods returned damaged stay as a cost."`
	ProfitCents       int64 `json:"profit_cents" doc:"Gross profit: net_cents less cost_cents."`
	CashRoundingCents int64 `json:"cash_rounding_cents" doc:"What rounding cash to $50 added: payments less refunds are total_cents plus this."`
}

// SalesDayBody is one day of the sales report.
type SalesDayBody struct {
	Date string `json:"date" doc:"Day in Colombia, YYYY-MM-DD."`
	SalesFiguresBody
}

// PaymentFiguresBody is what came in and went back with a payment method.
type PaymentFiguresBody struct {
	Method        string `json:"method" enum:"cash,nequi,daviplata,bre_b,bank_transfer,debit_card,credit_card,store_credit,on_account" doc:"Payment method."`
	PaymentCount  int64  `json:"payment_count" doc:"Payments received."`
	PaidCents     int64  `json:"paid_cents" doc:"Received for sales."`
	RefundedCents int64  `json:"refunded_cents" doc:"Given back in returns."`
}

// SalesReportOutput is the response of GET /reports/sales.
type SalesReportOutput struct {
	Body struct {
		Days     []SalesDayBody       `json:"days" nullable:"false" doc:"Every day of the period, oldest first, also those without sales."`
		Totals   SalesFiguresBody     `json:"totals" doc:"The whole period."`
		Payments []PaymentFiguresBody `json:"payments" nullable:"false" doc:"The whole period by payment method, only those used."`
	}
}

// ReportProductBody identifies a product in a report.
type ReportProductBody struct {
	ProductID   uuid.UUID `json:"product_id" doc:"Product ID."`
	ProductName string    `json:"product_name" doc:"Product name today."`
	BaseUnit    string    `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base inventory unit."`
	IsActive    bool      `json:"is_active" doc:"Whether the product is active."`
}

// ProductSalesBody is what a product sold less what came back.
type ProductSalesBody struct {
	ReportProductBody
	Quantity    string `json:"quantity" doc:"Sold less returned, in base units (3-decimal string)."`
	NetCents    int64  `json:"net_cents" doc:"Sold less returned, without taxes."`
	CostCents   int64  `json:"cost_cents" doc:"Cost, as in GET /reports/sales."`
	ProfitCents int64  `json:"profit_cents" doc:"Gross profit."`
	OnHand      string `json:"on_hand" doc:"Stock today over every location, in base units (3-decimal string)."`
}

// ProductSalesOutput is the response of GET /reports/products.
type ProductSalesOutput struct {
	Body struct {
		Items []ProductSalesBody `json:"items" nullable:"false" doc:"Products sold or returned in the period."`
		Total int64              `json:"total" doc:"Total products in the report."`
	}
}

// UnsoldProductBody is a product with stock and no sales.
type UnsoldProductBody struct {
	ReportProductBody
	OnHand     string     `json:"on_hand" doc:"Stock today over every location, in base units (3-decimal string)."`
	ValueCents int64      `json:"value_cents" doc:"That stock at average cost."`
	LastSoldAt *time.Time `json:"last_sold_at" doc:"Its latest sale, or null when it was never sold."`
}

// UnsoldProductsOutput is the response of GET /reports/unsold-products.
type UnsoldProductsOutput struct {
	Body struct {
		Items []UnsoldProductBody `json:"items" nullable:"false" doc:"Products, the most money held in them first."`
		Total int64               `json:"total" doc:"Total products in the report."`
	}
}

// StockFiguresBody is stock at its average cost.
type StockFiguresBody struct {
	ValueCents    int64 `json:"value_cents" doc:"Stock at hand, expired lots included."`
	ExpiredCents  int64 `json:"expired_cents" doc:"Part of value_cents in expired lots."`
	NegativeCents int64 `json:"negative_cents" doc:"Zero or less: cost of what was sold without stock. Not part of value_cents."`
}

// ProductStockBody is the stock of one product.
type ProductStockBody struct {
	ReportProductBody
	OnHand string `json:"on_hand" doc:"Stock over every location, in base units (3-decimal string)."`
	StockFiguresBody
}

// StockValueOutput is the response of GET /reports/stock-value.
type StockValueOutput struct {
	Body struct {
		Items  []ProductStockBody `json:"items" nullable:"false" doc:"Products with stock, above or below zero, the most valuable first."`
		Total  int64              `json:"total" doc:"Total products in the report."`
		Totals StockFiguresBody   `json:"totals" doc:"Every product, not only this page."`
	}
}

type reportFileOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	Body               []byte
}

func registerReports(api huma.API, db database.Beginner) {
	security := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	operation := func(id, path, summary, description string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: http.MethodGet, Path: path, Summary: summary, Description: description,
			Tags: []string{"Reports"}, Security: security,
		}
	}
	const csvDescription = "A CSV for spreadsheets in Spanish: fields end with \";\", decimals with \",\", and it starts with a byte order mark."

	huma.Register(api, operation("report-sales", "/reports/sales", "Report sales by day",
		"Sales, returns, cost, gross profit, and payments of a period. A sale counts on the day it occurred, even if recorded later, and a return on the day it was made, so a return never changes past days."),
		func(ctx context.Context, input *ReportPeriodInput) (*SalesReportOutput, error) {
			p, err := mustPrincipal(ctx)
			if err != nil {
				return nil, err
			}
			r, err := reports.Sales(ctx, db, p.TenantID, input.period())
			if err != nil {
				return nil, mapReportError(err)
			}
			out := &SalesReportOutput{}
			out.Body.Totals = SalesFiguresBody(r.Totals)
			out.Body.Days = make([]SalesDayBody, len(r.Days))
			for i, d := range r.Days {
				out.Body.Days[i] = SalesDayBody{Date: d.Day, SalesFiguresBody: SalesFiguresBody(d.SalesFigures)}
			}
			out.Body.Payments = make([]PaymentFiguresBody, len(r.Payments))
			for i, m := range r.Payments {
				out.Body.Payments[i] = PaymentFiguresBody(m)
			}
			return out, nil
		})

	huma.Register(api, operation("report-products", "/reports/products", "Report sales and gross profit by product", ""),
		func(ctx context.Context, input *struct {
			ReportPeriodInput
			ReportSortInput
			ReportPageInput
		},
		) (*ProductSalesOutput, error) {
			p, err := mustPrincipal(ctx)
			if err != nil {
				return nil, err
			}
			page, err := reports.Products(ctx, db, p.TenantID, input.period(), reports.ProductSort(input.Sort), input.page())
			if err != nil {
				return nil, mapReportError(err)
			}
			out := &ProductSalesOutput{}
			out.Body.Total = page.Total
			out.Body.Items = make([]ProductSalesBody, len(page.Items))
			for i, r := range page.Items {
				out.Body.Items[i] = ProductSalesBody{
					ReportProductBody: reportProduct(r.Product), Quantity: r.Quantity,
					NetCents: r.NetCents, CostCents: r.CostCents, ProfitCents: r.ProfitCents, OnHand: r.OnHand,
				}
			}
			return out, nil
		})

	huma.Register(api, operation("report-unsold-products", "/reports/unsold-products", "Report products with stock and no sales", "Inactive products are included, since their stock still holds money."),
		func(ctx context.Context, input *struct {
			ReportPeriodInput
			ReportPageInput
		},
		) (*UnsoldProductsOutput, error) {
			p, err := mustPrincipal(ctx)
			if err != nil {
				return nil, err
			}
			page, err := reports.Unsold(ctx, db, p.TenantID, input.period(), input.page())
			if err != nil {
				return nil, mapReportError(err)
			}
			out := &UnsoldProductsOutput{}
			out.Body.Total = page.Total
			out.Body.Items = make([]UnsoldProductBody, len(page.Items))
			for i, r := range page.Items {
				out.Body.Items[i] = UnsoldProductBody{
					ReportProductBody: reportProduct(r.Product), OnHand: r.OnHand, ValueCents: r.ValueCents, LastSoldAt: r.LastSoldAt,
				}
			}
			return out, nil
		})

	huma.Register(api, operation("report-stock-value", "/reports/stock-value", "Report the stock of today at average cost", ""),
		func(ctx context.Context, input *ReportPageInput) (*StockValueOutput, error) {
			p, err := mustPrincipal(ctx)
			if err != nil {
				return nil, err
			}
			r, err := reports.Stock(ctx, db, p.TenantID, input.page())
			if err != nil {
				return nil, mapReportError(err)
			}
			out := &StockValueOutput{}
			out.Body.Total = r.Total
			out.Body.Totals = StockFiguresBody(r.Totals)
			out.Body.Items = make([]ProductStockBody, len(r.Items))
			for i, s := range r.Items {
				out.Body.Items[i] = ProductStockBody{
					ReportProductBody: reportProduct(s.Product), OnHand: s.OnHand, StockFiguresBody: StockFiguresBody(s.StockFigures),
				}
			}
			return out, nil
		})

	huma.Register(api, operation("download-sales-report", "/reports/sales.csv", "Download the sales report", csvDescription),
		func(ctx context.Context, input *ReportPeriodInput) (*reportFileOutput, error) {
			return reportFile(ctx, "ventas-"+input.DateFrom+"-a-"+input.DateTo, func(tenantID uuid.UUID) ([]byte, error) {
				return reports.SalesCSV(ctx, db, tenantID, input.period())
			})
		})
	huma.Register(api, operation("download-products-report", "/reports/products.csv", "Download the product report", csvDescription),
		func(ctx context.Context, input *struct {
			ReportPeriodInput
			ReportSortInput
		},
		) (*reportFileOutput, error) {
			return reportFile(ctx, "productos-"+input.DateFrom+"-a-"+input.DateTo, func(tenantID uuid.UUID) ([]byte, error) { //nolint:misspell // Spanish file name.
				return reports.ProductsCSV(ctx, db, tenantID, input.period(), reports.ProductSort(input.Sort))
			})
		})
	huma.Register(api, operation("download-unsold-products-report", "/reports/unsold-products.csv", "Download the report of unsold products", csvDescription),
		func(ctx context.Context, input *ReportPeriodInput) (*reportFileOutput, error) {
			return reportFile(ctx, "sin-ventas-"+input.DateFrom+"-a-"+input.DateTo, func(tenantID uuid.UUID) ([]byte, error) {
				return reports.UnsoldCSV(ctx, db, tenantID, input.period())
			})
		})
	huma.Register(api, operation("download-stock-value-report", "/reports/stock-value.csv", "Download the stock value report", csvDescription),
		func(ctx context.Context, _ *struct{}) (*reportFileOutput, error) {
			return reportFile(ctx, "inventario-valorizado", func(tenantID uuid.UUID) ([]byte, error) { //nolint:misspell // Spanish file name.
				return reports.StockCSV(ctx, db, tenantID)
			})
		})
}

func reportProduct(p reports.Product) ReportProductBody {
	return ReportProductBody{ProductID: p.ID, ProductName: p.Name, BaseUnit: p.BaseUnit, IsActive: p.IsActive}
}

func reportFile(ctx context.Context, name string, write func(tenantID uuid.UUID) ([]byte, error)) (*reportFileOutput, error) {
	p, err := mustPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	data, err := write(p.TenantID)
	if err != nil {
		return nil, mapReportError(err)
	}
	return &reportFileOutput{
		ContentType:        "text/csv; charset=utf-8",
		ContentDisposition: `attachment; filename="kipu-` + name + `.csv"`,
		CacheControl:       "no-store",
		Body:               data,
	}, nil
}

func mapReportError(err error) error {
	var ve *reports.ValidationError
	if errors.As(err, &ve) {
		return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
			Location: "query." + ve.Field, Message: ve.Message,
		})
	}
	return huma.Error500InternalServerError("failed to build the report")
}
