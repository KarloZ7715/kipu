import { describe, expect, it } from 'vitest'
import {
  COLUMN_LABELS,
  FILE_ERROR_MESSAGES,
  ROW_ERROR_MESSAGES,
  WARNING_MESSAGES,
} from '@/lib/catalog-import-messages'

// Read the codes from the Go source, so a new backend code without Spanish copy
// fails here.
const sources = import.meta.glob<string>(
  [
    '../../../backend/internal/catalogimport/*.go',
    '!../../../backend/internal/catalogimport/*_test.go',
  ],
  { query: '?raw', import: 'default', eager: true },
)
const source = Object.values(sources).join('\n')

const fileErrorPattern =
  /(?:FileError\{[^}]*?\bCode:\s*|const Code\w+ = )"(\w+)"/g
const warningPattern = /RowWarning\{[^}]*?\bCode:\s*"(\w+)"/g
// Ways a row error code is written: a Code or ErrCode field, a variable, a call
// to fail, or the last value of a parser's return.
const rowErrorPatterns = [
  /\b(?:Err)?Code:\s*"(\w+)"(?! \+)/g,
  /\bcode :?= "(\w+)"/g,
  /\bfail\(Col\w+, "(\w+)"/g,
  /\breturn [^\n]*,\s*"(\w+)"$/gm,
]
// parseRatCell's codes, which its callers replace.
const internalCodes = new Set(['empty', 'invalid_number'])

function matches(text: string, pattern: RegExp): string[] {
  return [...text.matchAll(pattern)].map((m) => m[1])
}

const columns = new Map(
  [...source.matchAll(/\b(Col\w+)\s+ColumnKey = "(\w+)"/g)].map((m) => [
    m[1],
    m[2],
  ]),
)

const fileCodes = matches(source, fileErrorPattern)
const warningCodes = matches(source, warningPattern)

const rest = source
  .replace(fileErrorPattern, '')
  .replace(warningPattern, '')
// "conflicting_" + column codes are built at run time from these columns.
const conflictColumns = [
  ...matches(rest, /\bfirstFlag\((Col\w+),/g),
  ...matches(rest, /\{(Col\w+), [^\n]*\},$/gm),
]
const rowCodes = [
  ...rowErrorPatterns.flatMap((p) => matches(rest, p)),
  ...conflictColumns.map((c) => `conflicting_${columns.get(c)}`),
].filter((code) => !internalCodes.has(code))

function missing(codes: string[], messages: object): string[] {
  return [...new Set(codes)].filter((code) => !(code in messages))
}

describe('catalog import copy', () => {
  it('finds the codes in the backend source', () => {
    expect(fileCodes).toContain('lots_module_disabled')
    expect(warningCodes).toContain('expired_initial_stock')
    expect(rowCodes).toEqual(
      expect.arrayContaining([
        'invalid_expiry',
        'duplicate_lot_in_presentation',
        'conflicting_is_medicine',
        'conflicting_sale_price',
        'conflict',
      ]),
    )
    // Fails if "conflicting_" is built somewhere the patterns above miss.
    expect(rest.match(/"conflicting_" \+/g)).toHaveLength(2)
    expect(columns.size).toBeGreaterThanOrEqual(14)
  })

  it('translates every backend code and column', () => {
    expect(missing(rowCodes, ROW_ERROR_MESSAGES)).toEqual([])
    expect(missing(warningCodes, WARNING_MESSAGES)).toEqual([])
    expect(missing(fileCodes, FILE_ERROR_MESSAGES)).toEqual([])
    expect(missing([...columns.values()], COLUMN_LABELS)).toEqual([])
  })
})
