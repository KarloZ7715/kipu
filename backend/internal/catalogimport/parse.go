package catalogimport

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
)

const (
	// XLSX structural guardrails applied before excelize materializes any sheet.
	maxXLSXCol     = 256
	maxXLSXRow     = 20_000
	maxXLSXCells   = 100_000
	maxCellChars   = 32_767 // Excel's own cell text limit
	maxEchoedRunes = 120
)

// FileError represents a file-level failure (format, encoding, size, missing
// headers, or row limit) that prevents row-by-row validation.
type FileError struct {
	Code           string
	Message        string
	MissingHeaders []string
}

func (e *FileError) Error() string {
	return fmt.Sprintf("catalogimport: %s: %s", e.Code, e.Message)
}

type rawCell struct {
	Value     string
	IsNumeric bool
	ErrCode   string // non-empty for structural cell errors (date, #N/A, empty formula, >32767 chars)
}

type rawRow struct {
	RowNumber int // 1-based spreadsheet row or CSV line number
	Cells     map[ColumnKey]rawCell
}

var (
	zipMagic  = []byte{0x50, 0x4B, 0x03, 0x04}
	ole2Magic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	utf8BOM   = []byte{0xEF, 0xBB, 0xBF}
)

// parseFile inspects magic bytes, validates file limits, maps headers, and
// returns non-blank data rows with their exact 1-based row numbers.
func parseFile(data []byte) ([]rawRow, error) {
	if len(data) == 0 {
		return nil, &FileError{Code: "empty_file", Message: "file is empty"}
	}
	if len(data) > MaxFileSizeBytes {
		return nil, &FileError{
			Code:    "file_too_large",
			Message: fmt.Sprintf("file exceeds maximum size of %d bytes", MaxFileSizeBytes),
		}
	}

	if bytes.HasPrefix(data, ole2Magic) {
		return nil, &FileError{
			Code:    "unsupported_xls_or_encrypted",
			Message: "legacy .xls or password-protected Excel files are not supported; save as .xlsx or .csv",
		}
	}
	if bytes.HasPrefix(data, zipMagic) {
		return parseXLSX(data)
	}
	return parseCSV(data)
}

// preScanXLSX streams worksheet XML inside the ZIP archive before excelize
// loads it, rejecting sparse high-column sheets (e.g. XFD), malformed cell
// references, excess row/cell counts, and oversized uncompressed entries.
func preScanXLSX(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return &FileError{Code: "invalid_xlsx", Message: "could not read XLSX archive"}
	}

	var totalUncompressed uint64
	for _, zf := range zr.File {
		totalUncompressed += zf.UncompressedSize64
		if totalUncompressed > MaxUnzipSizeBytes {
			return &FileError{Code: "invalid_xlsx", Message: "XLSX exceeds maximum uncompressed size"}
		}

		name := strings.ToLower(zf.Name)
		if !strings.HasPrefix(name, "xl/worksheets/") || !strings.HasSuffix(name, ".xml") {
			continue
		}

		if err := scanWorksheetXML(zf); err != nil {
			return err
		}
	}
	return nil
}

