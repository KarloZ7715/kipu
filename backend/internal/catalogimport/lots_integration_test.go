package catalogimport_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"

	"github.com/KarloZ7715/kipu/backend/internal/catalogimport"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
)

const lotHeader = "Nombre;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial;Lote;Vencimiento;Exige lote;Medicamento\n"

func seedLotTenant(t *testing.T) (pgx.Tx, tenantFixture) {
	t.Helper()
	tx := rolledBack(t, appPool(t, 0))
	f := seedTenant(t, tx)
	if _, err := signup.SetModule(t.Context(), tx, f.tenantID, inventory.ModuleLots, true); err != nil {
		t.Fatalf("enable lots: %v", err)
	}
	return tx, f
}

func formatErrors(errs []catalogimport.RowError) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = fmt.Sprintf("%d %s %s %d", e.Row, e.Column, e.Code, e.RelatedRow)
	}
	return out
}

func TestImportLotRules(t *testing.T) {
	tx, f := seedLotTenant(t)

	for name, tt := range map[string]struct {
		rows []string
		want []string // row, column, code, related row
	}{
		"missing lot and expiry": {
			[]string{"A;unit;;;;1000;Excluido;500;1;;;Sí;", "B;unit;;;;1000;Excluido;500;1;L1;;;", "C;unit;;;;1000;Excluido;500;1;;31/12/2090;;"},
			[]string{"2 lot_code required 0", "2 expires_on required 0", "3 expires_on required 0", "4 lot_code required 0"},
		},
		"medicine infers the lot": {
			[]string{"A;unit;;;;1000;Excluido;500;1;;;;Sí"},
			[]string{"2 lot_code required 0", "2 expires_on required 0"},
		},
		"medicine without lots": {
			[]string{"A;unit;;;;1000;Excluido;;;;;No;Sí", "B;unit;U;1;;1000;Excluido;;;;;No;", "B;unit;C;2;;1000;Excluido;;;;;;Sí"},
			[]string{"2 requires_lot medicine_requires_lot 0", "4 is_medicine medicine_requires_lot 3"},
		},
		"lot on a product that refuses it": {
			[]string{"A;unit;;;;1000;Excluido;500;1;L1;2090-12-31;No;"},
			[]string{"2 lot_code lot_not_allowed 0"},
		},
		"conflicting flags": {
			[]string{"A;unit;U;1;;1000;Excluido;;;;;Sí;Sí", "A;unit;C;2;;1000;Excluido;;;;;No;No"},
			[]string{"3 requires_lot conflicting_requires_lot 2", "3 is_medicine conflicting_is_medicine 2"},
		},
		"same lot with two dates, across presentations": {
			[]string{"A;unit;U;1;;1000;Excluido;500;1;l1;2090-12-31;;", "A;unit;C;2;;2000;Excluido;500;1; L1 ;2090-12-30;;"},
			[]string{"3 expires_on conflicting_expiry 2"},
		},
		"repeated lot of a presentation": {
			[]string{"A;unit;;;;1000;Excluido;500;1;l1;2090-12-31;;", "A;unit;;;;1000;Excluido;500;1;L1;2090-12-31;;"},
			[]string{"3 lot_code duplicate_lot_in_presentation 2"},
		},
		"lots describe the presentation differently": {
			[]string{"A;unit;C;2;77;1000;Excluido;500;1;L1;2090-12-31;;", "A;unit;C;3;78;1001;5%;500;1;L2;2090-12-31;;"},
			[]string{"3 conversion_factor conflicting_conversion_factor 2", "3 sale_price conflicting_sale_price 2", "3 tax conflicting_tax 2", "3 barcode conflicting_barcode 2"},
		},
		"barcode shared with another presentation": {
			[]string{"A;unit;U;1;77;1000;Excluido;500;1;L1;2090-12-31;;", "A;unit;C;2;77;1000;Excluido;500;1;L2;2090-12-31;;", "B;unit;U;1;77;1000;Excluido;500;1;L1;2090-12-31;;"},
			[]string{"3 barcode duplicate_barcode_in_file 2", "4 barcode duplicate_barcode_in_file 2"},
		},
		"presentation repeated without a lot": {
			[]string{"A;unit;;;;1000;Excluido;;;;;;", "A;unit;;;;1000;Excluido;500;1;L1;2090-12-31;;"},
			[]string{"3 presentation duplicate_presentation_in_product 2"},
		},
		"bad cells": {
			[]string{"A;unit;;;;1000;Excluido;500;1;L#1;31/02/2090;quizás;", "B;unit;;;;1000;Excluido;500;1;L1;03/2090;;", "C;unit;;;;1000;Excluido;500;1;L1;1999-12-31;;"},
			[]string{"2 lot_code invalid_lot_code 0", "2 expires_on invalid_expiry 0", "2 requires_lot invalid_boolean 0", "3 expires_on expiry_day_required 0", "4 expires_on expiry_out_of_range 0"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			report, err := catalogimport.Validate(f.ctx(t), tx, f.tenantID, []byte(lotHeader+strings.Join(tt.rows, "\n")))
			if err != nil {
				t.Fatal(err)
			}
			if got := formatErrors(report.Errors); !slices.Equal(got, tt.want) {
				t.Errorf("errors = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestImportNeedsTheLotsModule(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seedTenant(t, tx)

	for _, row := range []string{
		"A;unit;;;;1000;Excluido;;;;;Sí;",
		"A;unit;;;;1000;Excluido;;;;;;Sí",
		"A;unit;;;;1000;Excluido;500;1;L1;2090-12-31;;",
		"A;unit;;;;1000;Excluido;500;1;;2090-12-31;;",
	} {
		var fe *catalogimport.FileError
		if _, err := catalogimport.Validate(f.ctx(t), tx, f.tenantID, []byte(lotHeader+row)); !errors.As(err, &fe) || fe.Code != "lots_module_disabled" {
			t.Errorf("Validate(%q): error = %v, want lots_module_disabled", row, err)
		}
		if _, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, []byte(lotHeader+row)); !errors.As(err, &fe) || fe.Code != "lots_module_disabled" {
			t.Errorf("Commit(%q): error = %v, want lots_module_disabled", row, err)
		}
	}
	if _, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, []byte(lotHeader+"A;unit;;;;1000;Excluido;500;1;;;No;No")); err != nil {
		t.Errorf("a file without lots: %v", err)
	}
}

func TestImportSeveralLots(t *testing.T) {
	tx, f := seedLotTenant(t)

	// Lot L1 is in two presentations, and L2 expired.
	data := []byte(lotHeader +
		"Dolex;unit;Caja;10;770;10.000;Excluido;5.000;2;l1;31/12/2090;;Sí\n" +
		"Dolex;unit;Caja;10;770;10.000;Excluido;6.000;3;L2;2020-01-31;;\n" +
		"Dolex;unit;Unidad;1;771;1.200;Excluido;800;20;L1;2090-12-31;;\n" +
		"Dolex;unit;Sobre;2;772;2.200;Excluido;1.000;0;;;;\n" +
		"Jabón;unit;;;773;3.000;19%;2.000;4;;;;\n")

	report, err := catalogimport.Validate(f.ctx(t), tx, f.tenantID, data)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid || report.Summary.Products != 2 || report.Summary.Presentations != 4 || report.Summary.Rows != 5 {
		t.Fatalf("report = %+v", report)
	}
	wantWarnings := []catalogimport.RowWarning{
		{Row: 3, Column: "expires_on", Code: "expired_initial_stock", Value: "2020-01-31"},
		{Row: 5, Column: "initial_cost", Code: "cost_ignored_for_lot_product"},
	}
	if !slices.Equal(report.Warnings, wantWarnings) {
		t.Errorf("warnings = %+v, want %+v", report.Warnings, wantWarnings)
	}
	if s := report.Sample[0]; s.LotCode != "L1" || s.ExpiresOn != "2090-12-31" || !s.RequiresLot || !s.IsMedicine {
		t.Errorf("sample = %+v", s)
	}

	res, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, data)
	if err != nil {
		t.Fatal(err)
	}
	want := catalogimport.CommitResult{ProductsCreated: 2, PresentationsCreated: 4, BatchesCreated: 2, MovementsCreated: 4, BalancesCreated: 3}
	if res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}

	var productID uuid.UUID
	if err := database.WithTenant(f.ctx(t), tx, f.tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(f.ctx(t), "SELECT id FROM products WHERE tenant_id = $1 AND name = 'Dolex' AND requires_lot AND is_medicine", f.tenantID).Scan(&productID)
	}); err != nil {
		t.Fatal(err)
	}
	stock, err := inventory.ListProductBatches(f.ctx(t), tx, f.tenantID, productID, true)
	if err != nil {
		t.Fatal(err)
	}
	// L1 costs (20 at 500 + 20 at 800) / 40 = 650.
	if len(stock.Balances) != 2 || *stock.Balances[0].LotCode != "L2" || !stock.Balances[0].Expired ||
		*stock.Balances[1].LotCode != "L1" || stock.Balances[1].Quantity != "40.000" || *stock.Balances[1].AvgCost != "650.000000" ||
		stock.Expired != "30.000" {
		t.Errorf("stock = %+v", stock)
	}

	// The expired lot cannot be sold.
	err = database.WithTenant(f.ctx(t), tx, f.tenantID, func(tx pgx.Tx) error {
		_, err := inventory.SellStock(f.ctx(t), tx, uuid.New(), []inventory.SaleLine{{LocationID: f.locationID, ProductID: productID, QtyMilli: 41_000}})
		return err
	})
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Errorf("sell more than the valid lot: error = %v, want ErrInsufficientStock", err)
	}
	err = database.WithTenant(f.ctx(t), tx, f.tenantID, func(tx pgx.Tx) error {
		_, err := inventory.SellStock(f.ctx(t), tx, uuid.New(), []inventory.SaleLine{{
			LocationID: f.locationID, ProductID: productID, QtyMilli: 1_000,
			Picks: []inventory.BatchPick{{BatchID: *stock.Balances[0].BatchID, QtyMilli: 1_000}},
		}})
		return err
	})
	if !errors.Is(err, inventory.ErrBatchExpired) {
		t.Errorf("sell the expired lot: error = %v, want ErrBatchExpired", err)
	}
}

