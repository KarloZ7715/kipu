package catalogimport

import (
	"archive/zip"
	"bytes"
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
)

func TestParseSalePriceCents(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		numeric bool
		want    int64
		wantErr string
	}{
		{name: "es-CO thousands dot", raw: "12.500", want: 1_250_000},
		{name: "es-CO currency symbol and decimals", raw: "$ 12.500,50", want: 1_250_050},
		{name: "plain integer text", raw: "2500", want: 250_000},
		{name: "zero price", raw: "0", want: 0},
		{name: "numeric cell with dot decimal", raw: "1234.5", numeric: true, want: 123_450},
		{name: "numeric cell 1.234 has too many decimals for cents", raw: "1.234", numeric: true, wantErr: "too_many_decimals"},
		{name: "text 1.234 means 1234 pesos", raw: "1.234", want: 123_400},
		{name: "rejects US decimal dot in text", raw: "12500.50", wantErr: "invalid_price"},
		{name: "negative text", raw: "-500", wantErr: "negative_price"},
		{name: "negative numeric", raw: "-10", numeric: true, wantErr: "negative_price"},
		{name: "exceeds max cap (EAN scan)", raw: "7701234567890", wantErr: "price_out_of_range"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, errCode := parseSalePriceCents(tt.raw, tt.numeric)
			if errCode != tt.wantErr {
				t.Fatalf("errCode = %q, want %q (got=%d)", errCode, tt.wantErr, got)
			}
			if tt.wantErr == "" && got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParsePositiveFactor(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		numeric bool
		want    string
		wantErr string
	}{
		{name: "integer", raw: "24", want: "24"},
		{name: "es-CO comma decimal", raw: "0,5", want: "0.5"},
		{name: "dot decimal", raw: "0.25", want: "0.25"},
		{name: "numeric cell 1.000 is 1", raw: "1.000", numeric: true, want: "1"},
		{name: "text 1.000 rejected as ambiguous", raw: "1.000", wantErr: "ambiguous_thousands_separator"},
		{name: "zero rejected", raw: "0", wantErr: "non_positive_factor"},
		{name: "negative rejected", raw: "-2", wantErr: "non_positive_factor"},
		{name: "too many decimals", raw: "0.1234", wantErr: "too_many_decimals"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got, errCode := parsePositiveFactor(tt.raw, tt.numeric)
			if errCode != tt.wantErr {
				t.Fatalf("errCode = %q, want %q (got=%q)", errCode, tt.wantErr, got)
			}
			if tt.wantErr == "" && got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseTaxCell(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		numeric  bool
		wantType string
		wantRate string
		wantErr  string
	}{
		{name: "excluido", raw: "Excluido", wantType: "excluido", wantRate: "0.00"},
		{name: "exento", raw: "Exento (0%)", wantType: "exento", wantRate: "0.00"},
		{name: "bare zero text ambiguous", raw: "0", wantErr: "ambiguous_zero_tax"},
		{name: "zero percent text ambiguous", raw: "0%", wantErr: "ambiguous_zero_tax"},
		{name: "numeric zero ambiguous", raw: "0", numeric: true, wantErr: "ambiguous_zero_tax"},
		{name: "excel percent 0.19", raw: "0.19", numeric: true, wantType: "iva_19", wantRate: "19.00"},
		{name: "excel percent 0.05", raw: "0.05", numeric: true, wantType: "iva_5", wantRate: "5.00"},
		{name: "text 19%", raw: "19%", wantType: "iva_19", wantRate: "19.00"},
		{name: "text IVA 5%", raw: "IVA 5%", wantType: "iva_5", wantRate: "5.00"},
		{name: "INC 8%", raw: "INC 8%", wantType: "inc", wantRate: "8.00"},
		{name: "INC 4,5%", raw: "inc 4,5%", wantType: "inc", wantRate: "4.50"},
		{name: "numeric 0.08 rejected without INC", raw: "0.08", numeric: true, wantErr: "invalid_tax"},
		{name: "blank rejected", raw: "  ", wantErr: "required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, gotRate, errCode := parseTaxCell(tt.raw, tt.numeric)
			if errCode != tt.wantErr {
				t.Fatalf("errCode = %q, want %q", errCode, tt.wantErr)
			}
			if tt.wantErr == "" && (gotType != tt.wantType || gotRate != tt.wantRate) {
				t.Fatalf("got (%q, %q), want (%q, %q)", gotType, gotRate, tt.wantType, tt.wantRate)
			}
		})
	}
}

func TestParseBarcodeCell(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		numeric bool
		want    string
		wantErr string
	}{
		{name: "blank", raw: " ", want: ""},
		{name: "text EAN-13", raw: "7701234567890", want: "7701234567890"},
		{name: "numeric EAN-13", raw: "7701234567890", numeric: true, want: "7701234567890"},
		{name: "numeric scientific rejected", raw: "7.70123456789E+12", numeric: true, wantErr: "barcode_precision_lost"},
		{name: "numeric >15 digits rejected", raw: "1234567890123456", numeric: true, wantErr: "barcode_precision_lost"},
		{name: "csv scientific rejected", raw: "7,70123E+12", wantErr: "barcode_precision_lost"},
		{name: "non-ascii rejected", raw: "770ñ123", wantErr: "invalid_barcode"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, errCode := parseBarcodeCell(tt.raw, tt.numeric)
			if errCode != tt.wantErr {
				t.Fatalf("errCode = %q, want %q", errCode, tt.wantErr)
			}
			if tt.wantErr == "" {
				gotStr := ""
				if got != nil {
					gotStr = *got
				}
				if gotStr != tt.want {
					t.Fatalf("got %q, want %q", gotStr, tt.want)
				}
			}
		})
	}
}

