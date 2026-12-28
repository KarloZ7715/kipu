import { useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { UserAccess } from '@/providers/users-provider'

const expiry = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'America/Bogota',
  weekday: 'long',
  day: 'numeric',
  month: 'long',
  hour: 'numeric',
  minute: '2-digit',
})

/** Shows a one-time link. It cannot be shown again after closing. */
export function AccessLinkDialog({
  name,
  access,
  onClose,
}: {
  name: string
  access: UserAccess
  onClose: () => void
}) {
  const [copied, setCopied] = useState(false)
  // The token goes in the fragment, which browsers never send to a server.
  const link = `${window.location.origin}/crear-clave#${access.token}`

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link)
      setCopied(true)
    } catch {
      // Without clipboard permission, leave the link selected to copy it.
      const input = document.getElementById('access-link') as HTMLInputElement
      input.focus()
      input.select()
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Enlace para {name}</DialogTitle>
          <DialogDescription>
            Envíaselo para que cree su contraseña. Vence el{' '}
            {expiry.format(new Date(access.expires_at))} y sirve una sola vez.
          </DialogDescription>
        </DialogHeader>
        <div className="flex gap-2">
          <Input
            id="access-link"
            aria-label="Enlace"
            readOnly
            value={link}
            onFocus={(e) => e.target.select()}
          />
          <Button type="button" onClick={() => void copy()}>
            {copied ? 'Copiado' : 'Copiar'}
          </Button>
        </div>
        <p role="status" className="text-sm text-muted-foreground">
          {copied
            ? 'Enlace copiado.'
            : 'Cópialo ahora. Si lo pierdes, tendrás que crear uno nuevo.'}
        </p>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cerrar
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
