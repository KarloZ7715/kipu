import {
  useCreate,
  useDelete,
  useGetIdentity,
  useList,
  useUpdate,
} from '@refinedev/core'
import { PencilIcon, PlusIcon, Trash2Icon } from 'lucide-react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { PeelingTagIllustration } from '@/components/brand/kipu-svgs'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import type { Principal } from '@/providers/auth-provider'
import {
  type Category,
  isConflictError,
  mapCatalogErrorMessage,
} from '@/providers/data-provider'

export function CategoriesPage() {
  const { data: user } = useGetIdentity<Principal>()
  const canEdit = user?.role === 'owner' || user?.role === 'admin'
  const { showSuccess, showError } = useKipuToast()

  const {
    result: categoriesResult,
    query: { isLoading, isError, refetch },
  } = useList<Category>({
    resource: 'categories',
    pagination: { mode: 'off' },
  })
  const categories = categoriesResult.data ?? []

  const { mutateAsync: createCategory, mutation: createMutation } =
    useCreate<Category>()
  const { mutateAsync: updateCategory, mutation: updateMutation } =
    useUpdate<Category>()
  const { mutateAsync: deleteCategory, mutation: deleteMutation } = useDelete()

  const [formOpen, setFormOpen] = useState(false)
  const [editingCategory, setEditingCategory] = useState<Category | null>(null)
  const [nameInput, setNameInput] = useState('')
  const [nameError, setNameError] = useState<string | null>(null)

  const [deletingCategory, setDeletingCategory] = useState<Category | null>(
    null,
  )
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)
  const formSessionRef = useRef(0)

  useEffect(() => {
    document.title = 'Categorías · Catálogo · Kipu'
  }, [])

  const openCreate = () => {
    formSessionRef.current += 1
    setEditingCategory(null)
    setNameInput('')
    setNameError(null)
    setFormOpen(true)
  }

  const openEdit = (category: Category) => {
    formSessionRef.current += 1
    setEditingCategory(category)
    setNameInput(category.name)
    setNameError(null)
    setFormOpen(true)
  }

  const isSaving = createMutation.isPending || updateMutation.isPending

  const handleFormSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (isSaving) return
    const trimmed = nameInput.trim()
    if (!trimmed) {
      setNameError('Ingresa un nombre para la categoría.')
      return
    }

    const sessionId = formSessionRef.current
    setNameError(null)
    try {
      if (editingCategory) {
        await updateCategory({
          resource: 'categories',
          id: editingCategory.id,
          values: { name: trimmed },
        })
        showSuccess(`Categoría actualizada a "${trimmed}"`)
      } else {
        await createCategory({
          resource: 'categories',
          values: { name: trimmed },
        })
        showSuccess(`Categoría "${trimmed}" creada`)
      }
      if (formSessionRef.current === sessionId) {
        setFormOpen(false)
      }
      await refetch()
    } catch (err) {
      const msg = isConflictError(err)
        ? 'Ya existe una categoría con ese nombre.'
        : mapCatalogErrorMessage(
            err,
            'No pudimos guardar la categoría. Intenta de nuevo.',
          )
      if (formSessionRef.current !== sessionId) {
        showError(msg)
        return
      }
      setNameError(msg)
    }
  }

  const handleConfirmDelete = async () => {
    if (!deletingCategory) return
    try {
      await deleteCategory({
        resource: 'categories',
        id: deletingCategory.id,
      })
      showSuccess(`Categoría "${deletingCategory.name}" eliminada`)
      setDeleteDialogOpen(false)
      await refetch()
    } catch {
      showError('No pudimos eliminar la categoría.')
    }
  }

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-4 px-5 py-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-extrabold tracking-tight text-foreground">
            Categorías
          </h1>
          <p className="text-xs text-muted-foreground">
            {categories.length === 1
              ? '1 categoría creada'
              : `${categories.length} categorías creadas`}
          </p>
        </div>

        {canEdit ? (
          <Button
            onClick={openCreate}
            className="active:scale-[0.96] transition-transform"
          >
            <PlusIcon data-icon="inline-start" />
            Nueva categoría
          </Button>
        ) : (
          <Badge variant="outline" className="text-xs">
            Modo consulta
          </Badge>
        )}
      </div>

      <div className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
        {isError ? (
          <div className="flex flex-col items-center gap-3 px-6 py-12 text-center">
            <p className="text-sm font-semibold text-destructive">
              No pudimos cargar las categorías.
            </p>
            <Button variant="outline" size="sm" onClick={() => refetch()}>
              Reintentar
            </Button>
          </div>
        ) : isLoading ? (
          <div className="flex flex-col gap-3 p-4">
            {Array.from({ length: 4 }).map((_, idx) => (
              <Skeleton key={idx} className="h-11 w-full rounded-lg" />
            ))}
          </div>
        ) : categories.length === 0 ? (
          <div className="flex flex-col items-center gap-3 px-6 py-14 text-center">
            <h2 className="font-hand text-3xl font-bold text-monte">
              Aún no hay categorías
            </h2>
            <p className="max-w-sm text-sm text-muted-foreground">
              Crea grupos como Bebidas, Abarrotes o Ferretería para encontrar
              tus productos más rápido.
            </p>
            {canEdit && (
              <Button onClick={openCreate}>
                <PlusIcon data-icon="inline-start" />
                Crear primera categoría
              </Button>
            )}
          </div>
        ) : (
          <div
            tabIndex={0}
            role="region"
            aria-label="Tabla de categorías"
            className="overflow-x-auto"
          >
            <table className="w-full border-separate border-spacing-0 text-sm">
              <caption className="sr-only">
                Categorías del catálogo y cantidad de productos asignados
              </caption>
              <thead>
                <tr className="bg-background/60 text-left text-xs font-semibold text-muted-foreground">
                  <th
                    scope="col"
                    className="border-b border-border px-4 py-2.5"
                  >
                    Nombre
                  </th>
                  <th
                    scope="col"
                    className="border-b border-border px-4 py-2.5 text-right"
                  >
                    Productos
                  </th>
                  {canEdit && (
                    <th
                      scope="col"
                      className="w-28 border-b border-border px-4 py-2.5 text-right"
                    >
                      Acciones
                    </th>
                  )}
                </tr>
              </thead>
              <tbody>
                {categories.map((category) => (
                  <tr
                    key={category.id}
                    className="transition-colors hover:bg-background/70"
                  >
                    <td className="border-b border-border/60 px-4 py-3 font-semibold text-foreground">
                      {category.name}
                    </td>
                    <td className="border-b border-border/60 px-4 py-3 text-right tabular-nums text-muted-foreground">
                      {category.product_count}
                    </td>
                    {canEdit && (
                      <td className="border-b border-border/60 px-4 py-3 text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            aria-label={`Editar categoría ${category.name}`}
                            onClick={() => openEdit(category)}
                          >
                            <PencilIcon />
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            aria-label={`Eliminar categoría ${category.name}`}
                            className="text-destructive hover:bg-destructive-tint hover:text-destructive"
                            onClick={() => {
                              setDeletingCategory(category)
                              setDeleteDialogOpen(true)
                            }}
                          >
                            <Trash2Icon />
                          </Button>
                        </div>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Create / Edit Category Dialog */}
      <Dialog
        open={formOpen}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) formSessionRef.current += 1
          setFormOpen(nextOpen)
        }}
      >
        <DialogContent className="sm:max-w-md">
          <form onSubmit={handleFormSubmit} className="flex flex-col gap-4">
            <DialogHeader>
              <DialogTitle>
                {editingCategory ? 'Editar categoría' : 'Nueva categoría'}
              </DialogTitle>
              <DialogDescription>
                {editingCategory
                  ? 'Cambia el nombre visible de esta categoría.'
                  : 'Agrupa productos similares para filtrarlos más rápido.'}
              </DialogDescription>
            </DialogHeader>

            <FieldGroup>
              <Field data-invalid={Boolean(nameError) || undefined}>
                <FieldLabel htmlFor="category-name-input">
                  Nombre de la categoría
                </FieldLabel>
                <Input
                  id="category-name-input"
                  value={nameInput}
                  onChange={(e) => {
                    setNameInput(e.target.value)
                    if (nameError) setNameError(null)
                  }}
                  aria-invalid={Boolean(nameError)}
                  placeholder="Ej. Bebidas, Aseo, Lácteos"
                  autoComplete="off"
                  autoFocus
                  required
                />
                {nameError && <FieldError>{nameError}</FieldError>}
              </Field>
            </FieldGroup>

            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => setFormOpen(false)}
                disabled={isSaving}
              >
                Cancelar
              </Button>
              <Button type="submit" disabled={isSaving}>
                {isSaving && <Spinner data-icon="inline-start" />}
                {editingCategory ? 'Guardar cambios' : 'Crear categoría'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Delete Category Confirmation with PeelingTagIllustration */}
      <AlertDialog
        open={deleteDialogOpen}
        onOpenChange={setDeleteDialogOpen}
      >
        <AlertDialogContent className="sm:max-w-md">
          <AlertDialogHeader>
            <AlertDialogTitle>
              ¿Eliminar "{deletingCategory?.name}"?
            </AlertDialogTitle>
            <AlertDialogDescription>
              Esta acción quita la etiqueta de categoría del catálogo.
            </AlertDialogDescription>
          </AlertDialogHeader>

          <div className="flex items-center gap-3.5 rounded-lg border border-border bg-background p-3.5">
            <PeelingTagIllustration className="shrink-0" />
            <p className="text-xs leading-relaxed text-foreground">
              {deletingCategory && deletingCategory.product_count > 0 ? (
                <>
                  Tus{' '}
                  <strong className="font-bold tabular-nums">
                    {deletingCategory.product_count === 1
                      ? '1 producto seguirá'
                      : `${deletingCategory.product_count} productos seguirán`}
                  </strong>{' '}
                  intactos en el catálogo; solo quedarán{' '}
                  <strong>sin categoría</strong>.
                </>
              ) : (
                'Ningún producto está asignado a esta categoría.'
              )}
            </p>
          </div>

          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleteMutation.isPending}>
              Cancelar
            </AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={deleteMutation.isPending}
              onClick={(e) => {
                e.preventDefault()
                void handleConfirmDelete()
              }}
            >
              {deleteMutation.isPending && <Spinner data-icon="inline-start" />}
              Eliminar categoría
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
