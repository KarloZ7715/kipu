// Package catalogimport parses, validates, and atomically imports bulk
// product catalogs and opening stock from XLSX and CSV files.
package catalogimport

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	// MaxFileSizeBytes is the maximum accepted upload size (5 MiB).
	MaxFileSizeBytes = 5 * 1024 * 1024
	// MaxUnzipSizeBytes bounds XLSX decompression against zip bombs (32 MiB).
	MaxUnzipSizeBytes = 32 * 1024 * 1024
	// MaxRows is the maximum number of non-empty data rows per import.
	MaxRows = 5000
	// MaxErrors caps the number of per-row errors returned in a validation report.
	MaxErrors = 500
	// MaxSampleRows caps the number of normalized preview rows returned.
	MaxSampleRows = 20

	// MaxSalePriceCents caps unit retail prices at $999.999.999,99 COP,
	// matching frontend/src/lib/money.ts so accidental EAN scans are rejected.
	MaxSalePriceCents int64 = 99_999_999_999

	// SheetDataName is the primary data sheet in the generated XLSX template.
	SheetDataName = "Productos" //nolint:misspell // Spanish sheet name for end-user Excel template.
	// SheetInstructionsName holds instructions and examples so examples are
	// never imported accidentally.
	SheetInstructionsName = "Instrucciones"
)

// ColumnKey is the canonical internal identifier for a template column.
type ColumnKey string

const (
	ColName         ColumnKey = "name"
	ColCategory     ColumnKey = "category"
	ColBaseUnit     ColumnKey = "base_unit"
	ColPresentation ColumnKey = "presentation"
	ColFactor       ColumnKey = "conversion_factor"
	ColBarcode      ColumnKey = "barcode"
	ColSalePrice    ColumnKey = "sale_price"
	ColTax          ColumnKey = "tax"
	ColInitialCost  ColumnKey = "initial_cost"
	ColInitialStock ColumnKey = "initial_stock"
	ColLotCode      ColumnKey = "lot_code"
	ColExpiresOn    ColumnKey = "expires_on"
	ColRequiresLot  ColumnKey = "requires_lot"
	ColIsMedicine   ColumnKey = "is_medicine"
)

// ColumnSpec defines a single template column used by both the template
// generator and the file parser so they never drift.
type ColumnSpec struct {
	Key      ColumnKey
	Header   string
	Aliases  []string
	Required bool
	Width    float64
	Help     string
	// Text formats the template's cells as text, so Excel never turns what the
	// user types into a number or a date.
	Text bool
	// Options are the choices of the template's dropdown, if it has one.
	Options []string
}

