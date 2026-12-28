package catalogimport

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// advisoryLockSalt namespaces the per-tenant advisory lock used during commit.
const advisoryLockSalt int64 = 202606

// RowError describes a single validation error tied to a 1-based file row.
type RowError struct {
	Row        int    `json:"row"`
	Column     string `json:"column"`
	Code       string `json:"code"`
	Value      string `json:"value,omitempty"`
	RelatedRow int    `json:"related_row,omitempty"`
}

// RowWarning describes a non-blocking warning tied to a 1-based file row.
type RowWarning struct {
	Row    int    `json:"row"`
	Column string `json:"column"`
	Code   string `json:"code"`
	Value  string `json:"value,omitempty"`
}

// SampleRow shows a normalized preview row (with cost and stock converted to
// base units) so the user can verify how numbers were interpreted before commit.
type SampleRow struct {
	Row               int    `json:"row"`
	ProductName       string `json:"product_name"`
	Category          string `json:"category,omitempty"`
	BaseUnit          string `json:"base_unit"`
	Presentation      string `json:"presentation"`
	ConversionFactor  string `json:"conversion_factor"`
	Barcode           string `json:"barcode,omitempty"`
	SalePriceCents    int64  `json:"sale_price_cents"`
	TaxType           string `json:"tax_type"`
	TaxRate           string `json:"tax_rate"`
	InitialCostMicros *int64 `json:"initial_cost_micros,omitempty"`
	InitialStockMilli *int64 `json:"initial_stock_milli,omitempty"`
	LotCode           string `json:"lot_code,omitempty"`
	ExpiresOn         string `json:"expires_on,omitempty"`
	RequiresLot       bool   `json:"requires_lot"`
	IsMedicine        bool   `json:"is_medicine"`
}

// Summary aggregates counts for a validation report.
type Summary struct {
	Rows              int      `json:"rows"`
	Products          int      `json:"products"`
	Presentations     int      `json:"presentations"`
	NewCategories     []string `json:"new_categories"`
	ProductsWithStock int      `json:"products_with_stock"`
}

// ValidationReport is the result of dry-run validation.
type ValidationReport struct {
	Valid      bool         `json:"valid"`
	Summary    Summary      `json:"summary"`
	Errors     []RowError   `json:"errors"`
	ErrorCount int          `json:"error_count"`
	Warnings   []RowWarning `json:"warnings"`
	Sample     []SampleRow  `json:"sample"`
}

// CommitResult reports how many rows were written by Commit.
type CommitResult struct {
	CategoriesCreated    int `json:"categories_created"`
	ProductsCreated      int `json:"products_created"`
	PresentationsCreated int `json:"presentations_created"`
	BatchesCreated       int `json:"batches_created"`
	MovementsCreated     int `json:"movements_created"`
	BalancesCreated      int `json:"balances_created"`
}

// ConflictError is returned by Commit when the file fails validation at commit
// time (for example, because a concurrent request created a duplicate barcode).
type ConflictError struct {
	Report ValidationReport
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("catalogimport: commit rejected with %d validation error(s)", e.Report.ErrorCount)
}

type parsedRow struct {
	rowNum       int
	name         string
	nameKey      string
	category     string
	categoryKey  string
	baseUnit     string
	presentation string
	factorRat    *big.Rat
	factorStr    string
	barcode      *string
	salePrice    int64
	taxType      string
	taxRate      string
	hasCost      bool
	costMicros   int64
	hasStock     bool
	stockMilli   int64
	// lotCode and expiresOn are zero when their cell is blank or invalid.
	hasLotCell    bool
	lotCode       string
	hasExpiryCell bool
	expiresOn     time.Time
	// requiresLot and isMedicine are nil when blank or invalid.
	requiresLot *bool
	isMedicine  *bool
	// failed holds the columns with an invalid value.
	failed map[ColumnKey]bool
}

