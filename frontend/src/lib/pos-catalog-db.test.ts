import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  buildCatalogIndex,
  type CatalogItem,
  type CatalogResponse,
  loadSnapshot,
  syncCatalog,
  wipeSnapshots,
} from '@/lib/pos-catalog-db'

const item = (
  id: string,
  name: string,
  barcode: string | null = null,
  presentation = 'Unidad',
): CatalogItem => ({
  presentation_id: id,
  product_id: `p-${name}`,
  product_name: name,
  presentation_name: presentation,
  barcode,
  base_unit: 'unit',
  conversion_factor: '1.000',
  sale_price_cents: 100_000,
  price_includes_tax: true,
  tax_type: 'excluido',
  tax_rate: '0.00',
  is_medicine: false,
  requires_lot: false,
  presentation_is_active: true,
  product_is_active: true,
  sellable: true,
})

// Node has no IndexedDB, so these run on the in-memory fallback.
beforeEach(() => wipeSnapshots())

describe('catalog index', () => {
  const index = buildCatalogIndex([
    item('1', 'Café molido', '7701234567890', 'Libra'),
    item('2', 'Queso costeño', '2000123004567'),
    item('3', 'Acetaminofén', null, 'Caja x100'),
  ])

  it('looks up the whole barcode, including 20 prefixes', () => {
    expect(index.byBarcode.get('2000123004567')?.presentation_id).toBe('2')
    expect(index.byBarcode.get('2000123000000')).toBeUndefined()
    expect(index.byBarcode.get('00123')).toBeUndefined()
  })

  it('searches without accents, across product and presentation', () => {
    const ids = (q: string) => index.search(q).map((i) => i.presentation_id)
    expect(ids('cafe')).toEqual(['1'])
    expect(ids('CAFÉ libra')).toEqual(['1'])
    expect(ids('costeno')).toEqual(['2'])
    expect(ids('acetaminofen caja')).toEqual(['3'])
    expect(ids('  ')).toEqual([])
  })
})

describe('syncCatalog', () => {
  const fresh: CatalogResponse = {
    status: 200,
    etag: 'W/"a"',
    generatedAt: '2026-12-29T13:02:00Z',
    taxRegime: 'responsable_iva',
    items: [item('1', 'Café')],
  }

  it('saves a 200 and keeps it on 304, sending its ETag', async () => {
    const fetcher = vi.fn(async (): Promise<CatalogResponse> => fresh)
    const first = await syncCatalog('t1', null, fetcher)
    expect(fetcher).toHaveBeenLastCalledWith(null)
    expect(await loadSnapshot('t1')).toEqual(first)

    fetcher.mockResolvedValueOnce({ status: 304 })
    expect(await syncCatalog('t1', first, fetcher)).toBe(first)
    expect(fetcher).toHaveBeenLastCalledWith('W/"a"')
  })

  it('wipes other businesses, and drops a download that a wipe overtook', async () => {
    await syncCatalog('t1', null, async () => fresh)
    await syncCatalog('t2', null, async () => fresh)
    await wipeSnapshots('t2')
    expect(await loadSnapshot('t1')).toBeNull()
    expect(await loadSnapshot('t2')).not.toBeNull()

    await syncCatalog('t1', null, async () => {
      await wipeSnapshots()
      return fresh
    })
    expect(await loadSnapshot('t1')).toBeNull()
  })
})
