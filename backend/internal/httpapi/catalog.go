package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

// CategoryBody is the JSON representation of a catalog category.
type CategoryBody struct {
	ID           uuid.UUID `json:"id" doc:"Category ID."`
	Name         string    `json:"name" doc:"Category name."`
	ProductCount int64     `json:"product_count" doc:"Number of products assigned to this category."`
	CreatedAt    time.Time `json:"created_at" doc:"Creation timestamp."`
	UpdatedAt    time.Time `json:"updated_at" doc:"Last update timestamp."`
}

// CategoryOutput wraps a single CategoryBody.
type CategoryOutput struct {
	Body CategoryBody
}

// CategoryListOutput wraps a list of categories with its total count.
type CategoryListOutput struct {
	Body struct {
		Items []CategoryBody `json:"items" nullable:"false" doc:"Categories ordered by name."`
		Total int            `json:"total" doc:"Total number of categories."`
	}
}

// ProductBody is the JSON representation of a catalog product.
type ProductBody struct {
	ID                 uuid.UUID  `json:"id" doc:"Product ID."`
	CategoryID         *uuid.UUID `json:"category_id" doc:"Optional category ID."`
	Name               string     `json:"name" doc:"Product name."`
	BaseUnit           string     `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Base inventory unit."`
	MinStock           string     `json:"min_stock" doc:"Minimum stock threshold as a 3-decimal string."`
	AllowNegativeStock *bool      `json:"allow_negative_stock" doc:"Optional override of the tenant's negative stock policy."`
	RequiresLot        bool       `json:"requires_lot" doc:"Whether its stock is tracked by lot and expiry date."`
	IsMedicine         bool       `json:"is_medicine" doc:"Whether it is a medicine, which is always tracked by lot."`
	IsActive           bool       `json:"is_active" doc:"Whether the product is active."`
	CreatedAt          time.Time  `json:"created_at" doc:"Creation timestamp."`
	UpdatedAt          time.Time  `json:"updated_at" doc:"Last update timestamp."`
}

// ProductOutput wraps a single ProductBody.
type ProductOutput struct {
	Body ProductBody
}

// ProductDetailBody is a product together with its presentations.
type ProductDetailBody struct {
	ProductBody
	Presentations []PresentationBody `json:"presentations" nullable:"false" doc:"Presentations belonging to this product."`
}

// ProductDetailOutput wraps ProductDetailBody.
type ProductDetailOutput struct {
	Body ProductDetailBody
}

// ProductListOutput wraps a paginated list of products with their presentations.
type ProductListOutput struct {
	Body struct {
		Items []ProductDetailBody `json:"items" nullable:"false" doc:"Products matching the filter, each with its presentations."`
		Total int64               `json:"total" doc:"Total number of matching products."`
	}
}

// PresentationBody is the JSON representation of a product presentation.
type PresentationBody struct {
	ID               uuid.UUID `json:"id" doc:"Presentation ID."`
	ProductID        uuid.UUID `json:"product_id" doc:"Parent product ID."`
	Name             string    `json:"name" doc:"Presentation name (e.g. Box x100, Tablet x1)."`
	ConversionFactor string    `json:"conversion_factor" doc:"Base units per presentation as a 3-decimal string."`
	Barcode          *string   `json:"barcode" doc:"Optional barcode unique within the tenant."`
	SalePriceCents   int64     `json:"sale_price_cents" doc:"Unit sale price in minor currency units (cents)."`
	PriceIncludesTax bool      `json:"price_includes_tax" doc:"Whether sale_price_cents already includes tax."`
	TaxType          string    `json:"tax_type" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Colombian tax classification."`
	TaxRate          string    `json:"tax_rate" doc:"Tax rate percentage as a 2-decimal string (e.g. 19.00)."`
	IsActive         bool      `json:"is_active" doc:"Whether the presentation is active."`
	CreatedAt        time.Time `json:"created_at" doc:"Creation timestamp."`
	UpdatedAt        time.Time `json:"updated_at" doc:"Last update timestamp."`
}

// PresentationOutput wraps a single PresentationBody.
type PresentationOutput struct {
	Body PresentationBody
}

