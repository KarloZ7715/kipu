import { Toast } from '@base-ui/react/toast'

export type KipuToastData = {
  variant?: 'success' | 'error'
  before?: string
  after?: string
}

export function useKipuToast() {
  const manager = Toast.useToastManager<KipuToastData>()

  return {
    showPriceUpdated: (params: {
      title: string
      before: string
      after: string
      onUndo?: () => void | Promise<void>
    }) => {
      const id = manager.add({
        title: params.title,
        timeout: 8000,
        data: {
          variant: 'success',
          before: params.before,
          after: params.after,
        },
        actionProps: params.onUndo && {
          children: 'Deshacer',
          onClick: async () => {
            manager.close(id)
            await params.onUndo?.()
          },
        },
      })
      return id
    },
    showSuccess: (
      title: string,
      action?: { label: string; onClick: () => void },
    ) => {
      const id = manager.add({
        title,
        timeout: action ? 8000 : 4500,
        data: { variant: 'success' },
        ...(action
          ? {
              actionProps: {
                children: action.label,
                onClick: () => {
                  manager.close(id)
                  action.onClick()
                },
              },
            }
          : {}),
      })
      return id
    },
    showError: (title: string) => {
      return manager.add({
        title,
        timeout: 6000,
        data: { variant: 'error' },
      })
    },
  }
}
