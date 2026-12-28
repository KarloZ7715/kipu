package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalogimport"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

const (
	// importMaxBodyBytes allows a 5 MiB upload plus multipart framing overhead.
	importMaxBodyBytes = catalogimport.MaxFileSizeBytes + 256*1024
	// importBodyReadTimeout stays within the HTTP server's 15s ReadTimeout.
	importBodyReadTimeout = 14 * time.Second
)

type importTemplateInput struct {
	Format string `query:"format" default:"xlsx" enum:"xlsx,csv" doc:"Template format (xlsx or csv)."`
}

type importTemplateOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	Body               []byte
}

type importFileForm struct {
	File huma.FormFile `form:"file" required:"true" doc:"XLSX or CSV file to import (max 5 MB, 5,000 rows)."`
}

type importUploadInput struct {
	RawBody huma.MultipartFormFiles[importFileForm]
}

// ImportRowErrorBody represents a single row-level validation error.
type ImportRowErrorBody struct {
	Row        int    `json:"row" doc:"1-based spreadsheet row or CSV line number."`
	Column     string `json:"column" doc:"Canonical column key where the error occurred."`
	Code       string `json:"code" doc:"Stable error code for frontend translation."`
	Value      string `json:"value,omitempty" doc:"Offending cell value, when applicable."`
	RelatedRow int    `json:"related_row,omitempty" doc:"Earlier row number that conflicts with this row."`
}

// ImportRowWarningBody represents a non-blocking row-level warning.
type ImportRowWarningBody struct {
	Row    int    `json:"row" doc:"1-based spreadsheet row or CSV line number."`
	Column string `json:"column" doc:"Canonical column key."`
	Code   string `json:"code" doc:"Stable warning code."`
	Value  string `json:"value,omitempty" doc:"Cell value that triggered the warning."`
}

// ImportSampleRowBody shows a normalized row for pre-commit verification.
type ImportSampleRowBody struct {
	Row               int    `json:"row" doc:"1-based row number."`
	ProductName       string `json:"product_name" doc:"Normalized product name."`
	Category          string `json:"category,omitempty" doc:"Resolved category name."`
	BaseUnit          string `json:"base_unit" doc:"Canonical base inventory unit."`
	Presentation      string `json:"presentation" doc:"Presentation name."`
	ConversionFactor  string `json:"conversion_factor" doc:"Base units per presentation."`
	Barcode           string `json:"barcode,omitempty" doc:"Normalized barcode."`
	SalePriceCents    int64  `json:"sale_price_cents" doc:"Sale price in minor currency units (cents)."`
	TaxType           string `json:"tax_type" doc:"Colombian tax classification."`
	TaxRate           string `json:"tax_rate" doc:"Tax rate percentage."`
	InitialCostMicros *int64 `json:"initial_cost_micros,omitempty" doc:"Converted base-unit initial cost in millionths of a peso."`
	InitialStockMilli *int64 `json:"initial_stock_milli,omitempty" doc:"Converted base-unit initial stock in thousandths."`
	LotCode           string `json:"lot_code,omitempty" doc:"Normalized lot code."`
	ExpiresOn         string `json:"expires_on,omitempty" doc:"Expiry date of the lot (YYYY-MM-DD)."`
	RequiresLot       bool   `json:"requires_lot" doc:"Whether the product will be tracked by lot."`
	IsMedicine        bool   `json:"is_medicine" doc:"Whether the product is a medicine."`
}

// ImportSummaryBody aggregates counts from a validation dry-run.
type ImportSummaryBody struct {
	Rows              int      `json:"rows" doc:"Total non-empty data rows."`
	Products          int      `json:"products" doc:"Distinct products to create."`
	Presentations     int      `json:"presentations" doc:"Presentations to create."`
	NewCategories     []string `json:"new_categories" nullable:"false" doc:"Category names that will be created."`
	ProductsWithStock int      `json:"products_with_stock" doc:"Distinct products that include opening stock."`
}

// ImportValidationBody is the dry-run validation report.
type ImportValidationBody struct {
	Valid      bool                   `json:"valid" doc:"True when the file can be imported with zero blocking errors."`
	Summary    ImportSummaryBody      `json:"summary" doc:"Aggregated counts for the uploaded file."`
	Errors     []ImportRowErrorBody   `json:"errors" nullable:"false" doc:"Blocking row errors (capped at 500)."`
	ErrorCount int                    `json:"error_count" doc:"Total number of blocking errors found."`
	Warnings   []ImportRowWarningBody `json:"warnings" nullable:"false" doc:"Non-blocking warnings."`
	Sample     []ImportSampleRowBody  `json:"sample" nullable:"false" doc:"Up to 20 normalized rows for visual verification."`
}

// ImportValidationOutput wraps ImportValidationBody.
type ImportValidationOutput struct {
	Body ImportValidationBody
}

// ImportCommitBody reports how many records were created by a bulk import.
type ImportCommitBody struct {
	CategoriesCreated    int `json:"categories_created" doc:"New categories created."`
	ProductsCreated      int `json:"products_created" doc:"New products created."`
	PresentationsCreated int `json:"presentations_created" doc:"New presentations created."`
	BatchesCreated       int `json:"batches_created" doc:"New lots created."`
	MovementsCreated     int `json:"movements_created" doc:"Opening initial_stock kardex movements written."`
	BalancesCreated      int `json:"balances_created" doc:"Opening stock balances created."`
}

// ImportCommitOutput wraps ImportCommitBody.
type ImportCommitOutput struct {
	Body ImportCommitBody
}