func TestRatToCostMicrosHalfUp(t *testing.T) {
	// 20000 / 3 = 6666.66666666... -> rounds half-up to 6666.666667 = 6_666_666_667 micros.
	got, errCode := ratToCostMicrosHalfUp(big.NewRat(20_000, 3))
	if errCode != "" {
		t.Fatalf("errCode = %q", errCode)
	}
	if got != 6_666_666_667 {
		t.Fatalf("got %d, want 6666666667", got)
	}
}

func TestTemplateRoundTripXLSXAndCSV(t *testing.T) {
	xlsxBytes, err := GenerateXLSX()
	if err != nil {
		t.Fatalf("GenerateXLSX: %v", err)
	}

	// Add one row to the generated template and parse it back.
	f, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	if err := f.SetSheetRow(SheetDataName, "A2", &[]any{
		"Arroz 500 g", "Granos", "unit", "Unidad", 1, "7701234567890", 3500, "Excluido", 2400, 10,
	}); err != nil {
		t.Fatalf("SetSheetRow: %v", err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}
	_ = f.Close()

	rows, err := parseFile(buf.Bytes())
	if err != nil {
		t.Fatalf("parseFile XLSX: %v", err)
	}
	if len(rows) != 1 || rows[0].RowNumber != 2 {
		t.Fatalf("got %d rows (rowNum=%d), want 1 row at line 2", len(rows), rows[0].RowNumber)
	}
	if rows[0].Cells[ColName].Value != "Arroz 500 g" || !rows[0].Cells[ColSalePrice].IsNumeric {
		t.Fatalf("unexpected parsed cells: %+v", rows[0].Cells)
	}

	// CSV template round-trip.
	csvBytes, err := GenerateCSV()
	if err != nil {
		t.Fatalf("GenerateCSV: %v", err)
	}
	csvWithRow := append(csvBytes, []byte("Café;Despensa;kg;Libra;0,5;;18.500;5%;12.000;4\n")...)
	csvRows, err := parseFile(csvWithRow)
	if err != nil {
		t.Fatalf("parseFile CSV: %v", err)
	}
	if len(csvRows) != 1 || csvRows[0].RowNumber != 2 || csvRows[0].Cells[ColName].Value != "Café" {
		t.Fatalf("unexpected CSV rows: %+v", csvRows)
	}
}

func TestParseCSVWindows1252AndFileErrors(t *testing.T) {
	// Encode accented Spanish CSV in Windows-1252.
	raw := "Nombre;Categoría;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial\r\n" +
		"\r\n" +
		"Piña Oro;Frutas;kg;Unidad;1;;4.500;Excluido;2.800;5\r\n"
	win1252, err := charmap.Windows1252.NewEncoder().Bytes([]byte(raw))
	if err != nil {
		t.Fatalf("encode win1252: %v", err)
	}
	rows, err := parseFile(win1252)
	if err != nil {
		t.Fatalf("parseFile win1252: %v", err)
	}
	// Blank line 2 skipped, so Piña Oro is at line 3.
	if len(rows) != 1 || rows[0].RowNumber != 3 || rows[0].Cells[ColName].Value != "Piña Oro" {
		t.Fatalf("got %+v, want row 3 Piña Oro", rows)
	}

	// Legacy .xls magic bytes.
	_, err = parseFile(append([]byte{}, ole2Magic...))
	var fe *FileError
	if !errors.As(err, &fe) || fe.Code != "unsupported_xls_or_encrypted" {
		t.Fatalf("err = %v, want unsupported_xls_or_encrypted", err)
	}

	// Missing required headers.
	_, err = parseFile([]byte("Nombre;Categoría\nAgua;Bebidas\n"))
	if !errors.As(err, &fe) || fe.Code != "missing_headers" || len(fe.MissingHeaders) != 3 {
		t.Fatalf("err = %v, want missing_headers (3 missing)", err)
	}
}

func TestNormalizeExcelNumericArtifactsAndHugeExponent(t *testing.T) {
	// Real Excel 17-digit IEEE-754 decimal artifact for 19% and $1234.56.
	tt, tr, errCode := parseTaxCell("0.19000000000000001", true)
	if errCode != "" || tt != "iva_19" || tr != "19.00" {
		t.Fatalf("got (%q, %q, %q), want (iva_19, 19.00, '')", tt, tr, errCode)
	}
	cents, pErr := parseSalePriceCents("1234.5599999999999", true)
	if pErr != "" || cents != 123_456 {
		t.Fatalf("got (%d, %q), want (123456, '')", cents, pErr)
	}
	// Huge exponent must be rejected immediately without stalling big.Rat.
	if _, pErr := parseSalePriceCents("1e999999", true); pErr != "invalid_price" {
		t.Fatalf("1e999999 err = %q, want invalid_price", pErr)
	}
}

func buildMinimalXLSX(t *testing.T, sheetXML string) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="` + SheetDataName + `" sheetId="1" r:id="rId1"/></sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
</Relationships>`,
		"xl/worksheets/sheet1.xml": sheetXML,
	}
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestXLSXPreScanRejectsSparseHighColumnAndMalformedRef(t *testing.T) {
	sparse := buildMinimalXLSX(t, `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="inlineStr"><is><t>Nombre</t></is></c></row>
    <row r="2"><c r="XFD2"><v>1</v></c></row>
  </sheetData>
</worksheet>`)
	var fe *FileError
	if _, err := parseFile(sparse); !errors.As(err, &fe) || fe.Code != "invalid_xlsx" {
		t.Fatalf("sparse XFD err = %v, want invalid_xlsx", err)
	}

	malformed := buildMinimalXLSX(t, `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="BADREF"><v>1</v></c></row>
  </sheetData>
</worksheet>`)
	if _, err := parseFile(malformed); !errors.As(err, &fe) || fe.Code != "invalid_xlsx" {
		t.Fatalf("malformed ref err = %v, want invalid_xlsx", err)
	}
}

func TestXLSXDateErrorAndEmptyFormulaCells(t *testing.T) {
	// Build a workbook with a date-formatted price cell using excelize.
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetRow(sheet, "A1", &[]any{"Nombre", "Unidad base", "Precio venta", "IVA"})
	_ = f.SetSheetRow(sheet, "A2", &[]any{"Item Fecha", "unit", 46000, "Excluido"})
	dateStyle, err := f.NewStyle(&excelize.Style{NumFmt: 14})
	if err != nil {
		t.Fatalf("NewStyle: %v", err)
	}
	if err := f.SetCellStyle(sheet, "C2", "C2", dateStyle); err != nil {
		t.Fatalf("SetCellStyle: %v", err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}

	rows, err := parseFile(buf.Bytes())
	if err != nil {
		t.Fatalf("parseFile date sheet: %v", err)
	}
	if rows[0].Cells[ColSalePrice].ErrCode != "date_not_allowed" {
		t.Fatalf("date cell ErrCode = %q, want date_not_allowed", rows[0].Cells[ColSalePrice].ErrCode)
	}

	// Hand-built XML with #N/A error cell and uncached empty formula cell.
	special := buildMinimalXLSX(t, `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>Nombre</t></is></c>
      <c r="B1" t="inlineStr"><is><t>Unidad base</t></is></c>
      <c r="C1" t="inlineStr"><is><t>Precio venta</t></is></c>
      <c r="D1" t="inlineStr"><is><t>IVA</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="e"><v>#N/A</v></c>
      <c r="B2" t="inlineStr"><is><t>unit</t></is></c>
      <c r="C2"><f>1000+500</f></c>
      <c r="D2" t="inlineStr"><is><t>Excluido</t></is></c>
    </row>
  </sheetData>
</worksheet>`)
	sRows, err := parseFile(special)
	if err != nil {
		t.Fatalf("parseFile special: %v", err)
	}
	if sRows[0].Cells[ColName].ErrCode != "excel_error_cell" {
		t.Fatalf("error cell ErrCode = %q, want excel_error_cell", sRows[0].Cells[ColName].ErrCode)
	}
	if sRows[0].Cells[ColSalePrice].ErrCode != "empty_formula_cell" {
		t.Fatalf("empty formula ErrCode = %q, want empty_formula_cell", sRows[0].Cells[ColSalePrice].ErrCode)
	}

	// Oversized cell text is rejected and truncated in Value.
	huge := "Nombre;Unidad base;Precio venta;IVA\n" + strings.Repeat("A", maxCellChars+5) + ";unit;1000;Excluido\n"
	hRows, err := parseFile([]byte(huge))
	if err != nil {
		t.Fatalf("parseFile huge cell: %v", err)
	}
	if hRows[0].Cells[ColName].ErrCode != "cell_too_long" {
		t.Fatalf("huge cell ErrCode = %q, want cell_too_long", hRows[0].Cells[ColName].ErrCode)
	}
	if len(hRows[0].Cells[ColName].Value) > maxEchoedRunes+3 {
		t.Fatalf("huge cell Value was not truncated: len=%d", len(hRows[0].Cells[ColName].Value))
	}
}

func TestXLSXTextFormulaLotCodes(t *testing.T) {
	// t="str" marks a formula that returned text; a numeric result has no type.
	data := buildMinimalXLSX(t, `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>Nombre</t></is></c>
      <c r="B1" t="inlineStr"><is><t>Unidad base</t></is></c>
      <c r="C1" t="inlineStr"><is><t>Precio venta</t></is></c>
      <c r="D1" t="inlineStr"><is><t>IVA</t></is></c>
      <c r="E1" t="inlineStr"><is><t>Lote</t></is></c>
    </row>
    <row r="2"><c r="E2" t="str"><f>TEXT(G2,"00000")</f><v>00123</v></c><c r="G2"><v>123</v></c></row>
    <row r="3"><c r="E3" t="str"><f>"12"&amp;"E4"</f><v>12E4</v></c></row>
    <row r="4"><c r="E4"><f>100+23</f><v>123</v></c></row>
  </sheetData>
</worksheet>`)
	rows, err := parseFile(data)
	if err != nil {
		t.Fatalf("parseFile: %v", err)
	}
	want := []string{"00123", "12E4", "123"}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d", len(rows), len(want))
	}
	for i, row := range rows {
		cell := row.Cells[ColLotCode]
		code, errCode := parseLotCodeCell(cell.Value, cell.IsNumeric)
		if cell.ErrCode != "" || errCode != "" || code != want[i] {
			t.Errorf("row %d: cell %+v parsed as %q, %q; want %q", row.RowNumber, cell, code, errCode, want[i])
		}
	}
}

func TestLotesHeaderIsNotRequiresLot(t *testing.T) {
	if key, ok := columnHeaderLookup()[normalizeHeaderKey("Lotes")]; ok {
		t.Errorf("header Lotes maps to %s, want no column", key)
	}
}

func TestCompareLotKeys(t *testing.T) {
	low, high := uuid.UUID{0: 1}, uuid.UUID{0: 2}
	want := []lotKey{{low, "A"}, {low, "B"}, {high, "A"}, {high, "C"}}
	got := []lotKey{want[3], want[1], want[2], want[0]}
	slices.SortFunc(got, compareLotKeys)
	if !slices.Equal(got, want) {
		t.Errorf("sorted lots = %v, want %v", got, want)
	}
}