func scanWorksheetXML(zf *zip.File) error {
	rc, err := zf.Open()
	if err != nil {
		return &FileError{Code: "invalid_xlsx", Message: "could not open worksheet XML"}
	}
	defer func() { _ = rc.Close() }()

	lr := io.LimitReader(rc, MaxUnzipSizeBytes+1)
	dec := xml.NewDecoder(lr)
	cellCount := 0

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return &FileError{Code: "invalid_xlsx", Message: "malformed worksheet XML"}
		}

		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "row":
			for _, attr := range se.Attr {
				if attr.Name.Local == "r" {
					rowNum, convErr := strconv.Atoi(attr.Value)
					if convErr != nil || rowNum <= 0 {
						return &FileError{Code: "invalid_xlsx", Message: "invalid row reference in worksheet XML"}
					}
					if rowNum > maxXLSXRow {
						return &FileError{
							Code:    "too_many_rows",
							Message: fmt.Sprintf("worksheet exceeds maximum row index of %d", maxXLSXRow),
						}
					}
				}
			}
		case "c":
			cellCount++
			if cellCount > maxXLSXCells {
				return &FileError{
					Code:    "too_many_rows",
					Message: fmt.Sprintf("worksheet exceeds maximum of %d populated cells", maxXLSXCells),
				}
			}
			for _, attr := range se.Attr {
				if attr.Name.Local == "r" {
					col, row, refErr := parseCellRefBounds(attr.Value)
					if refErr != nil {
						return &FileError{Code: "invalid_xlsx", Message: "malformed cell reference in worksheet XML"}
					}
					if col > maxXLSXCol {
						return &FileError{
							Code:    "invalid_xlsx",
							Message: fmt.Sprintf("worksheet has cells beyond column %d", maxXLSXCol),
						}
					}
					if row > maxXLSXRow {
						return &FileError{
							Code:    "too_many_rows",
							Message: fmt.Sprintf("worksheet exceeds maximum row index of %d", maxXLSXRow),
						}
					}
				}
			}
		}
	}
}

func parseCellRefBounds(ref string) (col, row int, err error) {
	if ref == "" || len(ref) > 12 {
		return 0, 0, errors.New("bad ref length")
	}
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = col*26 + int(ref[i]-'A'+1)
		i++
	}
	if i == 0 || i > 3 || i == len(ref) {
		return 0, 0, errors.New("bad col")
	}
	row, err = strconv.Atoi(ref[i:])
	if err != nil || row <= 0 {
		return 0, 0, errors.New("bad row")
	}
	return col, row, nil
}

func parseXLSX(data []byte) ([]rawRow, error) {
	if err := preScanXLSX(data); err != nil {
		return nil, err
	}

	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		UnzipSizeLimit:    MaxUnzipSizeBytes,
		UnzipXMLSizeLimit: MaxUnzipSizeBytes,
		RawCellValue:      true,
	})
	if err != nil {
		return nil, &FileError{
			Code:    "invalid_xlsx",
			Message: "could not read XLSX file",
		}
	}
	defer func() { _ = f.Close() }()

	sheetName := pickDataSheet(f)
	if sheetName == "" {
		return nil, &FileError{Code: "empty_file", Message: "workbook contains no sheets"}
	}

	rows, err := f.GetRows(sheetName, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, &FileError{Code: "invalid_xlsx", Message: "could not read rows from XLSX sheet"}
	}
	if len(rows) == 0 {
		return nil, &FileError{Code: "empty_file", Message: "sheet is empty"}
	}

	colIndex, err := mapHeaders(rows[0])
	if err != nil {
		return nil, err
	}

	dateStyleCache := make(map[int]bool)
	out := make([]rawRow, 0, min(len(rows)-1, MaxRows))
	for i := 1; i < len(rows); i++ {
		rowNum := i + 1 // 1-based Excel row
		cells := collectCells(colIndex, rows[i], func(colIdx int, val string) rawCell {
			return inspectXLSXCell(f, sheetName, colIdx, rowNum, val, dateStyleCache)
		})
		out, err = appendRow(out, rowNum, cells)
		if err != nil {
			return nil, err
		}
	}

	if len(out) == 0 {
		return nil, &FileError{Code: "no_data_rows", Message: "file contains no data rows"}
	}
	return out, nil
}