type importPlan struct {
	categories       []catalog.BatchCategoryInput
	categoryRows     []int
	products         []catalog.BatchProductInput
	productRows      []int
	presentations    []catalog.BatchPresentationInput
	presentationRows []int
	lots             []plannedLot
	stockItems       []inventory.InitialStockItem
	// stockLots holds the lot of each of stockItems.
	stockLots      []lotKey
	movementsCount int
	balancesCount  int
}

// Validate parses and validates data against the tenant's current catalog and
// locations without writing anything to the database.
func Validate(ctx context.Context, db database.Beginner, tenantID uuid.UUID, data []byte) (ValidationReport, error) {
	rawRows, err := parseFile(data)
	if err != nil {
		return ValidationReport{}, err
	}

	var report ValidationReport
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var buildErr error
		report, _, buildErr = buildPlan(ctx, tx, tenantID, rawRows)
		return buildErr
	})
	return report, err
}

// Commit parses, re-validates under a per-tenant transaction advisory lock,
// and atomically inserts categories, products, presentations, lots, and initial
// stock inside a single database.WithTenant transaction.
func Commit(ctx context.Context, db database.Beginner, tenantID uuid.UUID, data []byte) (CommitResult, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.TenantID != tenantID || principal.UserID == uuid.Nil {
		return CommitResult{}, inventory.ErrNoPrincipal
	}

	rawRows, err := parseFile(data)
	if err != nil {
		return CommitResult{}, err
	}

	var result CommitResult
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		// Serialize concurrent imports for the same tenant so a double click
		// or retry waits and then fails cleanly as already-exists.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text, $2))",
			tenantID.String(), advisoryLockSalt); err != nil {
			return fmt.Errorf("catalogimport: acquire advisory lock: %w", err)
		}

		report, plan, err := buildPlan(ctx, tx, tenantID, rawRows)
		if err != nil {
			return err
		}
		if !report.Valid {
			return &ConflictError{Report: report}
		}

		if err := catalog.BatchCreate(ctx, tx, tenantID, plan.categories, plan.products, plan.presentations); err != nil {
			var batchErr *catalog.BatchConflictError
			if errors.As(err, &batchErr) {
				return mapBatchConflict(batchErr, plan, report.Summary)
			}
			return err
		}

		if err := plan.createLots(ctx, tx); err != nil {
			return err
		}
		if err := inventory.ApplyInitialStock(ctx, tx, inventory.Source{
			Type: inventory.SourceCatalogImport,
		}, plan.stockItems); err != nil {
			return err
		}

		result = CommitResult{
			CategoriesCreated:    len(plan.categories),
			ProductsCreated:      len(plan.products),
			PresentationsCreated: len(plan.presentations),
			BatchesCreated:       len(plan.lots),
			MovementsCreated:     plan.movementsCount,
			BalancesCreated:      plan.balancesCount,
		}
		return nil
	})
	return result, err
}

func mapBatchConflict(batchErr *catalog.BatchConflictError, plan importPlan, summary Summary) error {
	rowNum := 0
	col := string(ColName)
	code := "conflict"
	val := ""

	switch batchErr.Kind {
	case "category":
		if batchErr.Index >= 0 && batchErr.Index < len(plan.categoryRows) {
			rowNum = plan.categoryRows[batchErr.Index]
			val = plan.categories[batchErr.Index].Name
		}
		col = string(ColCategory)
		code = "category_already_exists"
	case "product":
		if batchErr.Index >= 0 && batchErr.Index < len(plan.productRows) {
			rowNum = plan.productRows[batchErr.Index]
			val = plan.products[batchErr.Index].Input.Name
		}
		if errors.Is(batchErr, catalog.ErrCategoryNotFound) {
			col = string(ColCategory)
			code = "category_not_found"
		}
	case "presentation":
		if batchErr.Index >= 0 && batchErr.Index < len(plan.presentationRows) {
			rowNum = plan.presentationRows[batchErr.Index]
			if errors.Is(batchErr, catalog.ErrDuplicateBarcode) && plan.presentations[batchErr.Index].Input.Barcode != nil {
				col = string(ColBarcode)
				code = "barcode_already_exists"
				val = *plan.presentations[batchErr.Index].Input.Barcode
			} else {
				col = string(ColPresentation)
				code = "duplicate_presentation_in_product"
				val = plan.presentations[batchErr.Index].Input.Name
			}
		}
	}

	return &ConflictError{
		Report: ValidationReport{
			Valid:      false,
			Summary:    summary,
			Errors:     []RowError{{Row: rowNum, Column: col, Code: code, Value: truncateValue(val)}},
			ErrorCount: 1,
			Warnings:   []RowWarning{},
			Sample:     []SampleRow{},
		},
	}
}