func TestImportCountsPresentationsNotLots(t *testing.T) {
	tx, f := seedLotTenant(t)
	var rows strings.Builder
	rows.WriteString(lotHeader)
	for i := range 60 {
		fmt.Fprintf(&rows, "A;unit;;;77;1000;Excluido;500;1;L%d;2090-12-31;;\n", i)
	}
	report, err := catalogimport.Validate(f.ctx(t), tx, f.tenantID, []byte(rows.String()))
	if err != nil || !report.Valid || report.Summary.Presentations != 1 {
		t.Fatalf("60 lots of a presentation = %+v, %v", report, err)
	}
}

// TestImportManyLots guards against a round trip per lot, which would make the
// largest files exceed the API's 30s write timeout. The limit leaves room for the
// race detector on slow CI runners.
func TestImportManyLots(t *testing.T) {
	tx, f := seedLotTenant(t)
	const lots = 2000
	var rows strings.Builder
	rows.WriteString(lotHeader)
	for i := range lots {
		fmt.Fprintf(&rows, "Item %d;unit;;;;1000;Excluido;500;1;L%d;2090-12-31;;\n", i/5, i)
	}
	start := time.Now()
	res, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, []byte(rows.String()))
	if err != nil || res.BatchesCreated != lots {
		t.Fatalf("Commit() = %+v, %v", res, err)
	}
	if elapsed := time.Since(start); elapsed > 25*time.Second {
		t.Errorf("import took %v", elapsed)
	}
}

