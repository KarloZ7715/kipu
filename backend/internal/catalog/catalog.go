// Package catalog implements tenant-scoped CRUD and search over categories,
// products, and product presentations.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	MaxNameLength    = 120
	MaxBarcodeLength = 64

	DefaultProductLimit = 50
	MaxProductLimit     = 200
	DefaultSearchLimit  = 20
	MaxSearchLimit      = 50

	qtyIntDigits  = 11
	qtyScale      = 3
	rateIntDigits = 3
	rateScale     = 2

	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"

	constraintCategoryName     = "categories_tenant_id_name_key"
	constraintPresentationName = "product_presentations_tenant_id_product_id_name_key"
	constraintBarcode          = "product_presentations_tenant_barcode_key"
	constraintProductCategory  = "products_tenant_id_category_id_fkey"
	constraintPresProduct      = "product_presentations_tenant_id_product_id_fkey"
)

var (
	ErrNotFound         = errors.New("catalog: not found")
	ErrDuplicateName    = errors.New("catalog: duplicate name")
	ErrDuplicateBarcode = errors.New("catalog: duplicate barcode")
	ErrCategoryNotFound = errors.New("catalog: category not found")
	ErrProductNotFound  = errors.New("catalog: product not found")
	ErrInUse            = errors.New("catalog: resource is in use and cannot be deleted")
	ErrInvalidInput     = errors.New("catalog: invalid input")
)

// ValidationError reports a field-level validation failure wrapping ErrInvalidInput.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("catalog: %s: %s", e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error { return ErrInvalidInput }

func invalid(field, msg string) error {
	return &ValidationError{Field: field, Message: msg}
}

// Category is a tenant-scoped product category.
type Category struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Product is a tenant-scoped catalog item tracked in BaseUnit.
type Product struct {
	ID                 uuid.UUID
	CategoryID         *uuid.UUID
	Name               string
	BaseUnit           string
	MinStock           string
	AllowNegativeStock *bool
	IsActive           bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ProductDetail is a product with its presentations.
type ProductDetail struct {
	Product
	Presentations []Presentation
}

// Presentation is a sellable form of a product with its conversion factor and tax rules.
type Presentation struct {
	ID               uuid.UUID
	ProductID        uuid.UUID
	Name             string
	ConversionFactor string
	Barcode          *string
	SalePriceCents   int64
	PriceIncludesTax bool
	TaxType          string
	TaxRate          string
	IsActive         bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// LookupResult is a presentation joined with its product for barcode lookup and POS search.
type LookupResult struct {
	PresentationID       uuid.UUID
	ProductID            uuid.UUID
	ProductName          string
	BaseUnit             string
	ProductIsActive      bool
	PresentationName     string
	ConversionFactor     string
	Barcode              *string
	SalePriceCents       int64
	PriceIncludesTax     bool
	TaxType              string
	TaxRate              string
	PresentationIsActive bool
	Sellable             bool
}

// ListProductsFilter controls filtering and pagination for ListProducts.
type ListProductsFilter struct {
	Query      string
	CategoryID *uuid.UUID
	IsActive   *bool
	Limit      int32
	Offset     int32
}

// ProductPage is a paginated list of products with total count.
type ProductPage struct {
	Items []Product
	Total int64
}

// ProductInput holds validated fields for creating or updating a product.
type ProductInput struct {
	CategoryID         *uuid.UUID
	Name               string
	BaseUnit           string
	MinStock           string
	AllowNegativeStock *bool
	IsActive           bool
}

// PresentationInput holds validated fields for creating or updating a presentation.
type PresentationInput struct {
	Name             string
	ConversionFactor string
	Barcode          *string
	SalePriceCents   int64
	PriceIncludesTax bool
	TaxType          string
	TaxRate          string
	IsActive         bool
}

// IsValidBaseUnit reports whether unit matches the products.base_unit CHECK constraint.
func IsValidBaseUnit(unit string) bool {
	switch unit {
	case "unit", "kg", "g", "l", "ml", "m":
		return true
	default:
		return false
	}
}

// ListCategories returns all categories for tenantID ordered by name.
func ListCategories(ctx context.Context, db database.Beginner, tenantID uuid.UUID) ([]Category, error) {
	var out []Category
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		rows, err := store.New(tx).ListCategories(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("catalog: list categories: %w", err)
		}
		out = make([]Category, 0, len(rows))
		for _, r := range rows {
			out = append(out, categoryFromStore(r))
		}
		return nil
	})
	return out, err
}

