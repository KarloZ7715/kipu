package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// BatchCategoryInput describes a category to create in BatchCreate.
type BatchCategoryInput struct {
	ID   uuid.UUID
	Name string
}

// BatchProductInput describes a product to create in BatchCreate.
type BatchProductInput struct {
	ID    uuid.UUID
	Input ProductInput
}

// BatchPresentationInput describes a presentation to create in BatchCreate.
type BatchPresentationInput struct {
	ID        uuid.UUID
	ProductID uuid.UUID
	Input     PresentationInput
}

// BatchConflictError wraps a write error (such as ErrDuplicateName or
// ErrDuplicateBarcode) with the batch entity kind ("category", "product", or
// "presentation") and the 0-based index of the item that failed.
type BatchConflictError struct {
	Kind  string
	Index int
	Err   error
}

func (e *BatchConflictError) Error() string {
	return fmt.Sprintf("catalog: batch %s[%d]: %v", e.Kind, e.Index, e.Err)
}

func (e *BatchConflictError) Unwrap() error { return e.Err }

// BatchCreate validates and inserts categories, products, and presentations
// inside tx using pipelined pgx batches. tx must come from database.WithTenant
// for tenantID, and the caller must roll tx back on any error. The caller also
// checks the lots module (inventory.RequireLotsModule) before tracking lots.
func BatchCreate(
	ctx context.Context,
	tx pgx.Tx,
	tenantID uuid.UUID,
	categories []BatchCategoryInput,
	products []BatchProductInput,
	presentations []BatchPresentationInput,
) error {
	if tenantID == uuid.Nil {
		return invalid("tenant_id", "must not be empty")
	}

	catParams := make([]store.BatchCreateCategoriesParams, 0, len(categories))
	for i, c := range categories {
		if c.ID == uuid.Nil {
			return invalid(fmt.Sprintf("categories[%d].id", i), "must not be empty")
		}
		cleanName, err := normalizeName("name", c.Name)
		if err != nil {
			return fmt.Errorf("catalog: batch category[%d]: %w", i, err)
		}
		catParams = append(catParams, store.BatchCreateCategoriesParams{
			TenantID: tenantID,
			ID:       c.ID,
			Name:     cleanName,
		})
	}

	prodParams := make([]store.BatchCreateProductsParams, 0, len(products))
	for i, p := range products {
		if p.ID == uuid.Nil {
			return invalid(fmt.Sprintf("products[%d].id", i), "must not be empty")
		}
		cleanName, minStock, err := validateProductInput(p.Input)
		if err != nil {
			return fmt.Errorf("catalog: batch product[%d]: %w", i, err)
		}
		prodParams = append(prodParams, store.BatchCreateProductsParams{
			TenantID:           tenantID,
			ID:                 p.ID,
			CategoryID:         p.Input.CategoryID,
			Name:               cleanName,
			BaseUnit:           p.Input.BaseUnit,
			MinStock:           minStock,
			AllowNegativeStock: p.Input.AllowNegativeStock,
			RequiresLot:        p.Input.RequiresLot,
			IsMedicine:         p.Input.IsMedicine,
		})
	}

	presParams := make([]store.BatchCreatePresentationsParams, 0, len(presentations))
	for i, pr := range presentations {
		if pr.ID == uuid.Nil {
			return invalid(fmt.Sprintf("presentations[%d].id", i), "must not be empty")
		}
		if pr.ProductID == uuid.Nil {
			return invalid(fmt.Sprintf("presentations[%d].product_id", i), "must not be empty")
		}
		vp, err := validatePresentationInput(pr.Input)
		if err != nil {
			return fmt.Errorf("catalog: batch presentation[%d]: %w", i, err)
		}
		presParams = append(presParams, store.BatchCreatePresentationsParams{
			TenantID:         tenantID,
			ID:               pr.ID,
			ProductID:        pr.ProductID,
			Name:             vp.name,
			ConversionFactor: vp.conversionFactor,
			Barcode:          vp.barcode,
			SalePriceCents:   pr.Input.SalePriceCents,
			PriceIncludesTax: pr.Input.PriceIncludesTax,
			TaxType:          pr.Input.TaxType,
			TaxRate:          vp.taxRate,
		})
	}

	q := store.New(tx)

	if len(catParams) > 0 {
		if err := execBatch("category", "batch create category", q.BatchCreateCategories(ctx, catParams)); err != nil {
			return err
		}
	}
	if len(prodParams) > 0 {
		if err := execBatch("product", "batch create product", q.BatchCreateProducts(ctx, prodParams)); err != nil {
			return err
		}
	}
	if len(presParams) > 0 {
		if err := execBatch("presentation", "batch create presentation", q.BatchCreatePresentations(ctx, presParams)); err != nil {
			return err
		}
	}
	return nil
}

type execBatchResult interface {
	Exec(func(int, error))
	Close() error
}

func execBatch(kind, op string, br execBatchResult) error {
	var firstErr error
	br.Exec(func(i int, err error) {
		if err != nil && firstErr == nil {
			mapped := mapWriteError(op, err)
			if isConflictOrMissingRef(mapped) {
				firstErr = &BatchConflictError{
					Kind:  kind,
					Index: i,
					Err:   mapped,
				}
			} else {
				firstErr = mapped
			}
		}
	})
	closeErr := br.Close()
	if firstErr != nil {
		return firstErr
	}
	if closeErr != nil {
		return fmt.Errorf("catalog: %s: %w", op, closeErr)
	}
	return nil
}

func isConflictOrMissingRef(err error) bool {
	return errors.Is(err, ErrDuplicateName) ||
		errors.Is(err, ErrDuplicateBarcode) ||
		errors.Is(err, ErrCategoryNotFound) ||
		errors.Is(err, ErrProductNotFound)
}
