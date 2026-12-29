import { describe, expect, it } from 'vitest'
import { describeDiscrepancy, formatDateTime } from '@/lib/cash'
import { isRepeatedMovement, stillUnconfirmed } from '@/providers/cash-provider'

describe('describeDiscrepancy', () => {
  it('names each result without a sign', () => {
    expect(describeDiscrepancy(0)).toEqual({ tone: 'even', label: 'Cuadra' })
    expect(describeDiscrepancy(-1_230_000)).toEqual({
      tone: 'short',
      label: 'Faltan $ 12.300',
    })
    expect(describeDiscrepancy(50)).toEqual({
      tone: 'over',
      label: 'Sobran $ 0,50',
    })
  })
})

describe('isRepeatedMovement', () => {
  it('tells a movement already recorded from any other conflict', () => {
    const conflict = (location: string) => ({
      statusCode: 409,
      problemErrors: [{ location, message: 'x' }],
    })
    expect(isRepeatedMovement(conflict('body.id'))).toBe(true)
    expect(isRepeatedMovement(conflict('body.reason'))).toBe(false)
    // A closed session.
    expect(isRepeatedMovement({ statusCode: 409 })).toBe(false)
    expect(isRepeatedMovement(new TypeError('Failed to fetch'))).toBe(false)
  })
})

describe('stillUnconfirmed', () => {
  const lost = new TypeError('Failed to fetch')
  const status = (statusCode: number) => ({ statusCode })

  it('keeps the doubt when only the PIN was rejected on a retry', () => {
    expect(stillUnconfirmed(lost, false)).toBe(true)
    expect(stillUnconfirmed(status(500), false)).toBe(true)
    for (const code of [401, 403, 429]) {
      expect(stillUnconfirmed(status(code), true)).toBe(true)
      expect(stillUnconfirmed(status(code), false)).toBe(false)
    }
  })

  it('ends the doubt when the API looked for the movement', () => {
    for (const code of [404, 409, 422]) {
      expect(stillUnconfirmed(status(code), true)).toBe(false)
    }
  })
})

describe('formatDateTime', () => {
  it('adds the year only when it is another one', () => {
    const year = new Date().getFullYear()
    expect(formatDateTime(`${year}-06-15T12:00:00Z`)).not.toContain(`${year}`)
    expect(formatDateTime('2020-06-15T12:00:00Z')).toContain('2020')
  })

  it('uses the date in Colombia', () => {
    // 3 a. m. UTC is still the previous day in Colombia.
    expect(formatDateTime('2026-12-30T03:05:00Z')).toMatch(/^29 .*10:05/)
  })
})
