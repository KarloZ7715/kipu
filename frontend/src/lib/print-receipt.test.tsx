import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { drawReceipt, printReceipt, receiptCss } from '@/lib/print-receipt'
import type { Sale } from '@/lib/receipt'

const unmounts: ReturnType<typeof vi.fn>[] = []

vi.mock('react-dom/client', () => ({
  createRoot: () => {
    const unmount = vi.fn()
    unmounts.push(unmount)
    return {
      // Commits at once: the ref of <main> is what ends the drawing.
      render: (main: { props: { ref: () => void } }) => main.props.ref(),
      unmount,
    }
  },
}))

/** Only what drawing and printing touch; there is no DOM in these tests. */
function fakeFrame() {
  let afterPrint = () => {}
  return {
    style: {},
    remove: vi.fn(),
    finishPrinting: () => afterPrint(),
    contentDocument: {
      open: vi.fn(),
      write: vi.fn(),
      close: vi.fn(),
      createElement: () => ({ textContent: '' }),
      head: { appendChild: <T,>(node: T) => node },
      body: { getBoundingClientRect: () => ({ height: 400 }) },
      images: [],
    },
    contentWindow: {
      addEventListener: (_: string, listener: () => void) => {
        afterPrint = listener
      },
      focus: vi.fn(),
      print: vi.fn(),
    },
  }
}

const props = { sale: { sale_number: 1 } as Sale, copy: true }

beforeEach(() => {
  unmounts.length = 0
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('receipt roots', () => {
  it('unmounts the one of the drawing it replaces', async () => {
    const frame = fakeFrame() as unknown as HTMLIFrameElement
    await drawReceipt(frame, 80, props)
    await drawReceipt(frame, 58, props)
    vi.runAllTimers()
    expect(unmounts[0]).toHaveBeenCalledOnce()
    expect(unmounts[1]).not.toHaveBeenCalled()
  })

  it('unmounts after printing, or before the next one if it never says', async () => {
    const frames = [fakeFrame(), fakeFrame()]
    let created = 0
    vi.stubGlobal('document', {
      createElement: () => frames[created++],
      body: { append: vi.fn() },
    })

    await printReceipt(props)
    await printReceipt(props)
    vi.runAllTimers()
    expect(frames[0].remove).toHaveBeenCalled()
    expect(unmounts[0]).toHaveBeenCalledOnce()

    frames[1].finishPrinting()
    vi.runAllTimers()
    expect(frames[1].remove).toHaveBeenCalled()
    expect(unmounts[1]).toHaveBeenCalledOnce()
  })
})

describe('narrow paper', () => {
  it('moves a large amount to its own line instead of splitting it', () => {
    const css = receiptCss(58)
    expect(css).toContain('flex-wrap: wrap')
    expect(css).toContain('margin-left: auto; white-space: nowrap')
    expect(css).toContain('font-variant-numeric: tabular-nums')
  })
})
