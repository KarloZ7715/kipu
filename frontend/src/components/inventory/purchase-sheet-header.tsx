import { ChevronLeftIcon } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'
import { SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'

/** Fixed header of a sheet view. A view reached by switching takes the focus. */
export function PurchaseSheetHeader({
  title,
  description,
  back,
  focusTitle,
  focusKey,
}: {
  title: ReactNode
  description: ReactNode
  back?: { label: string; onClick: () => void }
  focusTitle: boolean
  focusKey?: string
}) {
  const titleRef = useRef<HTMLHeadingElement | null>(null)

  useEffect(() => {
    if (focusTitle) titleRef.current?.focus()
  }, [focusTitle, focusKey])

  return (
    <SheetHeader className="shrink-0 gap-1 border-b border-border bg-card px-5 py-4 pr-12">
      {back && (
        <button
          type="button"
          onClick={back.onClick}
          className="-mt-2 -ml-1 inline-flex min-h-10 items-center gap-1 self-start rounded px-1 text-[13px] font-semibold text-monte hover:underline hover:underline-offset-[3px]"
        >
          <ChevronLeftIcon className="size-3.5" aria-hidden="true" />
          {back.label}
        </button>
      )}
      <SheetTitle
        ref={titleRef}
        tabIndex={-1}
        className="text-[19px] leading-6 font-extrabold tracking-tight text-balance outline-none"
      >
        {title}
      </SheetTitle>
      <SheetDescription className="text-pretty">{description}</SheetDescription>
    </SheetHeader>
  )
}
