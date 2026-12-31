package reports

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/database"
)

// Files open in a spreadsheet set to Spanish (Colombia): fields end with ";",
// decimals with ",", and a byte order mark keeps the accents.

var bogota = time.FixedZone("America/Bogota", -5*60*60) // Without daylight saving since 1993.

// methodNames are the payment methods as the app names them, in its order.
var methodNames = []struct{ method, name string }{
	{"cash", "Efectivo"},
	{"nequi", "Nequi"},
	{"daviplata", "Daviplata"},
	{"bre_b", "Bre-B"},
	{"bank_transfer", "Transferencia"},
	{"debit_card", "Tarjeta débito"},
	{"credit_card", "Tarjeta crédito"},
	{"store_credit", "Saldo a favor"},
	{"on_account", "Fiado"},
}

// byteOrderMark tells Excel that the file is UTF-8.
var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

var unitNames = map[string]string{"unit": "Unidad", "kg": "kg", "g": "g", "l": "L", "ml": "mL", "m": "m"}

// SalesCSV is Sales with a row per day and a column per payment method used.
func SalesCSV(ctx context.Context, db database.Beginner, tenantID uuid.UUID, period Period) ([]byte, error) {
	report, err := Sales(ctx, db, tenantID, period)
	if err != nil {
		return nil, err
	}
	header := []string{
		"Fecha", "Ventas", "Devoluciones", "Vendido", "Devuelto", "Total", "Total sin impuestos",
		"Costo", "Utilidad bruta", "Redondeo de efectivo",
	}
	var methods []string
	for _, m := range methodNames {
		if slices.ContainsFunc(report.Payments, func(p PaymentFigures) bool { return p.Method == m.method }) {
			methods = append(methods, m.method)
			header = append(header, m.name)
		}
	}
	row := func(day string, f SalesFigures, payments []PaymentFigures) []string {
		cells := []string{
			day, strconv.FormatInt(f.SaleCount, 10), strconv.FormatInt(f.ReturnCount, 10),
			pesos(f.SoldCents), pesos(f.ReturnedCents), pesos(f.TotalCents), pesos(f.NetCents),
			pesos(f.CostCents), pesos(f.ProfitCents), pesos(f.CashRoundingCents),
		}
		for _, method := range methods {
			var cents int64
			for _, p := range payments {
				if p.Method == method {
					cents = p.PaidCents - p.RefundedCents
				}
			}
			cells = append(cells, pesos(cents))
		}
		return cells
	}
	rows := [][]string{header}
	for _, d := range report.Days {
		rows = append(rows, row(d.Day, d.SalesFigures, d.Payments))
	}
	return writeCSV(append(rows, row("Total", report.Totals, report.Payments)))
}

// ProductsCSV is Products with every product.
func ProductsCSV(ctx context.Context, db database.Beginner, tenantID uuid.UUID, period Period, sort ProductSort) ([]byte, error) {
	page, err := Products(ctx, db, tenantID, period, sort, everything)
	if err != nil {
		return nil, err
	}
	rows := [][]string{{"Producto", "Unidad base", "Cantidad vendida", "Total sin impuestos", "Costo", "Utilidad bruta", "Existencias hoy"}} //nolint:misspell // Spanish file.
	for _, p := range page.Items {
		rows = append(rows, []string{
			text(p.Name), unitNames[p.BaseUnit], decimal(p.Quantity), pesos(p.NetCents), pesos(p.CostCents), pesos(p.ProfitCents), decimal(p.OnHand),
		})
	}
	return writeCSV(rows)
}

// UnsoldCSV is Unsold with every product.
func UnsoldCSV(ctx context.Context, db database.Beginner, tenantID uuid.UUID, period Period) ([]byte, error) {
	page, err := Unsold(ctx, db, tenantID, period, everything)
	if err != nil {
		return nil, err
	}
	rows := [][]string{{"Producto", "Unidad base", "Existencias hoy", "Valor al costo", "Última venta"}} //nolint:misspell // Spanish file.
	for _, p := range page.Items {
		last := "Nunca"
		if p.LastSoldAt != nil {
			last = p.LastSoldAt.In(bogota).Format(time.DateOnly)
		}
		rows = append(rows, []string{text(p.Name), unitNames[p.BaseUnit], decimal(p.OnHand), pesos(p.ValueCents), last})
	}
	return writeCSV(rows)
}

// StockCSV is Stock with every product.
func StockCSV(ctx context.Context, db database.Beginner, tenantID uuid.UUID) ([]byte, error) {
	report, err := Stock(ctx, db, tenantID, everything)
	if err != nil {
		return nil, err
	}
	rows := [][]string{{"Producto", "Unidad base", "Existencias", "Valor al costo", "Valor vencido", "Costo de existencias negativas"}} //nolint:misspell // Spanish file.
	for _, p := range report.Items {
		rows = append(rows, []string{
			text(p.Name), unitNames[p.BaseUnit], decimal(p.OnHand), pesos(p.ValueCents), pesos(p.ExpiredCents), pesos(p.NegativeCents),
		})
	}
	t := report.Totals
	return writeCSV(append(rows, []string{"Total", "", "", pesos(t.ValueCents), pesos(t.ExpiredCents), pesos(t.NegativeCents)}))
}

func writeCSV(rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(byteOrderMark)
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	if err := w.WriteAll(rows); err != nil {
		return nil, fmt.Errorf("reports: write csv: %w", err)
	}
	return buf.Bytes(), nil
}

// pesos writes cents as pesos, without a thousands separator.
func pesos(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	if cents%100 == 0 {
		return sign + strconv.FormatInt(cents/100, 10)
	}
	return fmt.Sprintf("%s%d,%02d", sign, cents/100, cents%100)
}

// decimal writes a 3-decimal string without its trailing zeros.
func decimal(raw string) string {
	if strings.Contains(raw, ".") {
		raw = strings.TrimRight(strings.TrimRight(raw, "0"), ".")
	}
	return strings.ReplaceAll(raw, ".", ",")
}

// text keeps a spreadsheet from running a name that looks like a formula.
func text(raw string) string {
	if raw != "" && strings.ContainsRune("=+-@\t\r", rune(raw[0])) {
		return "'" + raw
	}
	return raw
}
