import { useCallback, useRef, useState } from 'react'

/**
 * Measures an element's clientWidth via a callback ref + ResizeObserver so
 * conditionally mounted tables (e.g. after loading skeletons) always measure
 * immediately upon mounting.
 */
export function useElementWidth<T extends HTMLElement>() {
  const [width, setWidth] = useState(0)
  const observerRef = useRef<ResizeObserver | null>(null)

  const ref = useCallback((node: T | null) => {
    if (observerRef.current) {
      observerRef.current.disconnect()
      observerRef.current = null
    }
    if (!node) return

    setWidth(node.clientWidth)
    const observer = new ResizeObserver(() => setWidth(node.clientWidth))
    observer.observe(node)
    observerRef.current = observer
  }, [])

  return [ref, width] as const
}
