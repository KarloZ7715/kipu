package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

const (
	maxAvailabilityProducts = 50
	posCatalogCacheControl  = "private, no-cache"
)

// POSCatalogBody is the whole sellable catalog, to search and price without a
// request per scan.
type POSCatalogBody struct {
	GeneratedAt time.Time          `json:"generated_at" doc:"When this snapshot was read."`
	TaxRegime   string             `json:"tax_regime" enum:"responsable_iva,no_responsable" doc:"IVA regime in force today in Colombia."`
	Items       []LookupResultBody `json:"items" nullable:"false" doc:"Every sellable presentation, ordered by product name and conversion factor."`
}

type posCatalogInput struct {
	IfNoneMatch string `header:"If-None-Match" doc:"ETag of the copy the client already has."`
}

type posCatalogOutput struct {
	ETag         string `header:"ETag" doc:"Changes when the tax regime or any item does."`
	CacheControl string `header:"Cache-Control"`
	Body         POSCatalogBody
}

// POSLotBody is an unexpired lot with stock. It has no costs.
type POSLotBody struct {
	BatchID   uuid.UUID `json:"batch_id" doc:"Lot ID."`
	LotCode   string    `json:"lot_code" doc:"Lot code."`
	ExpiresOn string    `json:"expires_on" format:"date" doc:"Last day the lot can be sold."`
	Quantity  string    `json:"quantity" doc:"Stock in base units (3-decimal string)."`
}

// POSAvailabilityItemBody is the stock of one product where the session sells.
type POSAvailabilityItemBody struct {
	ProductID          uuid.UUID    `json:"product_id" doc:"Product ID."`
	IsActive           bool         `json:"is_active" doc:"Whether the product is active."`
	RequiresLot        bool         `json:"requires_lot" doc:"Whether its stock is tracked by lot and expiry date."`
	AllowNegativeStock bool         `json:"allow_negative_stock" doc:"Whether a sale may take more than sellable_quantity. Always false for lot-tracked products."`
	SellableQuantity   string       `json:"sellable_quantity" doc:"Unexpired stock in base units (3-decimal string). It can be negative without lots."`
	ExpiredQuantity    string       `json:"expired_quantity" doc:"Stock of expired lots in base units (3-decimal string), which cannot be sold."`
	Lots               []POSLotBody `json:"lots" nullable:"false" doc:"Unexpired lots with stock, soonest expiry first."`
}

type posAvailabilityInput struct {
	SessionID  string   `query:"session_id" required:"true" format:"uuid" doc:"Cash session; its register's location is read."`
	ProductIDs []string `query:"product_ids,explode" required:"true" nullable:"false" doc:"1 to 50 product IDs, repeated or separated by commas."`
}

type posAvailabilityOutput struct {
	Body struct {
		LocationID uuid.UUID                 `json:"location_id" doc:"Location of the session's register."`
		Items      []POSAvailabilityItemBody `json:"items" nullable:"false" doc:"The requested products that exist, in the order asked."`
	}
}

