package catalogimport

import (
	"bytes"
	"encoding/csv"
	"fmt"

	"github.com/xuri/excelize/v2"
)

func headerRow() []string {
	headers := make([]string, len(Columns))
	for i, col := range Columns {
		headers[i] = col.Header
	}
	return headers
}

// GenerateCSV builds a UTF-8 (with BOM) semicolon-delimited CSV template with
// headers only, derived from Columns so it cannot drift from the parser.
func GenerateCSV() ([]byte, error) {
	var buf bytes.Buffer
	// UTF-8 BOM so Excel in es-CO opens accented headers cleanly.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})

	w := csv.NewWriter(&buf)
	w.Comma = ';'

	if err := w.Write(headerRow()); err != nil {
		return nil, fmt.Errorf("catalogimport: write csv headers: %w", err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("catalogimport: flush csv template: %w", err)
	}
	return buf.Bytes(), nil
}

// GenerateXLSX builds an XLSX template with:
//   - SheetDataName: headers only, text format on Barcode, dropdowns on Base Unit and Tax.
//   - SheetInstructionsName: column guide and example rows so examples are never imported by mistake.
func GenerateXLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	defaultSheet := f.GetSheetName(0)
	if err := f.SetSheetName(defaultSheet, SheetDataName); err != nil {
		return nil, fmt.Errorf("catalogimport: rename data sheet: %w", err)
	}

	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#2F4F3E"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
	})
	if err != nil {
		return nil, fmt.Errorf("catalogimport: create header style: %w", err)
	}

	textStyle, err := f.NewStyle(&excelize.Style{
		NumFmt: 49, // "@" text format so barcodes never turn into scientific notation
	})
	if err != nil {
		return nil, fmt.Errorf("catalogimport: create text style: %w", err)
	}

	for i, col := range Columns {
		colName, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return nil, fmt.Errorf("catalogimport: column name: %w", err)
		}
		cell := colName + "1"
		if err := f.SetCellValue(SheetDataName, cell, col.Header); err != nil {
			return nil, fmt.Errorf("catalogimport: set header %s: %w", cell, err)
		}
		if err := f.SetColWidth(SheetDataName, colName, colName, col.Width); err != nil {
			return nil, fmt.Errorf("catalogimport: set col width %s: %w", colName, err)
		}
		if col.Key == ColBarcode {
			if err := f.SetCellStyle(SheetDataName, colName+"2", fmt.Sprintf("%s%d", colName, MaxRows+1), textStyle); err != nil {
				return nil, fmt.Errorf("catalogimport: set barcode text style: %w", err)
			}
		}
	}

	lastCol, err := excelize.ColumnNumberToName(len(Columns))
	if err != nil {
		return nil, fmt.Errorf("catalogimport: last col name: %w", err)
	}
	if err := f.SetCellStyle(SheetDataName, "A1", lastCol+"1", headerStyle); err != nil {
		return nil, fmt.Errorf("catalogimport: set header style: %w", err)
	}
	if err := f.SetRowHeight(SheetDataName, 1, 24); err != nil {
		return nil, fmt.Errorf("catalogimport: set header row height: %w", err)
	}
	if err := f.SetPanes(SheetDataName, &excelize.Panes{
		Freeze:      true,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	}); err != nil {
		return nil, fmt.Errorf("catalogimport: freeze header row: %w", err)
	}

	// Add Excel dropdown validations for Base Unit (col C) and Tax (col H).
	unitDV := excelize.NewDataValidation(true)
	unitDV.Sqref = fmt.Sprintf("C2:C%d", MaxRows+1)
	if err := unitDV.SetDropList([]string{"unit", "kg", "g", "l", "ml", "m"}); err != nil {
		return nil, fmt.Errorf("catalogimport: set unit dropdown: %w", err)
	}
	if err := f.AddDataValidation(SheetDataName, unitDV); err != nil {
		return nil, fmt.Errorf("catalogimport: add unit validation: %w", err)
	}

	taxDV := excelize.NewDataValidation(true)
	taxDV.Sqref = fmt.Sprintf("H2:H%d", MaxRows+1)
	if err := taxDV.SetDropList([]string{"Excluido", "Exento", "5%", "19%", "INC 8%"}); err != nil {
		return nil, fmt.Errorf("catalogimport: set tax dropdown: %w", err)
	}
	if err := f.AddDataValidation(SheetDataName, taxDV); err != nil {
		return nil, fmt.Errorf("catalogimport: add tax validation: %w", err)
	}

	// Build Instructions sheet with column reference and examples.
	if _, err := f.NewSheet(SheetInstructionsName); err != nil {
		return nil, fmt.Errorf("catalogimport: create instructions sheet: %w", err)
	}
	if err := f.SetColWidth(SheetInstructionsName, "A", "A", 22); err != nil {
		return nil, err
	}
	if err := f.SetColWidth(SheetInstructionsName, "B", "B", 14); err != nil {
		return nil, err
	}
	if err := f.SetColWidth(SheetInstructionsName, "C", "C", 78); err != nil {
		return nil, err
	}

	guideRows := [][]string{
		{"Columna", "Obligatoria", "Descripción"},
	}
	for _, col := range Columns {
		req := "No"
		if col.Required {
			req = "Sí"
		}
		guideRows = append(guideRows, []string{col.Header, req, col.Help})
	}
	guideRows = append(guideRows,
		[]string{},
		[]string{"Ejemplos (copiar a la hoja " + SheetDataName + " solo como referencia):"},
	)

	guideRows = append(guideRows,
		headerRow(),
		[]string{"Agua Mineral 600 ml", "Bebidas", "unit", "Unidad", "1", "7701234567890", "2500", "Excluido", "1400", "24"},
		[]string{"Agua Mineral 600 ml", "Bebidas", "unit", "Paca x24", "24", "7701234567891", "54000", "Excluido", "31200", "3"},
		[]string{"Café Molido Artesanal", "Despensa", "kg", "Libra 500 g", "0,5", "", "18500", "5%", "12000", "10"},
	)

	for rowIdx, row := range guideRows {
		for colIdx, val := range row {
			cell, err := excelize.CoordinatesToCellName(colIdx+1, rowIdx+1)
			if err != nil {
				return nil, err
			}
			if err := f.SetCellValue(SheetInstructionsName, cell, val); err != nil {
				return nil, err
			}
		}
	}
	if err := f.SetCellStyle(SheetInstructionsName, "A1", "C1", headerStyle); err != nil {
		return nil, err
	}

	f.SetActiveSheet(0)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, fmt.Errorf("catalogimport: write xlsx buffer: %w", err)
	}
	return buf.Bytes(), nil
}