// Columns is the ordered list of columns in the import template.
var Columns = []ColumnSpec{
	{
		Key:      ColName,
		Header:   "Nombre",
		Aliases:  []string{"nombre", "producto", "nombre producto", "nombre del producto", "name"}, //nolint:misspell // Spanish header aliases.
		Required: true,
		Width:    32,
		Help:     "Obligatorio. Repite el mismo nombre en varias filas para agregar múltiples presentaciones al mismo producto.", //nolint:misspell // Spanish template help text.
	},
	{
		Key:      ColCategory,
		Header:   "Categoría",
		Aliases:  []string{"categoria", "category"},
		Required: false,
		Width:    20,
		Help:     "Opcional. Si no existe en el catálogo, se crea automáticamente.",
	},
	{
		Key:      ColBaseUnit,
		Header:   "Unidad base",
		Aliases:  []string{"unidad base", "unidad", "base_unit", "unidad de medida"},
		Required: true,
		Width:    15,
		Help:     "Obligatorio. Valores: unit (und), kg, g, l, ml, m.",
		Options:  []string{"unit", "kg", "g", "l", "ml", "m"},
	},
	{
		Key:      ColPresentation,
		Header:   "Presentación",
		Aliases:  []string{"presentacion", "presentation"}, //nolint:misspell // Spanish header alias.
		Required: false,
		Width:    20,
		Help:     "Opcional. Si Presentación y Factor se dejan vacíos, se usa Unidad (factor 1).",
	},
	{
		Key:      ColFactor,
		Header:   "Factor",
		Aliases:  []string{"factor", "factor de conversion", "factor conversion", "conversion_factor"},
		Required: false,
		Width:    12,
		Help:     "Opcional. Cantidad de unidades base en esta presentación (ej. 24 para una paca x24).",
	},
	{
		Key:      ColBarcode,
		Header:   "Código de barras",
		Aliases:  []string{"codigo de barras", "codigo barras", "barcode", "ean", "sku"},
		Required: false,
		Width:    20,
		Help:     "Opcional. Formato texto para evitar que Excel pierda dígitos.",
		Text:     true,
	},
	{
		Key:      ColSalePrice,
		Header:   "Precio venta",
		Aliases:  []string{"precio venta", "precio de venta", "precio", "sale_price"},
		Required: true,
		Width:    16,
		Help:     "Obligatorio. En pesos COP, IVA incluido, para esta presentación.",
	},
	{
		Key:      ColTax,
		Header:   "IVA",
		Aliases:  []string{"iva", "impuesto", "tax"},
		Required: true,
		Width:    14,
		Help:     "Obligatorio. Excluido, Exento, 5%, 19% o INC 8% (no escribir solo 0).",
		Options:  []string{"Excluido", "Exento", "5%", "19%", "INC 8%"},
	},
	{
		Key:      ColInitialCost,
		Header:   "Costo inicial",
		Aliases:  []string{"costo inicial", "costo", "costo unitario", "initial_cost"},
		Required: false,
		Width:    16,
		Help:     "Opcional (obligatorio si hay stock inicial). En pesos COP por esta presentación; se convierte a unidad base.",
	},
	{
		Key:      ColInitialStock,
		Header:   "Stock inicial",
		Aliases:  []string{"stock inicial", "stock", "inventario inicial", "cantidad inicial", "initial_stock"}, //nolint:misspell // Spanish header aliases.
		Required: false,
		Width:    15,
		Help:     "Opcional. Cantidad en esta presentación (ej. 3 cajas); se convierte a unidad base en el kardex.",
	},
	{
		Key:     ColLotCode,
		Header:  "Lote",
		Aliases: []string{"lote", "lot", "lot_code", "numero de lote"},
		Width:   16,
		Help:    "Opcional (obligatorio si el producto exige lote y hay stock inicial). Código impreso en el empaque. Si hay varios lotes, repite la fila con cada lote y su stock.", //nolint:misspell // Spanish template help text.
		Text:    true,
	},
	{
		Key:     ColExpiresOn,
		Header:  "Vencimiento",
		Aliases: []string{"vencimiento", "fecha de vencimiento", "fecha vencimiento", "expires_on", "caducidad"},
		Width:   16,
		Help:    "Obligatorio si hay lote. Fecha completa: DD/MM/AAAA o AAAA-MM-DD. Si el empaque solo trae mes y año, usa el último día del mes.",
		Text:    true,
	},
	{
		Key:     ColRequiresLot,
		Header:  "Exige lote",
		Aliases: []string{"exige lote", "usa lote", "requiere lote", "lotes", "requires_lot"},
		Width:   12,
		Help:    "Opcional. Sí o No. Si se deja vacío, es Sí cuando hay lote o es medicamento.",
		Options: []string{"Sí", "No"},
	},
	{
		Key:     ColIsMedicine,
		Header:  "Medicamento",
		Aliases: []string{"medicamento", "es medicamento", "is_medicine"},
		Width:   14,
		Help:    "Opcional. Sí o No. Un medicamento siempre exige lote.",
		Options: []string{"Sí", "No"},
	},
}

// normalizeHeaderKey trims, NFC-normalizes, strips accents, lowercases, and
// collapses internal whitespace for resilient header and category matching.
func normalizeHeaderKey(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	stripped, _, err := transform.String(t, s)
	if err != nil {
		stripped = s
	}
	fields := strings.Fields(strings.ToLower(stripped))
	return strings.Join(fields, " ")
}

// normalizeProductNameKey trims, NFC-normalizes, lowercases, and collapses
// spaces while preserving accents so "Piña" and "Pina" remain distinct.
func normalizeProductNameKey(s string) string {
	nfc := norm.NFC.String(strings.TrimSpace(s))
	fields := strings.Fields(strings.ToLower(nfc))
	return strings.Join(fields, " ")
}

// cleanDisplayText trims and NFC-normalizes display text.
func cleanDisplayText(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}

func columnHeaderLookup() map[string]ColumnKey {
	m := make(map[string]ColumnKey, len(Columns)*4)
	for _, col := range Columns {
		m[normalizeHeaderKey(col.Header)] = col.Key
		for _, alias := range col.Aliases {
			m[normalizeHeaderKey(alias)] = col.Key
		}
	}
	return m
}