// GetCategory returns a single category by ID within tenantID.
func GetCategory(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) (Category, error) {
	var out Category
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).GetCategory(ctx, store.GetCategoryParams{TenantID: tenantID, ID: id})
		if err != nil {
			return mapReadError("get category", err)
		}
		out = categoryFromStore(row)
		return nil
	})
	return out, err
}

// CreateCategory inserts a new category within tenantID.
func CreateCategory(ctx context.Context, db database.Beginner, tenantID uuid.UUID, name string) (Category, error) {
	cleanName, err := normalizeName("name", name)
	if err != nil {
		return Category{}, err
	}

	var out Category
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).CreateCategory(ctx, store.CreateCategoryParams{
			TenantID: tenantID,
			Name:     cleanName,
		})
		if err != nil {
			return mapWriteError("create category", err)
		}
		out = categoryFromStore(row)
		return nil
	})
	return out, err
}

// UpdateCategory renames a category within tenantID.
func UpdateCategory(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID, name string) (Category, error) {
	cleanName, err := normalizeName("name", name)
	if err != nil {
		return Category{}, err
	}

	var out Category
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).UpdateCategory(ctx, store.UpdateCategoryParams{
			TenantID: tenantID,
			ID:       id,
			Name:     cleanName,
		})
		if err != nil {
			return mapWriteError("update category", err)
		}
		out = categoryFromStore(row)
		return nil
	})
	return out, err
}

// DeleteCategory deletes a category within tenantID, uncategorizing its products.
func DeleteCategory(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) error {
	return database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		n, err := store.New(tx).DeleteCategory(ctx, store.DeleteCategoryParams{TenantID: tenantID, ID: id})
		if err != nil {
			return mapDeleteError("delete category", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListProducts returns a filtered, paginated page of products and its total count.
func ListProducts(ctx context.Context, db database.Beginner, tenantID uuid.UUID, f ListProductsFilter) (ProductPage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultProductLimit
	}
	if limit > MaxProductLimit {
		return ProductPage{}, invalid("limit", fmt.Sprintf("must be at most %d", MaxProductLimit))
	}
	if f.Offset < 0 {
		return ProductPage{}, invalid("offset", "must be non-negative")
	}

	var qLike, qExact *string
	if trimmed := strings.TrimSpace(f.Query); trimmed != "" {
		if !isValidText(trimmed) {
			return ProductPage{}, invalid("q", "must be valid UTF-8 without NUL bytes")
		}
		like := "%" + escapeLike(trimmed) + "%"
		qLike = &like
		qExact = &trimmed
	}

	var page ProductPage
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountProductsFiltered(ctx, store.CountProductsFilteredParams{
			TenantID:   tenantID,
			CategoryID: f.CategoryID,
			IsActive:   f.IsActive,
			QLike:      qLike,
			QExact:     qExact,
		})
		if err != nil {
			return fmt.Errorf("catalog: count products: %w", err)
		}

		rows, err := q.ListProductsFiltered(ctx, store.ListProductsFilteredParams{
			TenantID:   tenantID,
			CategoryID: f.CategoryID,
			IsActive:   f.IsActive,
			QLike:      qLike,
			QExact:     qExact,
			PageLimit:  limit,
			PageOffset: f.Offset,
		})
		if err != nil {
			return fmt.Errorf("catalog: list products: %w", err)
		}

		items := make([]Product, 0, len(rows))
		for _, r := range rows {
			p, err := productFromStore(r)
			if err != nil {
				return err
			}
			items = append(items, p)
		}
		page = ProductPage{Items: items, Total: total}
		return nil
	})
	return page, err
}