// PresentationListOutput wraps a list of presentations with its total count.
type PresentationListOutput struct {
	Body struct {
		Items []PresentationBody `json:"items" nullable:"false" doc:"Presentations ordered by conversion factor descending."`
		Total int                `json:"total" doc:"Total number of presentations."`
	}
}

// LookupResultBody is a presentation joined with its product for barcode lookup and POS search.
type LookupResultBody struct {
	PresentationID       uuid.UUID `json:"presentation_id" doc:"Presentation ID."`
	ProductID            uuid.UUID `json:"product_id" doc:"Product ID."`
	ProductName          string    `json:"product_name" doc:"Product name."`
	BaseUnit             string    `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Product base unit."`
	ProductIsActive      bool      `json:"product_is_active" doc:"Whether the product is active."`
	RequiresLot          bool      `json:"requires_lot" doc:"Whether the product's stock is tracked by lot and expiry date."`
	IsMedicine           bool      `json:"is_medicine" doc:"Whether the product is a medicine."`
	PresentationName     string    `json:"presentation_name" doc:"Presentation name."`
	ConversionFactor     string    `json:"conversion_factor" doc:"Base units per presentation as a 3-decimal string."`
	Barcode              *string   `json:"barcode" doc:"Presentation barcode."`
	SalePriceCents       int64     `json:"sale_price_cents" doc:"Unit sale price in minor currency units (cents)."`
	PriceIncludesTax     bool      `json:"price_includes_tax" doc:"Whether sale_price_cents already includes tax."`
	TaxType              string    `json:"tax_type" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Colombian tax classification."`
	TaxRate              string    `json:"tax_rate" doc:"Tax rate percentage as a 2-decimal string."`
	PresentationIsActive bool      `json:"presentation_is_active" doc:"Whether the presentation is active."`
	Sellable             bool      `json:"sellable" doc:"True when both the product and presentation are active."`
}

// LookupResultOutput wraps a single LookupResultBody.
type LookupResultOutput struct {
	Body LookupResultBody
}

// SearchCatalogOutput wraps a list of sellable presentations for POS search.
type SearchCatalogOutput struct {
	Body struct {
		Items []LookupResultBody `json:"items" nullable:"false" doc:"Sellable presentations matching the query."`
		Total int                `json:"total" doc:"Number of returned matches."`
	}
}

type idPathInput struct {
	ID uuid.UUID `path:"id" doc:"Resource ID."`
}

type productIDPathInput struct {
	ProductID uuid.UUID `path:"product_id" doc:"Product ID."`
}

type categoryWriteInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"120" doc:"Category name."`
	}
}

type categoryUpdateInput struct {
	ID   uuid.UUID `path:"id" doc:"Category ID."`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"120" doc:"Category name."`
	}
}

type listProductsInput struct {
	Q          string `query:"q" maxLength:"120" doc:"Search by product name or exact presentation barcode."`
	CategoryID string `query:"category_id" format:"uuid" doc:"Filter by category UUID."`
	IsActive   string `query:"is_active" enum:"true,false" doc:"Filter by active status (true or false)."`
	Sort       string `query:"sort" default:"name_asc" enum:"name_asc,name_desc,created_desc,created_asc,updated_desc" doc:"Sort order for results."`
	Limit      int32  `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum items to return."`
	Offset     int32  `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip."`
}

type presentationCreateFields struct {
	Name             string  `json:"name" minLength:"1" maxLength:"120" doc:"Presentation name."`
	ConversionFactor string  `json:"conversion_factor" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Base units per presentation (must be > 0)."`
	Barcode          *string `json:"barcode,omitempty" maxLength:"64" doc:"Optional barcode unique within the tenant."`
	SalePriceCents   int64   `json:"sale_price_cents" minimum:"0" maximum:"9007199254740991" doc:"Unit sale price in cents."`
	PriceIncludesTax *bool   `json:"price_includes_tax,omitempty" required:"false" default:"true" doc:"Whether sale_price_cents already includes tax (defaults to true)."`
	TaxType          string  `json:"tax_type" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Colombian tax classification."`
	TaxRate          string  `json:"tax_rate" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"Tax rate percentage matching tax_type."`
}