func inspectXLSXCell(f *excelize.File, sheetName string, colIdx, rowNum int, val string, dateCache map[int]bool) rawCell {
	if utf8.RuneCountInString(val) > maxCellChars {
		return rawCell{Value: truncateValue(val), ErrCode: "cell_too_long"}
	}
	cellRef, err := excelize.CoordinatesToCellName(colIdx+1, rowNum)
	if err != nil {
		return rawCell{Value: val}
	}

	ct, ctErr := f.GetCellType(sheetName, cellRef)
	if ctErr != nil {
		return rawCell{Value: val}
	}

	if strings.TrimSpace(val) == "" {
		if formula, fErr := f.GetCellFormula(sheetName, cellRef); fErr == nil && strings.TrimSpace(formula) != "" {
			return rawCell{ErrCode: "empty_formula_cell"}
		}
		if ct != excelize.CellTypeError {
			return rawCell{}
		}
	}

	switch ct {
	case excelize.CellTypeError:
		return rawCell{Value: val, ErrCode: "excel_error_cell"}
	case excelize.CellTypeFormula:
		if strings.TrimSpace(val) == "" {
			return rawCell{ErrCode: "empty_formula_cell"}
		}
		// Formula with cached numeric-looking result: check if date-formatted.
		if isDateStyledCell(f, sheetName, cellRef, dateCache) {
			return rawCell{Value: val, ErrCode: "date_not_allowed"}
		}
		_, isNum := normalizeExcelNumeric(val)
		return rawCell{Value: val, IsNumeric: isNum}
	case excelize.CellTypeNumber, excelize.CellTypeUnset:
		if strings.TrimSpace(val) == "" {
			return rawCell{}
		}
		if isDateStyledCell(f, sheetName, cellRef, dateCache) {
			return rawCell{Value: val, ErrCode: "date_not_allowed"}
		}
		return rawCell{Value: val, IsNumeric: true}
	default:
		return rawCell{Value: val}
	}
}

func isDateStyledCell(f *excelize.File, sheetName, cellRef string, cache map[int]bool) bool {
	styleID, err := f.GetCellStyle(sheetName, cellRef)
	if err != nil || styleID == 0 {
		return false
	}
	if cached, ok := cache[styleID]; ok {
		return cached
	}
	isDate := false
	style, err := f.GetStyle(styleID)
	if err == nil && style != nil {
		if isBuiltinDateNumFmt(style.NumFmt) {
			isDate = true
		} else if style.CustomNumFmt != nil && isCustomDateFormat(*style.CustomNumFmt) {
			isDate = true
		}
	}
	cache[styleID] = isDate
	return isDate
}

func isBuiltinDateNumFmt(id int) bool {
	return (id >= 14 && id <= 22) ||
		(id >= 27 && id <= 36) ||
		(id >= 45 && id <= 47) ||
		(id >= 50 && id <= 58) ||
		(id >= 71 && id <= 81)
}

func isCustomDateFormat(fmtStr string) bool {
	// Strip quoted literals and bracketed locale/color tokens before checking
	// for date/time format tokens (y, m, d, h, s).
	var b strings.Builder
	inQuotes := false
	inBrackets := false
	escaped := false
	for i := range len(fmtStr) {
		ch := fmtStr[i]
		switch {
		case escaped:
			escaped = false
		case ch == '\\':
			escaped = true
		case ch == '"':
			inQuotes = !inQuotes
		case inQuotes:
		case ch == '[':
			inBrackets = true
		case ch == ']':
			inBrackets = false
		case !inBrackets:
			b.WriteByte(ch)
		}
	}
	lower := strings.ToLower(b.String())
	return strings.ContainsAny(lower, "ydhs")
}

func pickDataSheet(f *excelize.File) string {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return ""
	}
	want := normalizeHeaderKey(SheetDataName)
	for _, s := range sheets {
		if normalizeHeaderKey(s) == want {
			return s
		}
	}
	return sheets[0]
}

