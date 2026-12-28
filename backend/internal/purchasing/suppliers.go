package purchasing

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
	"golang.org/x/text/unicode/norm"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	MaxNameLength    = 120
	MaxNITLength     = 32
	MaxContactLength = 120
	MaxAddressLength = 240
	MaxInvoiceLength = 64

	DefaultLimit    = 50
	MaxLimit        = 200
	MaxSearchTokens = 10
	MaxItemsPerDoc  = 200

	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"

	constraintSupplierName    = "suppliers_tenant_name_key"
	constraintSupplierNIT     = "suppliers_tenant_nit_key"
	constraintPurchaseInvoice = "purchases_supplier_invoice_key"
	constraintPurchasePK      = "purchases_pkey"
	constraintReversalOnce    = "purchase_reversals_purchase_key"
	constraintReversalOf      = "purchase_reversals_purchase_fkey"
)

var (
	ErrNotFound            = errors.New("purchasing: not found")
	ErrDuplicateName       = errors.New("purchasing: duplicate supplier name")
	ErrDuplicateNIT        = errors.New("purchasing: duplicate supplier NIT")
	ErrDuplicateInvoice    = errors.New("purchasing: duplicate supplier invoice number")
	ErrDuplicatePurchaseID = errors.New("purchasing: duplicate purchase ID")
	ErrAlreadyReversed     = errors.New("purchasing: purchase is already reversed")
	ErrCatalogChanged      = errors.New("purchasing: catalog changed concurrently, retry")
	ErrInvalidInput        = errors.New("purchasing: invalid input")
)

// ValidationError reports a field-level validation failure wrapping ErrInvalidInput.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("purchasing: %s: %s", e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error { return ErrInvalidInput }

// ConflictError wraps a conflict sentinel with the request field path.
type ConflictError struct {
	Field string
	Err   error
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("purchasing: %s: %v", e.Field, e.Err)
}

func (e *ConflictError) Unwrap() error { return e.Err }

func invalid(field, msg string) error {
	return &ValidationError{Field: field, Message: msg}
}

// Supplier is a tenant-scoped merchandise supplier.
type Supplier struct {
	ID          uuid.UUID
	Name        string
	NIT         *string
	ContactName *string
	Phone       *string
	Email       *string
	Address     *string
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SupplierInput holds fields for creating or updating a supplier.
type SupplierInput struct {
	Name        string
	NIT         *string
	ContactName *string
	Phone       *string
	Email       *string
	Address     *string
	IsActive    bool
}

// ListSuppliersFilter controls search, active filter, and pagination.
type ListSuppliersFilter struct {
	Query    string
	IsActive *bool
	Limit    int32
	Offset   int32
}

// SupplierPage is a paginated list of suppliers.
type SupplierPage struct {
	Items []Supplier
	Total int64
}

// ListSuppliers returns a filtered, paginated page of suppliers within tenantID.
func ListSuppliers(ctx context.Context, db database.Beginner, tenantID uuid.UUID, f ListSuppliersFilter) (SupplierPage, error) {
	limit, err := normalizeLimit(f.Limit)
	if err != nil {
		return SupplierPage{}, err
	}
	if f.Offset < 0 {
		return SupplierPage{}, invalid("offset", "must be non-negative")
	}

	qPatterns := []string{}
	if trimmed := strings.TrimSpace(f.Query); trimmed != "" {
		if !isValidText(trimmed) {
			return SupplierPage{}, invalid("q", "must be valid UTF-8 without NUL bytes")
		}
		qPatterns = buildSearchPatterns(trimmed)
	}

	var page SupplierPage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountSuppliersFiltered(ctx, store.CountSuppliersFilteredParams{
			TenantID:  tenantID,
			IsActive:  f.IsActive,
			QPatterns: qPatterns,
		})
		if err != nil {
			return fmt.Errorf("purchasing: count suppliers: %w", err)
		}
		rows, err := q.ListSuppliersFiltered(ctx, store.ListSuppliersFilteredParams{
			TenantID:   tenantID,
			IsActive:   f.IsActive,
			QPatterns:  qPatterns,
			PageLimit:  limit,
			PageOffset: f.Offset,
		})
		if err != nil {
			return fmt.Errorf("purchasing: list suppliers: %w", err)
		}
		items := make([]Supplier, len(rows))
		for i, r := range rows {
			items[i] = supplierFromStore(r)
		}
		page = SupplierPage{Items: items, Total: total}
		return nil
	})
	return page, err
}

// GetSupplier returns a single supplier by ID within tenantID.
func GetSupplier(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID) (Supplier, error) {
	var out Supplier
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).GetSupplier(ctx, store.GetSupplierParams{TenantID: tenantID, ID: id})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("purchasing: get supplier: %w", err)
		}
		out = supplierFromStore(row)
		return nil
	})
	return out, err
}

// CreateSupplier validates and inserts a new supplier within tenantID.
func CreateSupplier(ctx context.Context, db database.Beginner, tenantID uuid.UUID, in SupplierInput) (Supplier, error) {
	v, err := validateSupplierInput(in)
	if err != nil {
		return Supplier{}, err
	}

	var out Supplier
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).CreateSupplier(ctx, store.CreateSupplierParams{
			TenantID:    tenantID,
			Name:        v.name,
			Nit:         v.nit,
			ContactName: v.contactName,
			Phone:       v.phone,
			Email:       v.email,
			Address:     v.address,
		})
		if err != nil {
			return mapSupplierWriteError("create supplier", err)
		}
		out = supplierFromStore(row)
		return nil
	})
	return out, err
}