// GetProduct returns a product and its presentations within tenantID.
func GetProduct(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) (ProductDetail, error) {
	var detail ProductDetail
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetProduct(ctx, store.GetProductParams{TenantID: tenantID, ID: id})
		if err != nil {
			return mapReadError("get product", err)
		}
		p, err := productFromStore(row)
		if err != nil {
			return err
		}

		presRows, err := q.ListPresentationsByProduct(ctx, store.ListPresentationsByProductParams{
			TenantID:  tenantID,
			ProductID: id,
		})
		if err != nil {
			return fmt.Errorf("catalog: list product presentations: %w", err)
		}
		presentations := make([]Presentation, 0, len(presRows))
		for _, pr := range presRows {
			pres, err := presentationFromStore(pr)
			if err != nil {
				return err
			}
			presentations = append(presentations, pres)
		}

		detail = ProductDetail{Product: p, Presentations: presentations}
		return nil
	})
	return detail, err
}

// CreateProduct validates and inserts a new product within tenantID.
func CreateProduct(ctx context.Context, db database.Beginner, tenantID uuid.UUID, in ProductInput) (Product, error) {
	cleanName, minStock, err := validateProductInput(in)
	if err != nil {
		return Product{}, err
	}

	var out Product
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).CreateProduct(ctx, store.CreateProductParams{
			TenantID:           tenantID,
			CategoryID:         in.CategoryID,
			Name:               cleanName,
			BaseUnit:           in.BaseUnit,
			MinStock:           minStock,
			AllowNegativeStock: in.AllowNegativeStock,
		})
		if err != nil {
			return mapWriteError("create product", err)
		}
		out, err = productFromStore(row)
		return err
	})
	return out, err
}

// UpdateProduct validates and replaces a product within tenantID.
func UpdateProduct(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID, in ProductInput) (Product, error) {
	cleanName, minStock, err := validateProductInput(in)
	if err != nil {
		return Product{}, err
	}

	var out Product
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).UpdateProduct(ctx, store.UpdateProductParams{
			TenantID:           tenantID,
			ID:                 id,
			CategoryID:         in.CategoryID,
			Name:               cleanName,
			BaseUnit:           in.BaseUnit,
			MinStock:           minStock,
			AllowNegativeStock: in.AllowNegativeStock,
			IsActive:           in.IsActive,
		})
		if err != nil {
			return mapWriteError("update product", err)
		}
		out, err = productFromStore(row)
		return err
	})
	return out, err
}

// DeleteProduct deletes a product (and cascades to its presentations) within tenantID.
func DeleteProduct(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) error {
	return database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		n, err := store.New(tx).DeleteProduct(ctx, store.DeleteProductParams{TenantID: tenantID, ID: id})
		if err != nil {
			return mapDeleteError("delete product", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListPresentationsByProduct returns all presentations of productID within tenantID.
// It returns ErrNotFound if the product does not exist in tenantID.
func ListPresentationsByProduct(ctx context.Context, db database.Beginner, tenantID, productID uuid.UUID) ([]Presentation, error) {
	var out []Presentation
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.GetProduct(ctx, store.GetProductParams{TenantID: tenantID, ID: productID}); err != nil {
			return mapReadError("get product", err)
		}

		rows, err := q.ListPresentationsByProduct(ctx, store.ListPresentationsByProductParams{
			TenantID:  tenantID,
			ProductID: productID,
		})
		if err != nil {
			return fmt.Errorf("catalog: list presentations: %w", err)
		}
		out = make([]Presentation, 0, len(rows))
		for _, r := range rows {
			p, err := presentationFromStore(r)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// GetPresentation returns a single presentation by ID within tenantID.
func GetPresentation(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) (Presentation, error) {
	var out Presentation
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).GetPresentation(ctx, store.GetPresentationParams{TenantID: tenantID, ID: id})
		if err != nil {
			return mapReadError("get presentation", err)
		}
		out, err = presentationFromStore(row)
		return err
	})
	return out, err
}

// CreatePresentation validates and inserts a new presentation for productID within tenantID.
func CreatePresentation(ctx context.Context, db database.Beginner, tenantID, productID uuid.UUID, in PresentationInput) (Presentation, error) {
	v, err := validatePresentationInput(in)
	if err != nil {
		return Presentation{}, err
	}

	var out Presentation
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).CreatePresentation(ctx, store.CreatePresentationParams{
			TenantID:         tenantID,
			ProductID:        productID,
			Name:             v.name,
			ConversionFactor: v.conversionFactor,
			Barcode:          v.barcode,
			SalePriceCents:   in.SalePriceCents,
			PriceIncludesTax: in.PriceIncludesTax,
			TaxType:          in.TaxType,
			TaxRate:          v.taxRate,
		})
		if err != nil {
			return mapWriteError("create presentation", err)
		}
		out, err = presentationFromStore(row)
		return err
	})
	return out, err
}

