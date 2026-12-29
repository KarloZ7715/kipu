import { Button } from '@/components/ui/button'

export function Pager({
  page,
  total,
  pageSize,
  onPageChange,
}: {
  page: number
  total: number
  pageSize: number
  onPageChange: (page: number) => void
}) {
  const pages = Math.ceil(total / pageSize)
  if (pages <= 1 && page === 1) return null
  return (
    <nav
      aria-label="Paginación"
      className="flex items-center justify-between gap-3 border-t border-border px-4 py-2.5 text-xs text-muted-foreground tabular-nums"
    >
      <span>
        Página {page} de {Math.max(1, pages)}
      </span>
      <span className="flex gap-2">
        <Button
          variant="outline"
          size="lg"
          disabled={page <= 1}
          onClick={() => onPageChange(page - 1)}
        >
          Anterior
        </Button>
        <Button
          variant="outline"
          size="lg"
          disabled={page >= pages}
          onClick={() => onPageChange(page + 1)}
        >
          Siguiente
        </Button>
      </span>
    </nav>
  )
}
