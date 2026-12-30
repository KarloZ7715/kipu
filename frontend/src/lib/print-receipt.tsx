import { createRoot, type Root } from 'react-dom/client'
import { Receipt, type ReceiptProps } from '@/components/sales/receipt'

const PAPER_KEY = 'kipu.receipt-paper'
const MM_PER_PX = 25.4 / 96

/** Millimeters of paper, and of those, the ones a thermal head can print. */
export const PAPERS = { 58: { printable: 48 }, 80: { printable: 72 } } as const
export type PaperWidth = keyof typeof PAPERS

/**
 * Styles of the receipt's own document, which does not load the app's. Thermal
 * paper has no grays, so everything is black.
 */
export function receiptCss(paper: PaperWidth): string {
  const margin = (paper - PAPERS[paper].printable) / 2
  return `
* { box-sizing: border-box; margin: 0; padding: 0; }
html, body { background: #fff; color: #000; }
body {
  width: ${paper}mm; padding: 2mm ${margin}mm 4mm;
  font: ${paper === 58 ? '8.5pt' : '9.5pt'}/1.3 Arial, Helvetica, sans-serif;
  overflow-wrap: anywhere; font-variant-numeric: tabular-nums;
}
header, footer { text-align: center; }
footer { margin-top: 1.5mm; }
section { border-top: 1px dashed #000; margin-top: 1.5mm; padding-top: 1.5mm; }
h1 { font-size: 1.15em; }
/* An amount that does not fit beside its label drops to the next line, whole. */
.row { display: flex; flex-wrap: wrap; column-gap: 2mm; break-inside: avoid; }
.row > :first-child { flex: 1 1 0; overflow-wrap: break-word; }
.row > :last-child { flex: none; margin-left: auto; white-space: nowrap; }
.item { break-inside: avoid; }
.item + .item { margin-top: 1mm; }
.total { font-size: 1.3em; font-weight: bold; }
.copy { border: 1px solid #000; font-weight: bold; margin-bottom: 1.5mm; }
/* Borders, not a fill: browsers leave backgrounds out of print. */
.status { border: 3px double #000; font-size: 1.5em; font-weight: bold; margin-bottom: 1.5mm; padding: 1mm; }
.fiscal { text-align: center; break-inside: avoid; }
.fiscal img { display: block; width: 30mm; height: 30mm; margin: 1.5mm auto 0; }
`
}

/** The choice of this page, when the browser blocks the storage. */
let unsaved: PaperWidth | null = null

/** The paper of this device's printer; 80 mm until someone chooses. */
export function getPaperWidth(): PaperWidth {
  try {
    return localStorage.getItem(PAPER_KEY) === '58' ? 58 : 80
  } catch {
    return unsaved ?? 80
  }
}

export function savePaperWidth(paper: PaperWidth) {
  try {
    localStorage.setItem(PAPER_KEY, String(paper))
  } catch {
    unsaved = paper
  }
}

/**
 * The page has the exact length of the receipt, because `size` does not accept
 * an automatic height. It is never wider than long: the browser would take it
 * as landscape and turn the receipt around.
 */
export function pageRule(paper: PaperWidth, contentPx: number): string {
  // Two more millimeters, so rounding never starts a second page.
  const height = Math.max(Math.ceil(contentPx * MM_PER_PX) + 2, paper + 1)
  return `@page { size: ${paper}mm ${height}mm; margin: 0; }`
}

/** The React root that drew each frame. */
const roots = new WeakMap<HTMLIFrameElement, Root>()

/** Unmounts what was drawn in `frame`. */
export function discardReceipt(frame: HTMLIFrameElement) {
  const root = roots.get(frame)
  if (!root) return
  roots.delete(frame)
  // Later, because React cannot unmount a root while it is rendering another.
  setTimeout(() => root.unmount())
}

/**
 * Draws the receipt in `frame`, for the preview and for printing alike. It is a
 * document of its own, so the app's styles never reach the paper. Resolves to
 * its height in pixels.
 */
export async function drawReceipt(
  frame: HTMLIFrameElement,
  paper: PaperWidth,
  props: ReceiptProps,
): Promise<number> {
  const doc = frame.contentDocument
  if (!doc) throw new Error('The receipt frame has no document')
  discardReceipt(frame)
  doc.open()
  doc.write('<!doctype html><html lang="es"><head></head><body></body></html>')
  doc.close()
  doc.title = `Venta ${props.sale.sale_number}`
  const style = doc.head.appendChild(doc.createElement('style'))
  style.textContent = receiptCss(paper)

  // Drawing again replaces the body, so keep the one of this call.
  const { body } = doc
  const root = createRoot(body)
  roots.set(frame, root)
  await new Promise<void>((resolve) => {
    root.render(
      <main ref={() => resolve()}>
        <Receipt {...props} />
      </main>,
    )
  })
  const height = body.getBoundingClientRect().height
  style.textContent += pageRule(paper, height)
  return height
}

function removeFrame(frame: HTMLIFrameElement) {
  discardReceipt(frame)
  frame.remove()
}

/** The last one sent to print, in case the browser never says it finished. */
let printed: HTMLIFrameElement | null = null

/**
 * Prints the receipt of a stored sale. Every screen prints through here, so
 * another way of printing, such as ESC/POS, only changes this function. It
 * rejects when printing cannot start; a browser never tells whether the paper
 * came out, which is why any sale can be reprinted.
 */
export async function printReceipt(props: ReceiptProps): Promise<void> {
  if (printed) removeFrame(printed)
  printed = null
  const frame = document.createElement('iframe')
  frame.title = 'Tiquete para imprimir'
  frame.ariaHidden = 'true'
  frame.tabIndex = -1
  // A hidden frame prints blank, so it is only moved off the screen.
  frame.style.cssText =
    'position:fixed;left:-9999px;top:0;width:80mm;height:80mm;border:0'
  document.body.append(frame)
  try {
    await drawReceipt(frame, getPaperWidth(), props)
    await Promise.all(
      Array.from(frame.contentDocument!.images, (img) => img.decode()),
    )
    const view = frame.contentWindow!
    view.addEventListener('afterprint', () =>
      setTimeout(() => removeFrame(frame)),
    )
    view.focus()
    view.print()
    printed = frame
  } catch (err) {
    removeFrame(frame)
    throw err
  }
}