// UpdatePresentation validates and replaces a presentation within tenantID.
func UpdatePresentation(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID, in PresentationInput) (Presentation, error) {
	v, err := validatePresentationInput(in)
	if err != nil {
		return Presentation{}, err
	}

	var out Presentation
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).UpdatePresentation(ctx, store.UpdatePresentationParams{
			TenantID:         tenantID,
			ID:               id,
			Name:             v.name,
			ConversionFactor: v.conversionFactor,
			Barcode:          v.barcode,
			SalePriceCents:   in.SalePriceCents,
			PriceIncludesTax: in.PriceIncludesTax,
			TaxType:          in.TaxType,
			TaxRate:          v.taxRate,
			IsActive:         in.IsActive,
		})
		if err != nil {
			return mapWriteError("update presentation", err)
		}
		out, err = presentationFromStore(row)
		return err
	})
	return out, err
}

// DeletePresentation deletes a presentation within tenantID.
func DeletePresentation(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) error {
	return database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		n, err := store.New(tx).DeletePresentation(ctx, store.DeletePresentationParams{TenantID: tenantID, ID: id})
		if err != nil {
			return mapDeleteError("delete presentation", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// LookupByBarcode resolves a barcode within tenantID to its exact presentation
// and product, including inactive rows so back-office users can see why a
// barcode is reserved. Callers in POS check LookupResult.Sellable.
func LookupByBarcode(ctx context.Context, db database.Beginner, tenantID uuid.UUID, code string) (LookupResult, error) {
	cleanCode, err := validateBarcodeString("code", code)
	if err != nil {
		return LookupResult{}, err
	}

	var out LookupResult
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).GetPresentationByBarcode(ctx, store.GetPresentationByBarcodeParams{
			TenantID: tenantID,
			Barcode:  &cleanCode,
		})
		if err != nil {
			return mapReadError("lookup barcode", err)
		}
		out, err = lookupFromBarcodeRow(row)
		return err
	})
	return out, err
}

// SearchSellable finds active presentations of active products matching query
// by exact barcode or case-insensitive product/presentation name.
func SearchSellable(ctx context.Context, db database.Beginner, tenantID uuid.UUID, query string, limit int32) ([]LookupResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, invalid("q", "must not be empty")
	}
	if !isValidText(trimmed) {
		return nil, invalid("q", "must be valid UTF-8 without NUL bytes")
	}
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	if limit > MaxSearchLimit {
		return nil, invalid("limit", fmt.Sprintf("must be at most %d", MaxSearchLimit))
	}

	like := "%" + escapeLike(trimmed) + "%"
	var out []LookupResult
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		rows, err := store.New(tx).SearchSellablePresentations(ctx, store.SearchSellablePresentationsParams{
			TenantID:  tenantID,
			QExact:    trimmed,
			QLike:     like,
			PageLimit: limit,
		})
		if err != nil {
			return fmt.Errorf("catalog: search sellable: %w", err)
		}
		out = make([]LookupResult, 0, len(rows))
		for _, r := range rows {
			item, err := lookupFromSearchRow(r)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return nil
	})
	return out, err
}

