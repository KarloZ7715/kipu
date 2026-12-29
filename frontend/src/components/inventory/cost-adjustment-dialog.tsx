import { CostAdjustmentForm } from '@/components/inventory/cost-adjustment-form'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

export function CostAdjustmentDialog({
  open,
  onOpenChange,
  productId,
  productName,
  preferredLocationId,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  productId: string
  productName: string
  preferredLocationId?: string
}) {
  const close = () => onOpenChange(false)

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden overscroll-contain p-0 sm:max-w-lg">
        <DialogHeader className="gap-1.5 px-5 pt-5 pr-12">
          <DialogTitle className="text-[17px] leading-6 font-extrabold tracking-tight">
            Corregir costo promedio
          </DialogTitle>
          <DialogDescription className="text-pretty">
            {productName}. Las ventas ya registradas no cambian.
          </DialogDescription>
        </DialogHeader>
        <CostAdjustmentForm
          productId={productId}
          preferredLocationId={preferredLocationId}
          doneLabel="Ver kárdex"
          footerClassName="bg-muted/50"
          onCancel={close}
          onSaved={close}
        />
      </DialogContent>
    </Dialog>
  )
}
