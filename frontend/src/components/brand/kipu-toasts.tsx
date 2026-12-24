import { Toast } from '@base-ui/react/toast'
import { type CSSProperties, type ReactNode, useSyncExternalStore } from 'react'
import type { KipuToastData } from '@/hooks/use-kipu-toast'

const subscribeWindowFocus = (cb: () => void) => {
  window.addEventListener('focus', cb)
  window.addEventListener('blur', cb)
  return () => {
    window.removeEventListener('focus', cb)
    window.removeEventListener('blur', cb)
  }
}

const strokeVars = (dur: number, delay: number) =>
  ({ '--dur': `${dur}ms`, '--delay': `${delay}ms` }) as CSSProperties

export function KipuToastProvider({ children }: { children: ReactNode }) {
  return (
    <Toast.Provider timeout={8000}>
      {children}
      <KipuToasts />
    </Toast.Provider>
  )
}

function KipuToasts() {
  const { toasts } = Toast.useToastManager<KipuToastData>()
  const focused = useSyncExternalStore(
    subscribeWindowFocus,
    () => document.hasFocus(),
    () => true,
  )

  return (
    <Toast.Portal>
      <Toast.Viewport className="toasts" aria-label="Notificaciones">
        {toasts.map((toast) => {
          const data = toast.data
          const hasPrices = Boolean(data?.before && data?.after)
          const variant = data?.variant ?? 'success'
          const timeout = toast.timeout ?? 8000
          return (
            <Toast.Root
              key={toast.id}
              toast={toast}
              className="toast"
              data-variant={variant}
              data-window={focused ? 'active' : 'inactive'}
              style={{ '--toast-ms': `${timeout}ms` } as CSSProperties}
            >
              <Toast.Content className="toast-content">
                <svg
                  aria-hidden="true"
                  className="toast-check"
                  viewBox="0 0 24 24"
                >
                  {variant === 'error' ? (
                    <path
                      className="stroke"
                      pathLength={1}
                      style={strokeVars(200, 80)}
                      d="M6 6 L18 18 M18 6 L6 18"
                    />
                  ) : (
                    <path
                      className="stroke"
                      pathLength={1}
                      style={strokeVars(240, 120)}
                      d="M4 13 C6 15 8 17 9.5 19.5 C12 13 16 7.5 21 4"
                    />
                  )}
                </svg>
                <div className="min-w-0">
                  <Toast.Title
                    className="toast-title"
                    data-has-prices={hasPrices ? 'true' : undefined}
                  />
                  {hasPrices && data?.before && data?.after && (
                    <Toast.Description render={<div />} className="toast-prices">
                      <span className="toast-before">
                        <span className="sr-only">Antes </span>
                        {data.before}
                        <svg
                          aria-hidden="true"
                          viewBox="0 0 60 12"
                          preserveAspectRatio="none"
                        >
                          <path
                            className="stroke"
                            pathLength={1}
                            style={strokeVars(220, 300)}
                            d="M1 7 C18 4 38 8 59 4"
                          />
                        </svg>
                      </span>
                      <span aria-hidden="true">→</span>
                      <strong className="toast-after">
                        <span className="sr-only">Ahora </span>
                        {data.after}
                      </strong>
                    </Toast.Description>
                  )}
                </div>
                {toast.actionProps && <Toast.Action className="toast-action" />}
              </Toast.Content>
              {timeout >= 6000 && (
                <svg
                  aria-hidden="true"
                  className="toast-timer"
                  viewBox="0 0 364 4"
                  preserveAspectRatio="none"
                >
                  <path pathLength={1} d="M2 2 C110 1 250 3 362 2" />
                </svg>
              )}
            </Toast.Root>
          )
        })}
      </Toast.Viewport>
    </Toast.Portal>
  )
}
