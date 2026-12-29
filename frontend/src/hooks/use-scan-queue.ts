import { useEffect, useRef } from 'react'

// A USB scanner types far faster than a person.
const MAX_KEY_GAP_MS = 50
const MIN_CODE_LENGTH = 4

/** Puts back what a field held before the scanner typed into it. */
function restoreValue(field: HTMLInputElement, value: string) {
  if (field.value === value) return
  const setter = Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    'value',
  )?.set
  setter?.call(field, value)
  field.dispatchEvent(new Event('input', { bubbles: true }))
}

/**
 * Reads barcode scans even while a field is focused, and handles them one at a
 * time in the order they arrived.
 */
export function useScanQueue({
  enabled,
  onScan,
}: {
  enabled: boolean
  onScan: (code: string) => Promise<void>
}) {
  const onScanRef = useRef(onScan)
  const queue = useRef(Promise.resolve())

  useEffect(() => {
    onScanRef.current = onScan
  }, [onScan])

  useEffect(() => {
    if (!enabled) return
    let code = ''
    let lastKeyAt = 0
    let field: HTMLInputElement | null = null
    let before = ''

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing) {
        return
      }
      const now = performance.now()
      const inBurst = now - lastKeyAt <= MAX_KEY_GAP_MS

      if (event.key === 'Enter') {
        const scanned = inBurst ? code.trim() : ''
        code = ''
        if (scanned.length < MIN_CODE_LENGTH) return
        event.preventDefault()
        event.stopImmediatePropagation()
        if (field) restoreValue(field, before)
        queue.current = queue.current
          .then(() => onScanRef.current(scanned))
          .catch(() => {})
        return
      }
      if (event.key.length !== 1) return

      if (!inBurst || !code) {
        code = ''
        field =
          event.target instanceof HTMLInputElement ? event.target : null
        before = field?.value ?? ''
      }
      code += event.key
      lastKeyAt = now
    }

    window.addEventListener('keydown', handleKeyDown, true)
    return () => window.removeEventListener('keydown', handleKeyDown, true)
  }, [enabled])
}