func registerCatalogImport(api huma.API, db database.Beginner) {
	catalogAdmins := requireRoles(auth.RoleOwner, auth.RoleAdmin)

	huma.Register(api, huma.Operation{
		OperationID: "download-catalog-import-template",
		Method:      http.MethodGet,
		Path:        "/catalog/import/template",
		Summary:     "Download bulk catalog import template",
		Tags:        []string{"Catalog"},
		Security:    catalogAdmins,
	}, func(_ context.Context, input *importTemplateInput) (*importTemplateOutput, error) {
		if input.Format == "csv" {
			data, err := catalogimport.GenerateCSV()
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to generate CSV template")
			}
			return &importTemplateOutput{
				ContentType:        "text/csv; charset=utf-8",
				ContentDisposition: `attachment; filename="kipu-plantilla-catalogo.csv"`,
				CacheControl:       "no-store",
				Body:               data,
			}, nil
		}

		data, err := catalogimport.GenerateXLSX()
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to generate XLSX template")
		}
		return &importTemplateOutput{
			ContentType:        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
			ContentDisposition: `attachment; filename="kipu-plantilla-catalogo.xlsx"`,
			CacheControl:       "no-store",
			Body:               data,
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:     "validate-catalog-import",
		Method:          http.MethodPost,
		Path:            "/catalog/import/validate",
		Summary:         "Validate a bulk catalog import file without writing",
		Tags:            []string{"Catalog"},
		Security:        catalogAdmins,
		MaxBodyBytes:    importMaxBodyBytes,
		BodyReadTimeout: importBodyReadTimeout,
	}, func(ctx context.Context, input *importUploadInput) (*ImportValidationOutput, error) {
		principal, data, err := readImportUpload(ctx, input)
		if err != nil {
			return nil, err
		}

		report, err := catalogimport.Validate(ctx, db, principal.TenantID, data)
		if err != nil {
			return nil, mapImportError(err)
		}
		return &ImportValidationOutput{Body: validationReportToBody(report)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:     "commit-catalog-import",
		Method:          http.MethodPost,
		Path:            "/catalog/import",
		Summary:         "Import validated catalog products and initial stock atomically",
		Tags:            []string{"Catalog"},
		Security:        catalogAdmins,
		DefaultStatus:   http.StatusCreated,
		MaxBodyBytes:    importMaxBodyBytes,
		BodyReadTimeout: importBodyReadTimeout,
	}, func(ctx context.Context, input *importUploadInput) (*ImportCommitOutput, error) {
		principal, data, err := readImportUpload(ctx, input)
		if err != nil {
			return nil, err
		}

		res, err := catalogimport.Commit(ctx, db, principal.TenantID, data)
		if err != nil {
			return nil, mapImportError(err)
		}
		return &ImportCommitOutput{Body: ImportCommitBody(res)}, nil
	})
}

func readImportUpload(ctx context.Context, input *importUploadInput) (auth.Principal, []byte, error) {
	if input.RawBody.Form != nil {
		defer func() { _ = input.RawBody.Form.RemoveAll() }()
	}
	principal, err := mustPrincipal(ctx)
	if err != nil {
		return auth.Principal{}, nil, err
	}
	data, err := readUploadedImportFile(input.RawBody.Data().File)
	return principal, data, err
}

func readUploadedImportFile(file huma.FormFile) ([]byte, error) {
	if !file.IsSet {
		return nil, huma.Error422UnprocessableEntity("file is required")
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, catalogimport.MaxFileSizeBytes+1))
	if err != nil {
		return nil, huma.Error400BadRequest("could not read uploaded file")
	}
	if len(data) > catalogimport.MaxFileSizeBytes {
		return nil, huma.Error413RequestEntityTooLarge("file exceeds 5 MB limit")
	}
	return data, nil
}

func mapImportError(err error) error {
	var fe *catalogimport.FileError
	if errors.As(err, &fe) {
		detail := &huma.ErrorDetail{
			Location: fe.Code,
			Message:  fe.Message,
		}
		if len(fe.MissingHeaders) > 0 {
			detail.Value = fe.MissingHeaders
		}
		if fe.Code == catalogimport.CodeLotsModuleDisabled {
			return huma.Error403Forbidden(fe.Message, detail)
		}
		return huma.Error422UnprocessableEntity(fe.Message, detail)
	}

	var ce *catalogimport.ConflictError
	if errors.As(err, &ce) {
		shown := ce.Report.Errors[:min(len(ce.Report.Errors), 20)]
		details := make([]error, 0, len(shown))
		for _, re := range shown {
			details = append(details, &huma.ErrorDetail{
				Location: fmt.Sprintf("row.%d.%s", re.Row, re.Column),
				Message:  re.Code,
				Value:    re.Value,
			})
		}
		return huma.Error409Conflict("import file has validation errors or conflicts; re-validate before importing", details...)
	}

	return huma.Error500InternalServerError("unexpected error processing catalog import")
}

func validationReportToBody(r catalogimport.ValidationReport) ImportValidationBody {
	errs := make([]ImportRowErrorBody, len(r.Errors))
	for i, e := range r.Errors {
		errs[i] = ImportRowErrorBody(e)
	}
	warns := make([]ImportRowWarningBody, len(r.Warnings))
	for i, w := range r.Warnings {
		warns[i] = ImportRowWarningBody(w)
	}
	sample := make([]ImportSampleRowBody, len(r.Sample))
	for i, s := range r.Sample {
		sample[i] = ImportSampleRowBody(s)
	}

	return ImportValidationBody{
		Valid:      r.Valid,
		Summary:    ImportSummaryBody(r.Summary),
		Errors:     errs,
		ErrorCount: r.ErrorCount,
		Warnings:   warns,
		Sample:     sample,
	}
}
