import { useEffect, useRef } from 'react'

/**
 * Listens for rapid HID USB barcode scanner bursts (< 65ms between chars ending
 * in Enter) when focus is not inside a text input/textarea/select.
 */
export function useBarcodeScanner({
  enabled,
  onScan,
}: {
  enabled: boolean
  onScan: (barcode: string) => void
}) {
  const onScanRef = useRef(onScan)

  useEffect(() => {
    onScanRef.current = onScan
  }, [onScan])

  useEffect(() => {
    if (!enabled) return

    let buffer = ''
    let lastKeyTime = 0

    const isEditableElement = (target: EventTarget | null) => {
      if (!(target instanceof HTMLElement)) return false
      const tag = target.tagName
      return (
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        target.isContentEditable
      )
    }

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing) {
        return
      }
      if (isEditableElement(event.target)) {
        buffer = ''
        return
      }

      const now = performance.now()
      if (now - lastKeyTime > 80) {
        buffer = ''
      }
      lastKeyTime = now

      if (event.key === 'Enter') {
        if (buffer.length >= 4) {
          event.preventDefault()
          const scanned = buffer.trim()
          buffer = ''
          if (scanned) onScanRef.current(scanned)
        } else {
          buffer = ''
        }
        return
      }

      if (event.key.length === 1) {
        buffer += event.key
      }
    }

    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [enabled])
}
