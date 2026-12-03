import { useEffect, useRef } from 'react'
import { useNavigate } from 'react-router-dom'
import { create } from 'zustand'

import { useRefreshStore } from '@/entities/session'
import { AddStory } from '@/features/stories/add-story'
import { assetUrl } from '@/shared/config'

import cl from './create-sheet.module.css'

/** Открыто ли меню «Создать» (плюсик в шапке, кнопка «Создать» в профиле). */
export const useCreateSheet = create<{ open: boolean; show: () => void; hide: () => void }>((set) => ({
  open: false,
  show: () => set({ open: true }),
  hide: () => set({ open: false }),
}))

/** Что делать в своём профиле после выбора пункта: профиль читает ?create=… и открывает нужное окно. */
export type CreateAction = 'post' | 'poll' | 'photo' | 'video'

const items: { label: string; icon: string; action: 'story' | 'article' | CreateAction }[] = [
  { label: 'История', icon: 'story.svg', action: 'story' },
  { label: 'Пост', icon: 'edit.svg', action: 'post' },
  { label: 'Статья', icon: 'note.svg', action: 'article' },
  { label: 'Опрос', icon: 'poll.svg', action: 'poll' },
  { label: 'Фото', icon: 'photo.svg', action: 'photo' },
  { label: 'Клип', icon: 'clip.svg', action: 'post' },
  { label: 'Видео', icon: 'video.svg', action: 'video' },
]

/** Шторка «Создать» снизу, как в приложении: история, пост, статья, опрос, фото, клип, видео. */
export const CreateSheet = () => {
  const open = useCreateSheet((s) => s.open)
  const hide = useCreateSheet((s) => s.hide)
  const meId = useRefreshStore((s) => s.refreshData.id ?? 0)
  const navigate = useNavigate()
  const openStory = useRef<(() => void) | null>(null)

  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => event.key === 'Escape' && hide()
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open, hide])

  if (meId <= 0) return null

  const pick = (action: (typeof items)[number]['action']) => {
    hide()
    if (action === 'story') openStory.current?.()
    else if (action === 'article') navigate('/article/new')
    else navigate(`/profile/${meId}?create=${action}`)
  }

  return (
    <>
      <AddStory openRef={openStory} />
      {open && <div className={cl.backdrop} onClick={hide} aria-hidden='true' />}
      <div className={`playground ${cl.sheet}`} data-open={open || undefined} role='dialog' aria-label='Создать' aria-hidden={!open}>
        <span className={cl.handle} aria-hidden='true' />
        <h2 className={cl.title}>Создать</h2>
        {items.map((item) => (
          <button key={item.label} type='button' className={cl.item} tabIndex={open ? 0 : -1} onClick={() => pick(item.action)}>
            <img src={assetUrl('icons/' + item.icon)} alt='' />
            {item.label}
          </button>
        ))}
      </div>
    </>
  )
}

/** Плюсик рядом с логотипом — открывает «Создать». */
export const CreatePlus = () => {
  const show = useCreateSheet((s) => s.show)
  const signedIn = useRefreshStore((s) => (s.refreshData.id ?? 0) > 0)
  if (!signedIn) return null
  return (
    <button type='button' className={cl.plus} onClick={show} title='Создать' aria-label='Создать'>
      <img src={assetUrl('icons/plus.svg')} alt='' />
    </button>
  )
}
