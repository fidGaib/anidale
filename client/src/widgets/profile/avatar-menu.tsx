import { useMutation } from '@apollo/client'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

import { useRefreshStore } from '@/entities/session'
import { AvatarEditor } from '@/features/avatar-editor'
import { REMOVE_AVATAR, updateUserQuery } from '@/shared/graphql/documents/auth'

import cl from './avatar-menu.module.css'

interface Props {
  /** Адрес аватара для просмотра; пусто — пункта «Открыть фото» нет. */
  avatarSrc: string
  /** Путь аватара в базе: аватар по умолчанию (/avatars/…) удалять нечего. */
  avatarPath: string
  /** Есть активная история — пункт «Смотреть историю». */
  hasStory: boolean
  onOpenStory: () => void
  /** Открыть редактор новой истории (он живёт в профиле: меню при этом закрывается). */
  onNewStory: () => void
  onOpenPhoto: () => void
  onClose: () => void
  /** Аватар, под которым открыть меню. */
  anchor: HTMLElement | null
}

const ICONS = {
  story: 'M12 3a9 9 0 1 0 9 9M16 3.5a9 9 0 0 1 4.5 4.5M12 8v8M8 12h8',
  watch: 'M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18ZM10 8.5v7l6-3.5Z',
  open: 'M12 12a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7ZM5.5 19a6.5 6.5 0 0 1 13 0M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18Z',
  edit: 'M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z',
  remove: 'M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3',
} as const

const Icon = ({ d }: { d: string }) => (
  <svg
    className={cl.icon}
    width='22'
    height='22'
    viewBox='0 0 24 24'
    fill='none'
    stroke='currentColor'
    strokeWidth='1.8'
    strokeLinecap='round'
    strokeLinejoin='round'
    aria-hidden
  >
    <path d={d} />
  </svg>
)

/**
 * Меню своего аватара, как во ВКонтакте: новая история, открыть, изменить (редактор миниатюры) и удалить фото.
 * Открывается под аватаром; закрывается кликом мимо и Escape.
 */
export const AvatarMenu = ({
  avatarSrc,
  avatarPath,
  hasStory,
  onOpenStory,
  onNewStory,
  onOpenPhoto,
  onClose,
  anchor,
}: Props) => {
  const ref = useRef<HTMLUListElement>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [error, setError] = useState('')
  const setRefreshData = useRefreshStore((s) => s.setRefreshData)
  const [updateUser, { loading }] = useMutation(updateUserQuery)
  const [removeAvatar, { loading: removing }] = useMutation(REMOVE_AVATAR)
  // Пока открыт редактор или идёт выбор файла, меню не закрываем снаружи
  const busy = !!file

  useEffect(() => {
    if (busy) return
    const onDown = (e: PointerEvent) => {
      // Клик по самому аватару меню закроет переключателем, здесь его не считаем
      const target = e.target as Node
      if (!ref.current?.contains(target) && !anchor?.contains(target)) onClose()
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    // Откладываем: тот же клик, что открыл меню, не должен его закрыть
    const timer = setTimeout(() => document.addEventListener('pointerdown', onDown), 0)
    window.addEventListener('keydown', onKey)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [busy, onClose, anchor])

  const upload = async (picked: File) => {
    try {
      const res = await updateUser({ variables: { avatar: picked }, fetchPolicy: 'network-only' })
      const path = res.data?.updateUser?.avatar
      if (path) setRefreshData({ avatar: path })
      setFile(null)
      onClose()
    } catch (e) {
      return e instanceof Error ? e.message : 'Не удалось сохранить фото'
    }
  }

  const remove = async () => {
    if (!window.confirm('Удалить фотографию профиля? Вместо неё будет аватар по умолчанию.')) return
    try {
      const res = await removeAvatar()
      if (res.data?.removeAvatar) setRefreshData({ avatar: res.data.removeAvatar })
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось удалить фото')
    }
  }

  // Меню в портале поверх страницы (карточка профиля обрезает всё, что выходит за неё): под аватаром, в пределах окна
  const [position, setPosition] = useState<{ left: number; top: number } | null>(null)
  useLayoutEffect(() => {
    const place = () => {
      if (!anchor || !ref.current) return
      const a = anchor.getBoundingClientRect()
      const width = ref.current.offsetWidth
      const left = Math.max(8, Math.min(a.left + a.width / 2 - width / 2, window.innerWidth - width - 8))
      setPosition({ left, top: a.bottom + 8 })
    }
    place()
    window.addEventListener('resize', place)
    window.addEventListener('scroll', place, true)
    return () => {
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', place, true)
    }
  }, [anchor])

  const canRemove = !!avatarPath && !avatarPath.startsWith('/avatars/')

  return (
    <>
      {createPortal(
        <ul
          ref={ref}
          className={cl.menu}
          role='menu'
          style={position ? { left: position.left, top: position.top } : { visibility: 'hidden' }}
        >
          <li role='menuitem' onClick={() => (onNewStory(), onClose())}>
            <Icon d={ICONS.story} />
            Новая история
          </li>
          {hasStory && (
            <li role='menuitem' onClick={() => (onOpenStory(), onClose())}>
              <Icon d={ICONS.watch} />
              Смотреть историю
            </li>
          )}
          {avatarSrc && (
            <li role='menuitem' onClick={() => (onOpenPhoto(), onClose())}>
              <Icon d={ICONS.open} />
              Открыть фото
            </li>
          )}
          <li role='menuitem' onClick={() => fileRef.current?.click()}>
            <Icon d={ICONS.edit} />
            Изменить фото
          </li>
          {canRemove && (
            <li role='menuitem' className={cl.danger} aria-disabled={removing} onClick={() => void remove()}>
              <Icon d={ICONS.remove} />
              Удалить фото
            </li>
          )}
          {error && <li className={cl.error}>{error}</li>}
        </ul>,
        document.body,
      )}
      <input
        ref={fileRef}
        type='file'
        accept='image/jpeg,image/png,image/webp,image/gif'
        hidden
        onChange={(e) => {
          const picked = e.target.files?.[0]
          e.target.value = ''
          if (picked) setFile(picked)
        }}
      />
      {file && <AvatarEditor file={file} busy={loading} onDone={upload} onCancel={() => setFile(null)} />}
    </>
  )
}