func TestImportLotsFromXLSX(t *testing.T) {
	tx, f := seedLotTenant(t)
	template, err := catalogimport.GenerateXLSX()
	if err != nil {
		t.Fatal(err)
	}

	type cell struct {
		column string // K is Lote, L is Vencimiento
		value  any
		format string
	}
	full, month, noYear := "dd/mm/yyyy", "mmm-yy", "d-mmm"
	for name, tt := range map[string]struct {
		date1904 bool
		cell     cell
		want     []string
		expires  string
	}{
		"typed text":          {cell: cell{"L", "31/12/2027", ""}, expires: "2027-12-31"},
		"date cell":           {cell: cell{"L", 46752, full}, expires: "2027-12-31"},
		"date cell from 1904": {date1904: true, cell: cell{"L", 46752 - 1462, full}, expires: "2027-12-31"},
		"date cell with time": {cell: cell{"L", 46752.75, "yyyy-mm-dd hh:mm"}, expires: "2027-12-31"},
		"month only":          {cell: cell{"L", 46752, month}, want: []string{"2 expires_on expiry_day_required 0"}},
		"no year":             {cell: cell{"L", 46752, noYear}, want: []string{"2 expires_on expiry_year_required 0"}},
		"plain number":        {cell: cell{"L", 46752, "0"}, want: []string{"2 expires_on invalid_expiry 0"}},
		"date in the lot":     {cell: cell{"K", 46752, full}, want: []string{"2 lot_code date_not_allowed 0"}},
		"month in the lot":    {cell: cell{"K", 46752, month}, want: []string{"2 lot_code date_not_allowed 0"}},
	} {
		t.Run(name, func(t *testing.T) {
			wb, err := excelize.OpenReader(bytes.NewReader(template))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = wb.Close() }()
			if err := wb.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &tt.date1904}); err != nil {
				t.Fatal(err)
			}
			if err := wb.SetSheetRow(catalogimport.SheetDataName, "A2", &[]any{
				"Item", "", "unit", "Unidad", 1, "", 1000, "Excluido", 500, 1, "MAR25", "31/12/2027", "Sí", true,
			}); err != nil {
				t.Fatal(err)
			}
			ref := tt.cell.column + "2"
			if err := wb.SetCellValue(catalogimport.SheetDataName, ref, tt.cell.value); err != nil {
				t.Fatal(err)
			}
			if tt.cell.format != "" {
				style, err := wb.NewStyle(&excelize.Style{CustomNumFmt: &tt.cell.format})
				if err != nil {
					t.Fatal(err)
				}
				if err := wb.SetCellStyle(catalogimport.SheetDataName, ref, ref, style); err != nil {
					t.Fatal(err)
				}
			}
			var buf bytes.Buffer
			if err := wb.Write(&buf); err != nil {
				t.Fatal(err)
			}

			report, err := catalogimport.Validate(f.ctx(t), tx, f.tenantID, buf.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if got := formatErrors(report.Errors); !slices.Equal(got, tt.want) {
				t.Fatalf("errors = %q, want %q", got, tt.want)
			}
			if tt.expires != "" && (report.Sample[0].ExpiresOn != tt.expires || report.Sample[0].LotCode != "MAR25" || !report.Sample[0].IsMedicine) {
				t.Errorf("sample = %+v, want it to expire on %s", report.Sample[0], tt.expires)
			}
		})
	}
}
