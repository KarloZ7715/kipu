// Spanish copy for every column and code of the catalog import API.
// catalog-import-messages.test.ts fails when the backend emits one without it.

export const COLUMN_LABELS: Record<string, string> = {
  name: 'Nombre',
  category: 'Categoría',
  base_unit: 'Unidad base',
  presentation: 'Presentación',
  conversion_factor: 'Factor',
  barcode: 'Código de barras',
  sale_price: 'Precio venta',
  tax: 'IVA',
  initial_cost: 'Costo inicial',
  initial_stock: 'Stock inicial',
  lot_code: 'Lote',
  expires_on: 'Vencimiento',
  requires_lot: 'Exige lote',
  is_medicine: 'Medicamento',
}

/** `related` is " (ver fila N)", or empty when no other row is involved. */
export const ROW_ERROR_MESSAGES: Record<string, (related: string) => string> = {
  required: () => 'Campo obligatorio vacío.',
  too_long: () => 'Supera 120 caracteres.',
  cell_too_long: () => 'La celda supera el límite de 32.767 caracteres.',
  invalid_text: () => 'Contiene caracteres inválidos.',
  date_not_allowed: () => 'Celda con formato de fecha; cámbiala a número o texto.',
  excel_error_cell: () => 'Celda con error de Excel (#N/A, #REF!, etc.).',
  empty_formula_cell: () =>
    'Fórmula sin valor calculado; guarda el archivo en Excel o pega valores.',
  invalid_base_unit: () => 'Usa unit, kg, g, l, ml o m.',
  factor_required: () => 'Falta el Factor para esta Presentación.',
  presentation_required: () => 'Falta el nombre de la Presentación.',
  invalid_factor: () => 'Factor inválido.',
  non_positive_factor: () => 'El factor debe ser mayor que cero.',
  ambiguous_thousands_separator: () =>
    'Formato ambiguo (ej. 1.000). Usa coma para decimales sin puntos de miles.',
  too_many_decimals: () =>
    'Demasiados decimales (máx. 2 en precio, 3 en cantidades convertidas).',
  quantity_out_of_range: () => 'Cantidad fuera de rango.',
  barcode_precision_lost: () =>
    'Notación científica o más de 15 dígitos numéricos; guárdalo como texto.',
  barcode_too_long: () => 'Supera 64 caracteres.',
  invalid_barcode: () => 'Solo caracteres ASCII imprimibles.',
  duplicate_barcode_in_file: (related) => `Código repetido en el archivo${related}.`,
  barcode_already_exists: () => 'Ya existe en tu catálogo.',
  invalid_price: () => 'Precio inválido.',
  negative_price: () => 'No puede ser negativo.',
  price_out_of_range: () => 'Supera $ 999.999.999,99.',
  ambiguous_zero_tax: () => 'Escribe Excluido o Exento en lugar de 0.',
  invalid_tax: () => 'Usa Excluido, Exento, 5%, 19% o INC 8%.',
  invalid_cost: () => 'Costo inválido.',
  negative_cost: () => 'No puede ser negativo.',
  cost_out_of_range: () => 'Costo fuera de rango.',
  cost_required_for_stock: () => 'Obligatorio cuando hay stock inicial.',
  invalid_stock: () => 'Stock inválido.',
  negative_stock: () => 'No puede ser negativo.',
  invalid_lot_code: () => 'Lote inválido; usa máximo 60 caracteres de texto.',
  lot_code_precision_lost: () =>
    'Excel guardó el lote como número y perdió dígitos; escríbelo como texto.',
  lot_not_allowed: (related) =>
    `El producto dice que no exige lote; borra el lote y el vencimiento o cambia "Exige lote"${related}.`,
  medicine_requires_lot: (related) =>
    `Un medicamento siempre exige lote${related}.`,
  duplicate_lot_in_presentation: (related) =>
    `Lote repetido en la misma presentación${related}.`,
  invalid_expiry: () => 'Vencimiento inválido; usa DD/MM/AAAA o AAAA-MM-DD.',
  expiry_day_required: () =>
    'Al vencimiento le falta el día; si el empaque no lo trae, usa el último día del mes.',
  expiry_year_required: () => 'Al vencimiento le falta el año.',
  expiry_out_of_range: () => 'El año del vencimiento está fuera de rango.',
  conflicting_expiry: (related) =>
    `El mismo lote tiene otra fecha de vencimiento${related}.`,
  product_already_exists: () => 'Ya existe un producto con este nombre.',
  conflicting_base_unit: (related) =>
    `Unidad base distinta a otra fila del mismo producto${related}.`,
  conflicting_category: (related) =>
    `Categoría distinta a otra fila del mismo producto${related}.`,
  conflicting_requires_lot: (related) =>
    `"Exige lote" distinto a otra fila del mismo producto${related}.`,
  conflicting_is_medicine: (related) =>
    `"Medicamento" distinto a otra fila del mismo producto${related}.`,
  conflicting_conversion_factor: (related) =>
    `Factor distinto a otra fila de la misma presentación${related}.`,
  conflicting_sale_price: (related) =>
    `Precio de venta distinto a otra fila de la misma presentación${related}.`,
  conflicting_tax: (related) =>
    `IVA distinto a otra fila de la misma presentación${related}.`,
  conflicting_barcode: (related) =>
    `Código de barras distinto a otra fila de la misma presentación${related}.`,
  duplicate_presentation_in_product: (related) =>
    `Presentación repetida en el mismo producto${related}.`,
  too_many_presentations: () => 'Máximo 50 presentaciones por producto.',
  category_already_exists: () => 'Categoría creada por otra operación.',
  category_not_found: () => 'La categoría fue eliminada mientras importabas.',
  conflict: () => 'El catálogo cambió mientras importabas. Vuelve a validar el archivo.',
}