type createProductInput struct {
	Body struct {
		CategoryID         *uuid.UUID                 `json:"category_id,omitempty" doc:"Optional category ID."`
		Name               string                     `json:"name" minLength:"1" maxLength:"120" doc:"Product name."`
		BaseUnit           string                     `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Base inventory unit."`
		MinStock           string                     `json:"min_stock,omitempty" required:"false" default:"0" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Minimum stock threshold as a decimal string."`
		AllowNegativeStock *bool                      `json:"allow_negative_stock,omitempty" doc:"Optional override of the tenant's negative stock policy."`
		RequiresLot        bool                       `json:"requires_lot,omitempty" required:"false" default:"false" doc:"Track stock by lot and expiry date. Needs the lots module. Change it later with PUT /products/{id}/lot-tracking."`
		IsMedicine         bool                       `json:"is_medicine,omitempty" required:"false" default:"false" doc:"Whether it is a medicine. Needs requires_lot."`
		Presentations      []presentationCreateFields `json:"presentations,omitempty" maxItems:"50" doc:"Optional initial presentations created atomically with the product."`
	}
}

type updateProductInput struct {
	ID   uuid.UUID `path:"id" doc:"Product ID."`
	Body struct {
		CategoryID         *uuid.UUID `json:"category_id" doc:"Category ID or null to uncategorize."`
		Name               string     `json:"name" minLength:"1" maxLength:"120" doc:"Product name."`
		BaseUnit           string     `json:"base_unit" enum:"unit,kg,g,l,ml,m" doc:"Base inventory unit."`
		MinStock           string     `json:"min_stock" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Minimum stock threshold as a decimal string."`
		AllowNegativeStock *bool      `json:"allow_negative_stock" doc:"Override of negative stock policy, or null to inherit from tenant."`
		IsActive           bool       `json:"is_active" doc:"Whether the product is active."`
	}
}

type createPresentationInput struct {
	ProductID uuid.UUID `path:"product_id" doc:"Product ID."`
	Body      presentationCreateFields
}

type updatePresentationInput struct {
	ID   uuid.UUID `path:"id" doc:"Presentation ID."`
	Body struct {
		Name             string  `json:"name" minLength:"1" maxLength:"120" doc:"Presentation name."`
		ConversionFactor string  `json:"conversion_factor" pattern:"^[0-9]{1,11}(\\.[0-9]{1,3})?$" doc:"Base units per presentation (must be > 0)."`
		Barcode          *string `json:"barcode" maxLength:"64" doc:"Barcode unique within the tenant, or null to clear."`
		SalePriceCents   int64   `json:"sale_price_cents" minimum:"0" maximum:"9007199254740991" doc:"Unit sale price in cents."`
		PriceIncludesTax bool    `json:"price_includes_tax" doc:"Whether sale_price_cents already includes tax."`
		TaxType          string  `json:"tax_type" enum:"excluido,exento,iva_5,iva_19,inc" doc:"Colombian tax classification."`
		TaxRate          string  `json:"tax_rate" pattern:"^[0-9]{1,3}(\\.[0-9]{1,2})?$" doc:"Tax rate percentage matching tax_type."`
		IsActive         bool    `json:"is_active" doc:"Whether the presentation is active."`
	}
}

type lookupBarcodeInput struct {
	Code string `query:"code" required:"true" minLength:"1" maxLength:"64" doc:"Scanned barcode to resolve."`
}

type searchCatalogInput struct {
	Q     string `query:"q" required:"true" minLength:"1" maxLength:"120" doc:"Product name, presentation name, or exact barcode."`
	Limit int32  `query:"limit" default:"20" minimum:"1" maximum:"50" doc:"Maximum matches to return."`
}

func registerCatalog(api huma.API, db auth.DB) {
	readRoles := sessionSecurity()
	writeRoles := requireRoles(auth.RoleOwner, auth.RoleAdmin)
	tags := []string{"Catalog"}

	registerCategoryOps(api, db, tags, readRoles, writeRoles)
	registerProductOps(api, db, tags, readRoles, writeRoles)
	registerPresentationOps(api, db, tags, readRoles, writeRoles)
	registerCatalogLookupOps(api, db, tags, readRoles)
}