type errorCollector struct {
	errors   []RowError
	total    int
	warnings []RowWarning
}

func (c *errorCollector) addError(e RowError) {
	c.total++
	if len(c.errors) < MaxErrors {
		e.Value = truncateValue(e.Value)
		c.errors = append(c.errors, e)
	}
}

func (c *errorCollector) addWarning(w RowWarning) {
	if len(c.warnings) < MaxErrors {
		w.Value = truncateValue(w.Value)
		c.warnings = append(c.warnings, w)
	}
}

type productGroup struct {
	id          uuid.UUID
	name        string
	nameKey     string
	baseUnit    string
	baseUnitRow int
	categoryID  *uuid.UUID
	categoryKey string
	categoryVal string
	categoryRow int
	rows        []*parsedRow
	// presentations holds the first row of each presentation.
	presentations []*parsedRow
	requiresLot   bool
	isMedicine    bool
}

// opensBalance reports whether r creates a stock balance. Without stock, a cost
// has no lot to belong to.
func (g *productGroup) opensBalance(r *parsedRow) bool {
	return r.stockMilli > 0 || (r.costMicros > 0 && !g.requiresLot)
}

func buildPlan(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, rawRows []rawRow) (ValidationReport, importPlan, error) {
	q := store.New(tx)

	locations, err := q.ListLocations(ctx, tenantID)
	if err != nil {
		return ValidationReport{}, importPlan{}, fmt.Errorf("catalogimport: list locations: %w", err)
	}
	existingCats, err := q.ListCategoryNames(ctx, tenantID)
	if err != nil {
		return ValidationReport{}, importPlan{}, fmt.Errorf("catalogimport: list categories: %w", err)
	}
	existingProds, err := q.ListProductNames(ctx, tenantID)
	if err != nil {
		return ValidationReport{}, importPlan{}, fmt.Errorf("catalogimport: list products: %w", err)
	}

	catExact := make(map[string]uuid.UUID, len(existingCats))
	catNorm := make(map[string]uuid.UUID, len(existingCats))
	for _, c := range existingCats {
		catExact[c.Name] = c.ID
		k := normalizeHeaderKey(c.Name)
		if _, exists := catNorm[k]; !exists {
			catNorm[k] = c.ID
		}
	}

	existingProdKeys := make(map[string]struct{}, len(existingProds))
	for _, p := range existingProds {
		existingProdKeys[normalizeProductNameKey(p.Name)] = struct{}{}
	}

	ec := &errorCollector{
		errors:   make([]RowError, 0),
		warnings: make([]RowWarning, 0),
	}

	parsed := make([]*parsedRow, 0, len(rawRows))
	firstBarcodeRow := make(map[string]*parsedRow, len(rawRows))

	for _, rr := range rawRows {
		pr := parseSingleRow(rr, ec)
		parsed = append(parsed, pr)
		if pr.barcode != nil {
			code := *pr.barcode
			prev, repeated := firstBarcodeRow[code]
			switch {
			case !repeated:
				firstBarcodeRow[code] = pr
			case pr.nameKey == "" || pr.nameKey != prev.nameKey || pr.presentation != prev.presentation:
				// The rows of one presentation share its barcode.
				ec.addError(RowError{
					Row:        pr.rowNum,
					Column:     string(ColBarcode),
					Code:       "duplicate_barcode_in_file",
					Value:      code,
					RelatedRow: prev.rowNum,
				})
			}
		}
	}

	// Check barcodes against DB in one query.
	if len(firstBarcodeRow) > 0 {
		existingCodes, err := q.ListExistingBarcodes(ctx, store.ListExistingBarcodesParams{
			TenantID: tenantID,
			Barcodes: slices.Collect(maps.Keys(firstBarcodeRow)),
		})
		if err != nil {
			return ValidationReport{}, importPlan{}, fmt.Errorf("catalogimport: check existing barcodes: %w", err)
		}
		taken := make(map[string]bool, len(existingCodes))
		for _, b := range existingCodes {
			if b != nil {
				taken[*b] = true
			}
		}
		for _, pr := range parsed {
			if pr.barcode != nil && taken[*pr.barcode] {
				ec.addError(RowError{
					Row:    pr.rowNum,
					Column: string(ColBarcode),
					Code:   "barcode_already_exists",
					Value:  *pr.barcode,
				})
			}
		}
	}

	var today time.Time
	if slices.ContainsFunc(parsed, (*parsedRow).usesLots) {
		err := inventory.RequireLotsModule(ctx, tx, tenantID)
		if errors.Is(err, inventory.ErrLotsModuleDisabled) {
			return ValidationReport{}, importPlan{}, &FileError{
				Code:    CodeLotsModuleDisabled,
				Message: "the lots module is not enabled for this business",
			}
		}
		if err != nil {
			return ValidationReport{}, importPlan{}, err
		}
		day, err := q.BusinessToday(ctx)
		if err != nil {
			return ValidationReport{}, importPlan{}, fmt.Errorf("catalogimport: get business day: %w", err)
		}
		today = day.Time
	}

	// Group rows by normalized product name (preserving accents).
	groupOrder := make([]*productGroup, 0, len(parsed))
	groupsByKey := make(map[string]*productGroup, len(parsed))

	for _, pr := range parsed {
		if pr.nameKey == "" {
			continue
		}
		if _, exists := existingProdKeys[pr.nameKey]; exists {
			ec.addError(RowError{
				Row:    pr.rowNum,
				Column: string(ColName),
				Code:   "product_already_exists",
				Value:  pr.name,
			})
		}

		g, exists := groupsByKey[pr.nameKey]
		if !exists {
			g = &productGroup{
				id:      uuid.New(),
				name:    pr.name,
				nameKey: pr.nameKey,
			}
			groupsByKey[pr.nameKey] = g
			groupOrder = append(groupOrder, g)
		}
		g.rows = append(g.rows, pr)

		if pr.baseUnit != "" {
			if g.baseUnit == "" {
				g.baseUnit = pr.baseUnit
				g.baseUnitRow = pr.rowNum
			} else if g.baseUnit != pr.baseUnit {
				ec.addError(RowError{
					Row:        pr.rowNum,
					Column:     string(ColBaseUnit),
					Code:       "conflicting_base_unit",
					Value:      pr.baseUnit,
					RelatedRow: g.baseUnitRow,
				})
			}
		}

		if pr.categoryKey != "" {
			if g.categoryKey == "" {
				g.categoryKey = pr.categoryKey
				g.categoryVal = pr.category
				g.categoryRow = pr.rowNum
			} else if g.categoryKey != pr.categoryKey {
				ec.addError(RowError{
					Row:        pr.rowNum,
					Column:     string(ColCategory),
					Code:       "conflicting_category",
					Value:      pr.category,
					RelatedRow: g.categoryRow,
				})
			}
		}
	}

	// Validate per-product constraints, resolve categories once, and check stock needs.
	newCatNames := make([]string, 0)
	newCatInputs := make([]catalog.BatchCategoryInput, 0)
	newCatRows := make([]int, 0)

	needsLocation := false
	productsWithStock := 0
	presentationCount := 0

	for _, g := range groupOrder {
		if g.baseUnit == "" {
			ec.addError(RowError{
				Row:    g.rows[0].rowNum,
				Column: string(ColBaseUnit),
				Code:   "required",
			})
		}

		g.resolveLots(today, ec)
		g.resolvePresentations(ec)
		presentationCount += len(g.presentations)

		productHasStock := false
		for _, pr := range g.rows {
			productHasStock = productHasStock || pr.stockMilli > 0
			needsLocation = needsLocation || g.opensBalance(pr)
		}

		if productHasStock {
			productsWithStock++
		}

		if g.categoryKey != "" {
			id, ok := catExact[g.categoryVal]
			if !ok {
				id, ok = catNorm[g.categoryKey]
			}
			if !ok {
				id = uuid.New()
				catNorm[g.categoryKey] = id
				newCatNames = append(newCatNames, g.categoryVal)
				newCatInputs = append(newCatInputs, catalog.BatchCategoryInput{
					ID:   id,
					Name: g.categoryVal,
				})
				newCatRows = append(newCatRows, g.categoryRow)
			}
			g.categoryID = &id
		}
	}

	var defaultLocationID uuid.UUID
	if needsLocation {
		switch len(locations) {
		case 0:
			return ValidationReport{}, importPlan{}, &FileError{
				Code:    "no_location",
				Message: "tenant has no configured location for initial stock",
			}
		case 1:
			defaultLocationID = locations[0].ID
		default:
			return ValidationReport{}, importPlan{}, &FileError{
				Code:    "multiple_locations",
				Message: "tenant has multiple locations; initial stock import requires a single default location",
			}
		}
	}

	// Build normalized sample rows for preview.
	sample := make([]SampleRow, 0, min(len(parsed), MaxSampleRows))
	for _, pr := range parsed {
		if len(sample) >= MaxSampleRows {
			break
		}
		if len(pr.failed) > 0 || pr.nameKey == "" {
			continue
		}
		g := groupsByKey[pr.nameKey]
		sr := SampleRow{
			Row:              pr.rowNum,
			ProductName:      g.name,
			Category:         g.categoryVal,
			BaseUnit:         g.baseUnit,
			Presentation:     pr.presentation,
			ConversionFactor: pr.factorStr,
			SalePriceCents:   pr.salePrice,
			TaxType:          pr.taxType,
			TaxRate:          pr.taxRate,
			LotCode:          pr.lotCode,
			RequiresLot:      g.requiresLot,
			IsMedicine:       g.isMedicine,
		}
		if !pr.expiresOn.IsZero() {
			sr.ExpiresOn = pr.expiresOn.Format(time.DateOnly)
		}
		if pr.barcode != nil {
			sr.Barcode = *pr.barcode
		}
		if pr.hasCost {
			sr.InitialCostMicros = &pr.costMicros
		}
		if pr.hasStock {
			sr.InitialStockMilli = &pr.stockMilli
		}
		sample = append(sample, sr)
	}

	report := ValidationReport{
		Valid: ec.total == 0,
		Summary: Summary{
			Rows:              len(rawRows),
			Products:          len(groupOrder),
			Presentations:     presentationCount,
			NewCategories:     newCatNames,
			ProductsWithStock: productsWithStock,
		},
		Errors:     ec.errors,
		ErrorCount: ec.total,
		Warnings:   ec.warnings,
		Sample:     sample,
	}

	if !report.Valid {
		return report, importPlan{}, nil
	}

	// Assemble write plan.
	plan := importPlan{
		categories:       newCatInputs,
		categoryRows:     newCatRows,
		products:         make([]catalog.BatchProductInput, 0, len(groupOrder)),
		productRows:      make([]int, 0, len(groupOrder)),
		presentations:    make([]catalog.BatchPresentationInput, 0, presentationCount),
		presentationRows: make([]int, 0, presentationCount),
		stockItems:       make([]inventory.InitialStockItem, 0, len(parsed)),
		stockLots:        make([]lotKey, 0, len(parsed)),
	}

	balances := make(map[lotKey]struct{})
	lots := make(map[lotKey]struct{})

	for _, g := range groupOrder {
		plan.products = append(plan.products, catalog.BatchProductInput{
			ID: g.id,
			Input: catalog.ProductInput{
				CategoryID:  g.categoryID,
				Name:        g.name,
				BaseUnit:    g.baseUnit,
				MinStock:    "0",
				RequiresLot: g.requiresLot,
				IsMedicine:  g.isMedicine,
				IsActive:    true,
			},
		})
		plan.productRows = append(plan.productRows, g.rows[0].rowNum)

		for _, pr := range g.presentations {
			plan.presentations = append(plan.presentations, catalog.BatchPresentationInput{
				ID:        uuid.New(),
				ProductID: g.id,
				Input: catalog.PresentationInput{
					Name:             pr.presentation,
					ConversionFactor: pr.factorStr,
					Barcode:          pr.barcode,
					SalePriceCents:   pr.salePrice,
					PriceIncludesTax: true,
					TaxType:          pr.taxType,
					TaxRate:          pr.taxRate,
					IsActive:         true,
				},
			})
			plan.presentationRows = append(plan.presentationRows, pr.rowNum)
		}

		for _, pr := range g.rows {
			lot := lotKey{productID: g.id, code: pr.lotCode}
			if _, planned := lots[lot]; !planned && lot.code != "" {
				lots[lot] = struct{}{}
				plan.lots = append(plan.lots, plannedLot{lotKey: lot, expiresOn: pr.expiresOn})
			}
			if g.opensBalance(pr) {
				plan.stockItems = append(plan.stockItems, inventory.InitialStockItem{
					LocationID:     defaultLocationID,
					ProductID:      g.id,
					QtyMilli:       pr.stockMilli,
					UnitCostMicros: pr.costMicros,
				})
				plan.stockLots = append(plan.stockLots, lot)
				if pr.stockMilli > 0 {
					plan.movementsCount++
				}
				balances[lot] = struct{}{}
			}
		}
	}
	plan.balancesCount = len(balances)

	return report, plan, nil
}

