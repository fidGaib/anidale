import { MutableRefObject, ReactNode, Suspense, lazy, useEffect, useState } from 'react'

import { useStoriesStore } from './module'

/**
 * Редактор истории весит больше самой кнопки, а нужен только после нажатия
 * «История». Поэтому грузим его отдельным чанком по требованию.
 */
const StoryEditor = lazy(() =>
  import('./editor/editor').then((module) => ({ default: module.StoryEditor })),
)

interface Props {
  /** Рисует кнопку-вызов: open открывает редактор, uploading — идёт загрузка. */
  children?: (open: () => void, uploading: boolean) => ReactNode
  /** Опубликовать историю от имени сообщества (нужны права администратора или редактора). */
  communityId?: number
  /** Сюда кладётся функция открытия редактора: так историю можно начать из чужого меню без своей кнопки. */
  openRef?: MutableRefObject<(() => void) | null>
}

/**
 * Добавление истории: окно-редактор (фото или фон, текст, стикеры, рисунок, фильтры) и публикация.
 * Кнопку, которая запускает редактор, рисует вызывающий компонент (в ленте это «+», в профиле «Создать момент»).
 */
export const AddStory = ({ children, openRef, communityId }: Props) => {
  const uploading = useStoriesStore((s) => s.uploading)
  const create = useStoriesStore((s) => s.create)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (!openRef) return
    openRef.current = () => setOpen(true)
    return () => {
      openRef.current = null
    }
  }, [openRef])

  return (
    <>
      {children?.(() => setOpen(true), uploading)}
      {open && (
        <Suspense fallback={null}>
          <StoryEditor
            onClose={() => setOpen(false)}
            onPublish={async (image) =>
              (await create(image, undefined, communityId)) || useStoriesStore.getState().error || false
            }
            publishing={uploading}
          />
        </Suspense>
      )}
    </>
  )
}