// UpdateSupplier validates and replaces a supplier (including is_active) within tenantID.
func UpdateSupplier(ctx context.Context, db database.Beginner, tenantID, id uuid.UUID, in SupplierInput) (Supplier, error) {
	v, err := validateSupplierInput(in)
	if err != nil {
		return Supplier{}, err
	}

	var out Supplier
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := store.New(tx).UpdateSupplier(ctx, store.UpdateSupplierParams{
			TenantID:    tenantID,
			ID:          id,
			Name:        v.name,
			Nit:         v.nit,
			ContactName: v.contactName,
			Phone:       v.phone,
			Email:       v.email,
			Address:     v.address,
			IsActive:    in.IsActive,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return mapSupplierWriteError("update supplier", err)
		}
		out = supplierFromStore(row)
		return nil
	})
	return out, err
}

type validatedSupplier struct {
	name        string
	nit         *string
	contactName *string
	phone       *string
	email       *string
	address     *string
}

func validateSupplierInput(in SupplierInput) (validatedSupplier, error) {
	name, err := normalizeRequiredText("name", in.Name, MaxNameLength)
	if err != nil {
		return validatedSupplier{}, err
	}
	nit, err := normalizeNIT(in.NIT)
	if err != nil {
		return validatedSupplier{}, err
	}
	contact, err := normalizeOptionalText("contact_name", in.ContactName, MaxContactLength)
	if err != nil {
		return validatedSupplier{}, err
	}
	phone, err := normalizeOptionalText("phone", in.Phone, MaxContactLength)
	if err != nil {
		return validatedSupplier{}, err
	}
	email, err := normalizeOptionalText("email", in.Email, MaxContactLength)
	if err != nil {
		return validatedSupplier{}, err
	}
	address, err := normalizeOptionalText("address", in.Address, MaxAddressLength)
	if err != nil {
		return validatedSupplier{}, err
	}
	return validatedSupplier{
		name:        name,
		nit:         nit,
		contactName: contact,
		phone:       phone,
		email:       email,
		address:     address,
	}, nil
}

func normalizeNIT(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	if !isValidText(*raw) {
		return nil, invalid("nit", "must be valid UTF-8 without NUL bytes")
	}
	// Strip dots and spaces so "900.555.111-1" and "900555111-1" deduplicate identically.
	cleaned := strings.Join(strings.Fields(strings.ReplaceAll(*raw, ".", "")), "")
	if cleaned == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(cleaned) > MaxNITLength {
		return nil, invalid("nit", fmt.Sprintf("must be at most %d characters", MaxNITLength))
	}
	return &cleaned, nil
}

func normalizeRequiredText(field, raw string, maxLen int) (string, error) {
	if !isValidText(raw) {
		return "", invalid(field, "must be valid UTF-8 without NUL bytes")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", invalid(field, "must not be blank")
	}
	if utf8.RuneCountInString(trimmed) > maxLen {
		return "", invalid(field, fmt.Sprintf("must be at most %d characters", maxLen))
	}
	return trimmed, nil
}

func normalizeOptionalText(field string, raw *string, maxLen int) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	if !isValidText(*raw) {
		return nil, invalid(field, "must be valid UTF-8 without NUL bytes")
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > maxLen {
		return nil, invalid(field, fmt.Sprintf("must be at most %d characters", maxLen))
	}
	return &trimmed, nil
}

func normalizeLimit(limit int32) (int32, error) {
	if limit <= 0 {
		return DefaultLimit, nil
	}
	if limit > MaxLimit {
		return 0, invalid("limit", fmt.Sprintf("must be at most %d", MaxLimit))
	}
	return limit, nil
}

func isValidText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func buildSearchPatterns(trimmed string) []string {
	// NFKC-normalize before escaping so fullwidth '%' or '\' cannot become
	// unescaped LIKE wildcards after PostgreSQL's f_unaccent.
	tokens := strings.Fields(norm.NFKC.String(trimmed))
	if len(tokens) == 0 {
		return []string{}
	}
	if len(tokens) > MaxSearchTokens {
		tokens = tokens[:MaxSearchTokens]
	}
	patterns := make([]string, len(tokens))
	for i, tok := range tokens {
		patterns[i] = "%" + likeEscaper.Replace(tok) + "%"
	}
	return patterns
}

func mapSupplierWriteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		switch pgErr.ConstraintName {
		case constraintSupplierName:
			return &ConflictError{Field: "name", Err: ErrDuplicateName}
		case constraintSupplierNIT:
			return &ConflictError{Field: "nit", Err: ErrDuplicateNIT}
		}
	}
	return fmt.Errorf("purchasing: %s: %w", op, err)
}

func supplierFromStore(r store.Supplier) Supplier {
	return Supplier{
		ID:          r.ID,
		Name:        r.Name,
		NIT:         r.Nit,
		ContactName: r.ContactName,
		Phone:       r.Phone,
		Email:       r.Email,
		Address:     r.Address,
		IsActive:    r.IsActive,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}