func hasInvalidText(s string) bool {
	return !utf8.ValidString(s) || strings.ContainsRune(s, 0)
}

func parseSingleRow(rr rawRow, ec *errorCollector) *parsedRow {
	pr := &parsedRow{rowNum: rr.RowNumber, failed: make(map[ColumnKey]bool)}
	fail := func(col ColumnKey, code, value string) {
		pr.failed[col] = true
		ec.addError(RowError{Row: rr.RowNumber, Column: string(col), Code: code, Value: value})
	}

	// Name (required).
	nameCell, hasName := rr.Cells[ColName]
	switch {
	case !hasName:
		fail(ColName, "required", "")
	case nameCell.ErrCode != "":
		fail(ColName, nameCell.ErrCode, nameCell.Value)
	default:
		cleanName := cleanDisplayText(nameCell.Value)
		switch {
		case cleanName == "":
			fail(ColName, "required", "")
		case hasInvalidText(cleanName):
			fail(ColName, "invalid_text", cleanName)
		case utf8.RuneCountInString(cleanName) > catalog.MaxNameLength:
			fail(ColName, "too_long", cleanName)
		default:
			pr.name = cleanName
			pr.nameKey = normalizeProductNameKey(cleanName)
		}
	}

	// Category (optional).
	if catCell, ok := rr.Cells[ColCategory]; ok {
		if catCell.ErrCode != "" {
			fail(ColCategory, catCell.ErrCode, catCell.Value)
		} else {
			cleanCat := cleanDisplayText(catCell.Value)
			switch {
			case hasInvalidText(cleanCat):
				fail(ColCategory, "invalid_text", cleanCat)
			case utf8.RuneCountInString(cleanCat) > catalog.MaxNameLength:
				fail(ColCategory, "too_long", cleanCat)
			case cleanCat != "":
				pr.category = cleanCat
				pr.categoryKey = normalizeHeaderKey(cleanCat)
			}
		}
	}

	// Base unit (optional per row if inherited from another row of the same product).
	if unitCell, ok := rr.Cells[ColBaseUnit]; ok {
		if unitCell.ErrCode != "" {
			fail(ColBaseUnit, unitCell.ErrCode, unitCell.Value)
		} else if u, valid := parseBaseUnit(unitCell.Value); !valid {
			fail(ColBaseUnit, "invalid_base_unit", cleanDisplayText(unitCell.Value))
		} else {
			pr.baseUnit = u
		}
	}

	// Presentation & conversion factor (both blank -> "Unidad" / 1).
	presCell, hasPres := rr.Cells[ColPresentation]
	factorCell, hasFactor := rr.Cells[ColFactor]
	switch {
	case !hasPres && !hasFactor:
		pr.presentation = "Unidad"
		pr.factorRat = big.NewRat(1, 1)
		pr.factorStr = "1"
	case hasPres && !hasFactor:
		if presCell.ErrCode != "" {
			fail(ColPresentation, presCell.ErrCode, presCell.Value)
		} else {
			pr.presentation = cleanDisplayText(presCell.Value)
		}
		fail(ColFactor, "factor_required", "")
	case !hasPres && hasFactor:
		fail(ColPresentation, "presentation_required", "")
		if factorCell.ErrCode != "" {
			fail(ColFactor, factorCell.ErrCode, factorCell.Value)
		}
	default:
		if presCell.ErrCode != "" {
			fail(ColPresentation, presCell.ErrCode, presCell.Value)
		} else {
			cleanPres := cleanDisplayText(presCell.Value)
			switch {
			case hasInvalidText(cleanPres):
				fail(ColPresentation, "invalid_text", cleanPres)
			case utf8.RuneCountInString(cleanPres) > catalog.MaxNameLength:
				fail(ColPresentation, "too_long", cleanPres)
			default:
				pr.presentation = cleanPres
			}
		}
		if factorCell.ErrCode != "" {
			fail(ColFactor, factorCell.ErrCode, factorCell.Value)
		} else if fRat, fStr, fErr := parsePositiveFactor(factorCell.Value, factorCell.IsNumeric); fErr != "" {
			fail(ColFactor, fErr, cleanDisplayText(factorCell.Value))
		} else {
			pr.factorRat = fRat
			pr.factorStr = fStr
		}
	}

	// Barcode (optional).
	if bcCell, ok := rr.Cells[ColBarcode]; ok {
		if bcCell.ErrCode != "" {
			fail(ColBarcode, bcCell.ErrCode, bcCell.Value)
		} else if bc, bcErr := parseBarcodeCell(bcCell.Value, bcCell.IsNumeric); bcErr != "" {
			fail(ColBarcode, bcErr, cleanDisplayText(bcCell.Value))
		} else {
			pr.barcode = bc
		}
	}

	// Sale price (required).
	if priceCell, ok := rr.Cells[ColSalePrice]; !ok {
		fail(ColSalePrice, "required", "")
	} else if priceCell.ErrCode != "" {
		fail(ColSalePrice, priceCell.ErrCode, priceCell.Value)
	} else if cents, pErr := parseSalePriceCents(priceCell.Value, priceCell.IsNumeric); pErr != "" {
		fail(ColSalePrice, pErr, cleanDisplayText(priceCell.Value))
	} else {
		pr.salePrice = cents
	}

	// Tax (required).
	if taxCell, ok := rr.Cells[ColTax]; !ok {
		fail(ColTax, "required", "")
	} else if taxCell.ErrCode != "" {
		fail(ColTax, taxCell.ErrCode, taxCell.Value)
	} else if tt, tr, tErr := parseTaxCell(taxCell.Value, taxCell.IsNumeric); tErr != "" {
		fail(ColTax, tErr, cleanDisplayText(taxCell.Value))
	} else {
		pr.taxType = tt
		pr.taxRate = tr
	}

	// Initial cost and initial stock (in the row's presentation, converted to base units).
	var costPresRat *big.Rat
	costCell, hasCostCell := rr.Cells[ColInitialCost]
	if hasCostCell {
		if costCell.ErrCode != "" {
			fail(ColInitialCost, costCell.ErrCode, costCell.Value)
		} else if cRat, cErr := parseNonNegativeCostRat(costCell.Value, costCell.IsNumeric); cErr != "" {
			fail(ColInitialCost, cErr, cleanDisplayText(costCell.Value))
		} else {
			costPresRat = cRat
			pr.hasCost = true
		}
	}

	var stockPresRat *big.Rat
	if stockCell, ok := rr.Cells[ColInitialStock]; ok {
		if stockCell.ErrCode != "" {
			fail(ColInitialStock, stockCell.ErrCode, stockCell.Value)
		} else if sRat, sErr := parseNonNegativeStockRat(stockCell.Value, stockCell.IsNumeric); sErr != "" {
			fail(ColInitialStock, sErr, cleanDisplayText(stockCell.Value))
		} else {
			stockPresRat = sRat
			pr.hasStock = true
		}
	}

	if stockPresRat != nil && stockPresRat.Sign() > 0 {
		if !hasCostCell {
			fail(ColInitialCost, "cost_required_for_stock", "")
		} else if costPresRat != nil && costPresRat.Sign() == 0 {
			ec.addWarning(RowWarning{Row: rr.RowNumber, Column: string(ColInitialCost), Code: "zero_cost_with_stock", Value: "0"})
		}
	}

	if pr.factorRat != nil {
		if stockPresRat != nil && stockPresRat.Sign() > 0 {
			baseQtyRat := new(big.Rat).Mul(stockPresRat, pr.factorRat)
			if milli, qErr := ratToExactMilli(baseQtyRat); qErr != "" {
				fail(ColInitialStock, qErr, cleanDisplayText(rr.Cells[ColInitialStock].Value))
			} else {
				pr.stockMilli = milli
			}
		}
		if costPresRat != nil {
			baseCostRat := new(big.Rat).Quo(costPresRat, pr.factorRat)
			if micros, cErr := ratToCostMicrosHalfUp(baseCostRat); cErr != "" {
				fail(ColInitialCost, cErr, cleanDisplayText(rr.Cells[ColInitialCost].Value))
			} else {
				pr.costMicros = micros
			}
		}
	}

	// Lot and expiry date. What the product requires is checked by resolveLots.
	if lotCell, ok := rr.Cells[ColLotCode]; ok {
		pr.hasLotCell = true
		if lotCell.ErrCode != "" {
			fail(ColLotCode, lotCell.ErrCode, lotCell.Value)
		} else if code, lErr := parseLotCodeCell(lotCell.Value, lotCell.IsNumeric); lErr != "" {
			fail(ColLotCode, lErr, cleanDisplayText(lotCell.Value))
		} else {
			pr.lotCode = code
		}
	}
	if expiryCell, ok := rr.Cells[ColExpiresOn]; ok {
		pr.hasExpiryCell = true
		if expiryCell.ErrCode != "" {
			fail(ColExpiresOn, expiryCell.ErrCode, expiryCell.Value)
		} else if day, eErr := parseExpiryCell(expiryCell.Value, expiryCell.IsNumeric); eErr != "" {
			fail(ColExpiresOn, eErr, cleanDisplayText(expiryCell.Value))
		} else {
			pr.expiresOn = day
		}
	}
	parseFlag := func(col ColumnKey) *bool {
		cell, ok := rr.Cells[col]
		if !ok {
			return nil
		}
		if cell.ErrCode != "" {
			fail(col, cell.ErrCode, cell.Value)
			return nil
		}
		value, ok := parseBoolCell(cell.Value)
		if !ok {
			fail(col, "invalid_boolean", cleanDisplayText(cell.Value))
			return nil
		}
		return &value
	}
	pr.requiresLot = parseFlag(ColRequiresLot)
	pr.isMedicine = parseFlag(ColIsMedicine)

	return pr
}