export const WARNING_MESSAGES: Record<string, string> = {
  zero_cost_with_stock: 'Stock inicial con costo en $ 0.',
  expired_initial_stock:
    'El lote ya está vencido: se cargará al inventario, pero no se podrá vender.',
  cost_ignored_for_lot_product:
    'El costo se ignora porque esta fila no tiene stock inicial y el producto exige lote.',
}

export const FILE_ERROR_MESSAGES: Record<string, string> = {
  empty_file: 'El archivo está vacío.',
  no_data_rows: 'El archivo solo contiene encabezados.',
  file_too_large: 'El archivo supera el límite de 5 MB.',
  too_many_rows: 'Supera el máximo de 5.000 filas.',
  unsupported_xls_or_encrypted:
    'Los archivos .xls antiguos o con contraseña no son compatibles. Guárdalo como .xlsx o .csv.',
  invalid_xlsx: 'No pudimos leer el archivo .xlsx.',
  invalid_csv:
    'No pudimos leer el archivo CSV. Revisa las comillas y los separadores.',
  invalid_encoding:
    'No pudimos leer el texto del CSV. Guárdalo como "CSV UTF-8".',
  missing_headers: 'Faltan columnas obligatorias en el encabezado.',
  lots_module_disabled:
    'Tu negocio no tiene activado el control de lotes. Borra las columnas de lote, vencimiento, "Exige lote" y "Medicamento", o pide que lo activen.',
  no_location:
    'Tu negocio no tiene una sede configurada para registrar stock inicial.',
  multiple_locations:
    'Tu negocio tiene varias sedes; esta importación requiere una única sede por defecto.',
}

export function getColumnLabel(col: string): string {
  return COLUMN_LABELS[col] ?? col
}

export function formatRowErrorMessage(err: {
  code: string
  related_row?: number
}): string {
  const related = err.related_row ? ` (ver fila ${err.related_row})` : ''
  return (
    ROW_ERROR_MESSAGES[err.code]?.(related) ?? `Valor inválido (${err.code}).`
  )
}

export function formatWarningMessage(warn: { code: string }): string {
  return WARNING_MESSAGES[warn.code] ?? `Revisa este valor (${warn.code}).`
}