func parseCSV(data []byte) ([]rawRow, error) {
	// Reject binary payloads containing NUL bytes.
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, &FileError{Code: "invalid_csv", Message: "file is not a valid CSV or XLSX"}
	}

	data = bytes.TrimPrefix(data, utf8BOM)

	var text string
	if utf8.Valid(data) {
		text = string(data)
	} else {
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return nil, &FileError{Code: "invalid_encoding", Message: "could not decode CSV text"}
		}
		text = string(decoded)
	}

	firstLine := firstNonEmptyLine(text)
	if firstLine == "" {
		return nil, &FileError{Code: "empty_file", Message: "CSV file is empty"}
	}

	r := csv.NewReader(strings.NewReader(text))
	r.Comma = detectCSVDelimiter(firstLine)
	r.FieldsPerRecord = -1

	headerRec, err := r.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, &FileError{Code: "empty_file", Message: "CSV file is empty"}
		}
		return nil, &FileError{Code: "invalid_csv", Message: "could not parse CSV header row"}
	}

	colIndex, err := mapHeaders(headerRec)
	if err != nil {
		return nil, err
	}

	out := make([]rawRow, 0)
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parseErr *csv.ParseError
			if errors.As(err, &parseErr) {
				return nil, &FileError{
					Code:    "invalid_csv",
					Message: fmt.Sprintf("malformed CSV record at line %d", parseErr.Line),
				}
			}
			return nil, &FileError{Code: "invalid_csv", Message: "malformed CSV record"}
		}
		lineNum, _ := r.FieldPos(0)

		cells := collectCells(colIndex, rec, func(_ int, val string) rawCell {
			if utf8.RuneCountInString(val) > maxCellChars {
				return rawCell{Value: truncateValue(val), ErrCode: "cell_too_long"}
			}
			return rawCell{Value: val}
		})
		out, err = appendRow(out, lineNum, cells)
		if err != nil {
			return nil, err
		}
	}

	if len(out) == 0 {
		return nil, &FileError{Code: "no_data_rows", Message: "file contains no data rows"}
	}
	return out, nil
}

func collectCells(colIndex map[ColumnKey]int, record []string, build func(colIdx int, val string) rawCell) map[ColumnKey]rawCell {
	cells := make(map[ColumnKey]rawCell, len(colIndex))
	for key, idx := range colIndex {
		val := ""
		if idx < len(record) {
			val = record[idx]
		}
		cell := build(idx, val)
		if cell.ErrCode != "" || strings.TrimSpace(cell.Value) != "" {
			cells[key] = cell
		}
	}
	return cells
}

func appendRow(out []rawRow, rowNum int, cells map[ColumnKey]rawCell) ([]rawRow, error) {
	if len(cells) == 0 {
		return out, nil
	}
	if len(out) >= MaxRows {
		return nil, &FileError{
			Code:    "too_many_rows",
			Message: fmt.Sprintf("file exceeds maximum of %d data rows", MaxRows),
		}
	}
	return append(out, rawRow{RowNumber: rowNum, Cells: cells}), nil
}

func truncateValue(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxEchoedRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxEchoedRunes]) + "..."
}

func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func detectCSVDelimiter(headerLine string) rune {
	semi := strings.Count(headerLine, ";")
	comma := strings.Count(headerLine, ",")
	tab := strings.Count(headerLine, "\t")
	switch {
	case tab >= semi && tab >= comma && tab > 0:
		return '\t'
	case semi >= comma && semi > 0:
		return ';'
	default:
		return ','
	}
}

func mapHeaders(headers []string) (map[ColumnKey]int, error) {
	lookup := columnHeaderLookup()
	mapped := make(map[ColumnKey]int, len(Columns))
	for i, h := range headers {
		key, ok := lookup[normalizeHeaderKey(h)]
		if !ok {
			continue
		}
		if _, exists := mapped[key]; !exists {
			mapped[key] = i
		}
	}

	var missing []string
	for _, col := range Columns {
		if col.Required {
			if _, ok := mapped[col.Key]; !ok {
				missing = append(missing, col.Header)
			}
		}
	}
	if len(missing) > 0 {
		return nil, &FileError{
			Code:           "missing_headers",
			Message:        fmt.Sprintf("missing required columns: %s", strings.Join(missing, ", ")),
			MissingHeaders: missing,
		}
	}
	return mapped, nil
}
