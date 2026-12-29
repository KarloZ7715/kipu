import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

export function ListError({
  message,
  onRetry,
}: {
  message: string
  onRetry: () => void
}) {
  return (
    <div
      role="alert"
      className="flex flex-col items-center gap-3 px-6 py-14 text-center"
    >
      <p className="text-sm font-semibold">{message}</p>
      <Button variant="outline" size="lg" onClick={onRetry}>
        Reintentar
      </Button>
    </div>
  )
}

export function ListSkeleton() {
  return (
    <div className="flex flex-col gap-3 p-4" aria-busy="true">
      {[0, 1, 2, 3].map((i) => (
        <Skeleton key={i} className="h-12 w-full rounded-lg" />
      ))}
    </div>
  )
}