func validateProductInput(in ProductInput) (string, pgtype.Numeric, error) {
	cleanName, err := normalizeName("name", in.Name)
	if err != nil {
		return "", pgtype.Numeric{}, err
	}
	if !IsValidBaseUnit(in.BaseUnit) {
		return "", pgtype.Numeric{}, invalid("base_unit", "must be one of: unit, kg, g, l, ml, m")
	}
	minStockStr := in.MinStock
	if minStockStr == "" {
		minStockStr = "0"
	}
	_, minStock, err := parseDecimal(minStockStr, qtyIntDigits, qtyScale)
	if err != nil {
		return "", pgtype.Numeric{}, invalid("min_stock", err.Error())
	}
	return cleanName, minStock, nil
}

type validatedPresentation struct {
	name             string
	conversionFactor pgtype.Numeric
	barcode          *string
	taxRate          pgtype.Numeric
}

func validatePresentationInput(in PresentationInput) (validatedPresentation, error) {
	cleanName, err := normalizeName("name", in.Name)
	if err != nil {
		return validatedPresentation{}, err
	}
	factorMilli, factorNum, err := parseDecimal(in.ConversionFactor, qtyIntDigits, qtyScale)
	if err != nil {
		return validatedPresentation{}, invalid("conversion_factor", err.Error())
	}
	if factorMilli <= 0 {
		return validatedPresentation{}, invalid("conversion_factor", "must be greater than zero")
	}
	cleanBarcode, err := normalizeOptionalBarcode(in.Barcode)
	if err != nil {
		return validatedPresentation{}, err
	}
	if in.SalePriceCents < 0 {
		return validatedPresentation{}, invalid("sale_price_cents", "must be non-negative")
	}
	taxType := pos.TaxType(in.TaxType)
	if !pos.IsValidTaxType(taxType) {
		return validatedPresentation{}, invalid("tax_type", "must be one of: excluido, exento, iva_5, iva_19, inc")
	}
	rateBps, rateNum, err := parseDecimal(in.TaxRate, rateIntDigits, rateScale)
	if err != nil {
		return validatedPresentation{}, invalid("tax_rate", err.Error())
	}
	if err := pos.ValidateTax(taxType, rateBps); err != nil {
		return validatedPresentation{}, invalid("tax_rate", "does not match tax_type")
	}
	return validatedPresentation{
		name:             cleanName,
		conversionFactor: factorNum,
		barcode:          cleanBarcode,
		taxRate:          rateNum,
	}, nil
}

func normalizeName(field, raw string) (string, error) {
	if !isValidText(raw) {
		return "", invalid(field, "must be valid UTF-8 without NUL bytes")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", invalid(field, "must not be blank")
	}
	if utf8.RuneCountInString(trimmed) > MaxNameLength {
		return "", invalid(field, fmt.Sprintf("must be at most %d characters", MaxNameLength))
	}
	return trimmed, nil
}

func isValidText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func normalizeOptionalBarcode(raw *string) (*string, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	clean, err := validateBarcodeString("barcode", *raw)
	if err != nil {
		return nil, err
	}
	return &clean, nil
}

func validateBarcodeString(field, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", invalid(field, "must not be blank")
	}
	if len(trimmed) > MaxBarcodeLength {
		return "", invalid(field, fmt.Sprintf("must be at most %d characters", MaxBarcodeLength))
	}
	for i := range len(trimmed) {
		if trimmed[i] < 0x20 || trimmed[i] > 0x7E {
			return "", invalid(field, "must contain only printable ASCII characters")
		}
	}
	return trimmed, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}

func mapReadError(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("catalog: %s: %w", op, err)
}