func registerCategoryOps(api huma.API, db auth.DB, tags []string, readRoles, writeRoles []map[string][]string) {
	huma.Register(api, huma.Operation{
		OperationID: "list-categories",
		Method:      http.MethodGet,
		Path:        "/categories",
		Summary:     "List categories",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, _ *struct{}) (*CategoryListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		items, err := catalog.ListCategories(ctx, db, p.TenantID)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		out := &CategoryListOutput{}
		out.Body.Items = make([]CategoryBody, 0, len(items))
		for _, c := range items {
			out.Body.Items = append(out.Body.Items, categoryBody(c))
		}
		out.Body.Total = len(out.Body.Items)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-category",
		Method:        http.MethodPost,
		Path:          "/categories",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a category",
		Tags:          tags,
		Security:      writeRoles,
	}, func(ctx context.Context, in *categoryWriteInput) (*CategoryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := catalog.CreateCategory(ctx, db, p.TenantID, in.Body.Name)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &CategoryOutput{Body: categoryBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-category",
		Method:      http.MethodGet,
		Path:        "/categories/{id}",
		Summary:     "Get a category",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *idPathInput) (*CategoryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := catalog.GetCategory(ctx, db, p.TenantID, in.ID)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &CategoryOutput{Body: categoryBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-category",
		Method:      http.MethodPut,
		Path:        "/categories/{id}",
		Summary:     "Update a category",
		Tags:        tags,
		Security:    writeRoles,
	}, func(ctx context.Context, in *categoryUpdateInput) (*CategoryOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := catalog.UpdateCategory(ctx, db, p.TenantID, in.ID, in.Body.Name)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &CategoryOutput{Body: categoryBody(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-category",
		Method:        http.MethodDelete,
		Path:          "/categories/{id}",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Delete a category",
		Description:   "Deletes a category and sets category_id to null on any products that belonged to it.",
		Tags:          tags,
		Security:      writeRoles,
	}, func(ctx context.Context, in *idPathInput) (*struct{}, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if err := catalog.DeleteCategory(ctx, db, p.TenantID, in.ID); err != nil {
			return nil, mapCatalogError(err)
		}
		return nil, nil
	})
}

func registerProductOps(api huma.API, db auth.DB, tags []string, readRoles, writeRoles []map[string][]string) {
	huma.Register(api, huma.Operation{
		OperationID: "list-products",
		Method:      http.MethodGet,
		Path:        "/products",
		Summary:     "List and search products",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *listProductsInput) (*ProductListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}

		var categoryID *uuid.UUID
		if in.CategoryID != "" {
			parsed, err := uuid.Parse(in.CategoryID)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("Invalid query parameter.", &huma.ErrorDetail{
					Location: "query.category_id",
					Message:  "must be a valid UUID",
				})
			}
			categoryID = &parsed
		}

		var isActive *bool
		if in.IsActive != "" {
			v := in.IsActive == "true"
			isActive = &v
		}

		page, err := catalog.ListProducts(ctx, db, p.TenantID, catalog.ListProductsFilter{
			Query:      in.Q,
			CategoryID: categoryID,
			IsActive:   isActive,
			Sort:       in.Sort,
			Limit:      in.Limit,
			Offset:     in.Offset,
		})
		if err != nil {
			return nil, mapCatalogError(err)
		}

		out := &ProductListOutput{}
		out.Body.Items = make([]ProductDetailBody, 0, len(page.Items))
		for _, prod := range page.Items {
			out.Body.Items = append(out.Body.Items, productDetailBody(prod))
		}
		out.Body.Total = page.Total
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-product",
		Method:        http.MethodPost,
		Path:          "/products",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a product",
		Description:   "Creates a product and any optional initial presentations atomically in one transaction.",
		Tags:          tags,
		Security:      writeRoles,
	}, func(ctx context.Context, in *createProductInput) (*ProductDetailOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		initialPresentations := make([]catalog.PresentationInput, 0, len(in.Body.Presentations))
		for _, pr := range in.Body.Presentations {
			initialPresentations = append(initialPresentations, presentationInputFromCreate(pr))
		}
		detail, err := catalog.CreateProduct(ctx, db, p.TenantID, catalog.ProductInput{
			CategoryID:         in.Body.CategoryID,
			Name:               in.Body.Name,
			BaseUnit:           in.Body.BaseUnit,
			MinStock:           in.Body.MinStock,
			AllowNegativeStock: in.Body.AllowNegativeStock,
			RequiresLot:        in.Body.RequiresLot,
			IsMedicine:         in.Body.IsMedicine,
			IsActive:           true,
		}, initialPresentations)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &ProductDetailOutput{Body: productDetailBody(detail)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-product",
		Method:      http.MethodGet,
		Path:        "/products/{id}",
		Summary:     "Get a product with its presentations",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *idPathInput) (*ProductDetailOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		detail, err := catalog.GetProduct(ctx, db, p.TenantID, in.ID)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &ProductDetailOutput{Body: productDetailBody(detail)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-product",
		Method:      http.MethodPut,
		Path:        "/products/{id}",
		Summary:     "Update a product",
		Description: "Replaces a product, except for requires_lot and is_medicine, which only change with PUT /products/{id}/lot-tracking.",
		Tags:        tags,
		Security:    writeRoles,
	}, func(ctx context.Context, in *updateProductInput) (*ProductOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		prod, err := catalog.UpdateProduct(ctx, db, p.TenantID, in.ID, catalog.ProductInput{
			CategoryID:         in.Body.CategoryID,
			Name:               in.Body.Name,
			BaseUnit:           in.Body.BaseUnit,
			MinStock:           in.Body.MinStock,
			AllowNegativeStock: in.Body.AllowNegativeStock,
			IsActive:           in.Body.IsActive,
		})
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &ProductOutput{Body: productBody(prod)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-product",
		Method:        http.MethodDelete,
		Path:          "/products/{id}",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Delete a product",
		Description:   "Deletes a product and its presentations. Returns 409 if referenced by sales or inventory movements; deactivate it instead.",
		Tags:          tags,
		Security:      writeRoles,
	}, func(ctx context.Context, in *idPathInput) (*struct{}, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if err := catalog.DeleteProduct(ctx, db, p.TenantID, in.ID); err != nil {
			return nil, mapCatalogError(err)
		}
		return nil, nil
	})
}

func registerPresentationOps(api huma.API, db auth.DB, tags []string, readRoles, writeRoles []map[string][]string) {
	huma.Register(api, huma.Operation{
		OperationID: "list-product-presentations",
		Method:      http.MethodGet,
		Path:        "/products/{product_id}/presentations",
		Summary:     "List presentations for a product",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *productIDPathInput) (*PresentationListOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		items, err := catalog.ListPresentationsByProduct(ctx, db, p.TenantID, in.ProductID)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		out := &PresentationListOutput{}
		out.Body.Items = make([]PresentationBody, 0, len(items))
		for _, pr := range items {
			out.Body.Items = append(out.Body.Items, presentationBody(pr))
		}
		out.Body.Total = len(out.Body.Items)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-presentation",
		Method:        http.MethodPost,
		Path:          "/products/{product_id}/presentations",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a presentation for a product",
		Tags:          tags,
		Security:      writeRoles,
	}, func(ctx context.Context, in *createPresentationInput) (*PresentationOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		pr, err := catalog.CreatePresentation(ctx, db, p.TenantID, in.ProductID, presentationInputFromCreate(in.Body))
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &PresentationOutput{Body: presentationBody(pr)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-presentation",
		Method:      http.MethodGet,
		Path:        "/presentations/{id}",
		Summary:     "Get a presentation",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *idPathInput) (*PresentationOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		pr, err := catalog.GetPresentation(ctx, db, p.TenantID, in.ID)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &PresentationOutput{Body: presentationBody(pr)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-presentation",
		Method:      http.MethodPut,
		Path:        "/presentations/{id}",
		Summary:     "Update a presentation",
		Tags:        tags,
		Security:    writeRoles,
	}, func(ctx context.Context, in *updatePresentationInput) (*PresentationOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		pr, err := catalog.UpdatePresentation(ctx, db, p.TenantID, in.ID, catalog.PresentationInput{
			Name:             in.Body.Name,
			ConversionFactor: in.Body.ConversionFactor,
			Barcode:          in.Body.Barcode,
			SalePriceCents:   in.Body.SalePriceCents,
			PriceIncludesTax: in.Body.PriceIncludesTax,
			TaxType:          in.Body.TaxType,
			TaxRate:          in.Body.TaxRate,
			IsActive:         in.Body.IsActive,
		})
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &PresentationOutput{Body: presentationBody(pr)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-presentation",
		Method:        http.MethodDelete,
		Path:          "/presentations/{id}",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Delete a presentation",
		Description:   "Deletes a presentation. Returns 409 if referenced by sales; deactivate it instead.",
		Tags:          tags,
		Security:      writeRoles,
	}, func(ctx context.Context, in *idPathInput) (*struct{}, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if err := catalog.DeletePresentation(ctx, db, p.TenantID, in.ID); err != nil {
			return nil, mapCatalogError(err)
		}
		return nil, nil
	})
}

func registerCatalogLookupOps(api huma.API, db auth.DB, tags []string, readRoles []map[string][]string) {
	huma.Register(api, huma.Operation{
		OperationID: "lookup-barcode",
		Method:      http.MethodGet,
		Path:        "/catalog/barcode",
		Summary:     "Look up a presentation by barcode",
		Description: "Resolves an exact barcode within the tenant to its presentation and product. Includes inactive rows with sellable=false so back-office users can inspect reserved barcodes.",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *lookupBarcodeInput) (*LookupResultOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		res, err := catalog.LookupByBarcode(ctx, db, p.TenantID, in.Code)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		return &LookupResultOutput{Body: lookupBody(res)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search-catalog",
		Method:      http.MethodGet,
		Path:        "/catalog/search",
		Summary:     "Fast POS search for sellable presentations",
		Description: "Searches active presentations of active products by exact barcode or case-insensitive product/presentation name.",
		Tags:        tags,
		Security:    readRoles,
	}, func(ctx context.Context, in *searchCatalogInput) (*SearchCatalogOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		items, err := catalog.SearchSellable(ctx, db, p.TenantID, in.Q, in.Limit)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		out := &SearchCatalogOutput{}
		out.Body.Items = make([]LookupResultBody, 0, len(items))
		for _, item := range items {
			out.Body.Items = append(out.Body.Items, lookupBody(item))
		}
		out.Body.Total = len(out.Body.Items)
		return out, nil
	})
}

func mustPrincipal(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return auth.Principal{}, huma.Error401Unauthorized("Authentication required.")
	}
	return p, nil
}

func mapCatalogError(err error) error {
	var valErr *catalog.ValidationError
	if errors.As(err, &valErr) {
		loc := "body." + valErr.Field
		switch valErr.Field {
		case "q", "code", "limit", "offset", "sort":
			loc = "query." + valErr.Field
		}
		return huma.Error422UnprocessableEntity("Validation failed.", &huma.ErrorDetail{
			Location: loc,
			Message:  valErr.Message,
		})
	}

	var fcErr *catalog.FieldConflictError
	if errors.As(err, &fcErr) {
		title := "A conflicting record already exists."
		msg := "conflict"
		switch {
		case errors.Is(fcErr, catalog.ErrDuplicateBarcode):
			title = "A presentation with this barcode already exists."
			msg = "duplicate barcode"
		case errors.Is(fcErr, catalog.ErrDuplicateName):
			title = "A record with this name already exists."
			msg = "duplicate name"
		}
		return huma.Error409Conflict(title, &huma.ErrorDetail{
			Location: "body." + fcErr.Field,
			Message:  msg,
		})
	}

	switch {
	case errors.Is(err, inventory.ErrLotsModuleDisabled):
		return errLotsModuleDisabled()
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrProductNotFound):
		return huma.Error404NotFound("Resource not found.")
	case errors.Is(err, catalog.ErrCategoryNotFound):
		return huma.Error422UnprocessableEntity("Category not found.", &huma.ErrorDetail{
			Location: "body.category_id",
			Message:  "category does not exist",
		})
	case errors.Is(err, catalog.ErrDuplicateName):
		return huma.Error409Conflict("A record with this name already exists.", &huma.ErrorDetail{
			Location: "body.name",
			Message:  "duplicate name",
		})
	case errors.Is(err, catalog.ErrDuplicateBarcode):
		return huma.Error409Conflict("A presentation with this barcode already exists.", &huma.ErrorDetail{
			Location: "body.barcode",
			Message:  "duplicate barcode",
		})
	case errors.Is(err, catalog.ErrBaseUnitLocked):
		return huma.Error409Conflict("Base unit cannot be changed while presentations or stock records exist.", &huma.ErrorDetail{
			Location: "body.base_unit",
			Message:  "base_unit is locked while presentations or stock records exist",
		})
	case errors.Is(err, catalog.ErrInUse):
		return huma.Error409Conflict("Resource is in use and cannot be deleted. Deactivate it instead.")
	default:
		return huma.Error500InternalServerError("Internal server error.")
	}
}

func presentationInputFromCreate(in presentationCreateFields) catalog.PresentationInput {
	priceIncludesTax := true
	if in.PriceIncludesTax != nil {
		priceIncludesTax = *in.PriceIncludesTax
	}
	return catalog.PresentationInput{
		Name:             in.Name,
		ConversionFactor: in.ConversionFactor,
		Barcode:          in.Barcode,
		SalePriceCents:   in.SalePriceCents,
		PriceIncludesTax: priceIncludesTax,
		TaxType:          in.TaxType,
		TaxRate:          in.TaxRate,
		IsActive:         true,
	}
}

func categoryBody(c catalog.Category) CategoryBody {
	return CategoryBody{
		ID:           c.ID,
		Name:         c.Name,
		ProductCount: c.ProductCount,
		CreatedAt:    c.CreatedAt,
		UpdatedAt:    c.UpdatedAt,
	}
}

func productDetailBody(detail catalog.ProductDetail) ProductDetailBody {
	presentations := make([]PresentationBody, 0, len(detail.Presentations))
	for _, pr := range detail.Presentations {
		presentations = append(presentations, presentationBody(pr))
	}
	return ProductDetailBody{
		ProductBody:   productBody(detail.Product),
		Presentations: presentations,
	}
}

func productBody(p catalog.Product) ProductBody {
	return ProductBody{
		ID:                 p.ID,
		CategoryID:         p.CategoryID,
		Name:               p.Name,
		BaseUnit:           p.BaseUnit,
		MinStock:           p.MinStock,
		AllowNegativeStock: p.AllowNegativeStock,
		RequiresLot:        p.RequiresLot,
		IsMedicine:         p.IsMedicine,
		IsActive:           p.IsActive,
		CreatedAt:          p.CreatedAt,
		UpdatedAt:          p.UpdatedAt,
	}
}

func presentationBody(pr catalog.Presentation) PresentationBody {
	return PresentationBody{
		ID:               pr.ID,
		ProductID:        pr.ProductID,
		Name:             pr.Name,
		ConversionFactor: pr.ConversionFactor,
		Barcode:          pr.Barcode,
		SalePriceCents:   pr.SalePriceCents,
		PriceIncludesTax: pr.PriceIncludesTax,
		TaxType:          pr.TaxType,
		TaxRate:          pr.TaxRate,
		IsActive:         pr.IsActive,
		CreatedAt:        pr.CreatedAt,
		UpdatedAt:        pr.UpdatedAt,
	}
}

func lookupBody(r catalog.LookupResult) LookupResultBody {
	return LookupResultBody{
		PresentationID:       r.PresentationID,
		ProductID:            r.ProductID,
		ProductName:          r.ProductName,
		BaseUnit:             r.BaseUnit,
		ProductIsActive:      r.ProductIsActive,
		RequiresLot:          r.RequiresLot,
		IsMedicine:           r.IsMedicine,
		PresentationName:     r.PresentationName,
		ConversionFactor:     r.ConversionFactor,
		Barcode:              r.Barcode,
		SalePriceCents:       r.SalePriceCents,
		PriceIncludesTax:     r.PriceIncludesTax,
		TaxType:              r.TaxType,
		TaxRate:              r.TaxRate,
		PresentationIsActive: r.PresentationIsActive,
		Sellable:             r.Sellable,
	}
}