func registerPOS(api huma.API, db auth.DB) {
	posStaff := requireRoles(auth.RoleOwner, auth.RoleAdmin, auth.RoleCashier)
	tags := []string{"POS"}
	errModelSchema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")

	huma.Register(api, huma.Operation{
		OperationID: "get-pos-catalog",
		Method:      http.MethodGet,
		Path:        "/pos/catalog",
		Summary:     "Snapshot of the sellable catalog and tax regime",
		Description: "Returns every active presentation of every active product, without costs. Send the ETag back in If-None-Match to get 304 while nothing changed.",
		Tags:        tags,
		Security:    posStaff,
		Responses: map[string]*huma.Response{
			"304": {Description: "The client's copy is current"},
			"default": {
				Description: "Error",
				Content: map[string]*huma.MediaType{
					"application/problem+json": {Schema: errModelSchema},
				},
			},
		},
	}, func(ctx context.Context, in *posCatalogInput) (*posCatalogOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		snapshot, err := catalog.SellableSnapshot(ctx, db, p.TenantID)
		if err != nil {
			return nil, mapCatalogError(err)
		}
		body := POSCatalogBody{
			GeneratedAt: time.Now().UTC(),
			TaxRegime:   snapshot.TaxRegime,
			Items:       make([]LookupResultBody, len(snapshot.Items)),
		}
		for i, item := range snapshot.Items {
			body.Items[i] = lookupBody(item)
		}
		etag, err := posCatalogETag(body)
		if err != nil {
			return nil, huma.Error500InternalServerError("Internal server error.")
		}
		if etagMatches(in.IfNoneMatch, etag) {
			return nil, huma.ErrorWithHeaders(huma.Status304NotModified(), http.Header{
				"ETag":          {etag},
				"Cache-Control": {posCatalogCacheControl},
			})
		}
		return &posCatalogOutput{ETag: etag, CacheControl: posCatalogCacheControl, Body: body}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-pos-availability",
		Method:      http.MethodGet,
		Path:        "/pos/availability",
		Summary:     "Sellable stock and lots where a cash session sells",
		Description: "Returns unexpired and expired stock of up to 50 products at the location of the session's register, without costs. Unknown products are left out. It reserves nothing.",
		Tags:        tags,
		Security:    posStaff,
	}, func(ctx context.Context, in *posAvailabilityInput) (*posAvailabilityOutput, error) {
		p, err := mustPrincipal(ctx)
		if err != nil {
			return nil, err
		}
		sessionID, err := uuid.Parse(in.SessionID)
		if err != nil {
			return nil, invalidQuery("session_id", "must be a valid UUID")
		}
		productIDs, err := parseProductIDs(in.ProductIDs)
		if err != nil {
			return nil, err
		}
		availability, err := inventory.AvailabilityForSession(ctx, db, p.TenantID, sessionID, productIDs)
		if errors.Is(err, inventory.ErrSessionNotFound) {
			return nil, huma.Error404NotFound("cash session not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("Internal server error.")
		}
		out := &posAvailabilityOutput{}
		out.Body.LocationID = availability.LocationID
		out.Body.Items = make([]POSAvailabilityItemBody, len(availability.Products))
		for i, product := range availability.Products {
			out.Body.Items[i] = posAvailabilityItemBody(product)
		}
		return out, nil
	})
}

// posCatalogETag hashes everything in the body but the time it was read. It is
// weak because generated_at changes on each 200 response while the catalog does
// not.
func posCatalogETag(body POSCatalogBody) (string, error) {
	body.GeneratedAt = time.Time{}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return `W/"` + hex.EncodeToString(sum[:]) + `"`, nil
}

// etagMatches applies the weak comparison of If-None-Match (RFC 9110).
func etagMatches(ifNoneMatch, etag string) bool {
	target := strings.TrimPrefix(etag, "W/")
	for candidate := range strings.SplitSeq(ifNoneMatch, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == target || candidate == "*" {
			return true
		}
	}
	return false
}

// parseProductIDs reads the product_ids values, each of which may hold several
// IDs separated by commas, and drops repeated IDs.
func parseProductIDs(values []string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	seen := make(map[uuid.UUID]bool)
	count := 0
	for _, value := range values {
		for raw := range strings.SplitSeq(value, ",") {
			count++
			if count > maxAvailabilityProducts {
				return nil, invalidQuery("product_ids", "must contain between 1 and 50 IDs")
			}
			id, err := uuid.Parse(strings.TrimSpace(raw))
			if err != nil {
				return nil, invalidQuery("product_ids", "must contain only valid UUIDs")
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil, invalidQuery("product_ids", "must contain between 1 and 50 IDs")
	}
	return ids, nil
}

func invalidQuery(field, message string) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{
		Location: "query." + field,
		Message:  message,
	})
}

func posAvailabilityItemBody(p inventory.POSProduct) POSAvailabilityItemBody {
	lots := make([]POSLotBody, len(p.Lots))
	for i, l := range p.Lots {
		lots[i] = POSLotBody{
			BatchID:   l.BatchID,
			LotCode:   l.LotCode,
			ExpiresOn: l.ExpiresOn.Format(time.DateOnly),
			Quantity:  inventory.FormatQuantity(l.QtyMilli),
		}
	}
	return POSAvailabilityItemBody{
		ProductID:          p.ProductID,
		IsActive:           p.IsActive,
		RequiresLot:        p.RequiresLot,
		AllowNegativeStock: p.AllowNegativeStock,
		SellableQuantity:   inventory.FormatQuantity(p.SellableMilli),
		ExpiredQuantity:    inventory.FormatQuantity(p.ExpiredMilli),
		Lots:               lots,
	}
}