func mapWriteError(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgUniqueViolation:
			switch pgErr.ConstraintName {
			case constraintCategoryName, constraintPresentationName:
				return ErrDuplicateName
			case constraintBarcode:
				return ErrDuplicateBarcode
			}
		case pgForeignKeyViolation:
			switch pgErr.ConstraintName {
			case constraintProductCategory:
				return ErrCategoryNotFound
			case constraintPresProduct:
				return ErrProductNotFound
			}
		}
	}
	return fmt.Errorf("catalog: %s: %w", op, err)
}

func mapDeleteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation {
		return ErrInUse
	}
	return fmt.Errorf("catalog: %s: %w", op, err)
}

func categoryFromStore(r store.Category) Category {
	return Category{
		ID:        r.ID,
		Name:      r.Name,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func productFromStore(r store.Product) (Product, error) {
	minStock, err := formatNumeric(r.MinStock, qtyScale)
	if err != nil {
		return Product{}, err
	}
	return Product{
		ID:                 r.ID,
		CategoryID:         r.CategoryID,
		Name:               r.Name,
		BaseUnit:           r.BaseUnit,
		MinStock:           minStock,
		AllowNegativeStock: r.AllowNegativeStock,
		IsActive:           r.IsActive,
		CreatedAt:          r.CreatedAt,
		UpdatedAt:          r.UpdatedAt,
	}, nil
}

func presentationFromStore(r store.ProductPresentation) (Presentation, error) {
	factor, err := formatNumeric(r.ConversionFactor, qtyScale)
	if err != nil {
		return Presentation{}, err
	}
	taxRate, err := formatNumeric(r.TaxRate, rateScale)
	if err != nil {
		return Presentation{}, err
	}
	return Presentation{
		ID:               r.ID,
		ProductID:        r.ProductID,
		Name:             r.Name,
		ConversionFactor: factor,
		Barcode:          r.Barcode,
		SalePriceCents:   r.SalePriceCents,
		PriceIncludesTax: r.PriceIncludesTax,
		TaxType:          r.TaxType,
		TaxRate:          taxRate,
		IsActive:         r.IsActive,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}, nil
}

func lookupFromBarcodeRow(r store.GetPresentationByBarcodeRow) (LookupResult, error) {
	return buildLookupResult(
		r.PresentationID, r.ProductID, r.ProductName, r.BaseUnit, r.ProductIsActive,
		r.PresentationName, r.ConversionFactor, r.Barcode, r.SalePriceCents,
		r.PriceIncludesTax, r.TaxType, r.TaxRate, r.PresentationIsActive,
	)
}

func lookupFromSearchRow(r store.SearchSellablePresentationsRow) (LookupResult, error) {
	return buildLookupResult(
		r.PresentationID, r.ProductID, r.ProductName, r.BaseUnit, r.ProductIsActive,
		r.PresentationName, r.ConversionFactor, r.Barcode, r.SalePriceCents,
		r.PriceIncludesTax, r.TaxType, r.TaxRate, r.PresentationIsActive,
	)
}

func buildLookupResult(
	presentationID, productID uuid.UUID,
	productName, baseUnit string,
	productIsActive bool,
	presentationName string,
	conversionFactor pgtype.Numeric,
	barcode *string,
	salePriceCents int64,
	priceIncludesTax bool,
	taxType string,
	taxRate pgtype.Numeric,
	presentationIsActive bool,
) (LookupResult, error) {
	factor, err := formatNumeric(conversionFactor, qtyScale)
	if err != nil {
		return LookupResult{}, err
	}
	rate, err := formatNumeric(taxRate, rateScale)
	if err != nil {
		return LookupResult{}, err
	}
	return LookupResult{
		PresentationID:       presentationID,
		ProductID:            productID,
		ProductName:          productName,
		BaseUnit:             baseUnit,
		ProductIsActive:      productIsActive,
		PresentationName:     presentationName,
		ConversionFactor:     factor,
		Barcode:              barcode,
		SalePriceCents:       salePriceCents,
		PriceIncludesTax:     priceIncludesTax,
		TaxType:              taxType,
		TaxRate:              rate,
		PresentationIsActive: presentationIsActive,
		Sellable:             productIsActive && presentationIsActive,
	}, nil
}
