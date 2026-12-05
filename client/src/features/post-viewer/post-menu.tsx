import { useState } from 'react'
import { useNavigate } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { MentionTextarea } from '@/features/mentions'
import { copyText } from '@/shared/lib/clipboard'
import ButtonUI from '@/shared/ui/button'
import { Dialog } from '@/shared/ui/dialog'
import Dropdown from '@/shared/ui/dropdown'

import { REPORT_REASONS, postActions } from './post-actions'
import { postLink } from './post-link'
import cl from './ui.module.css'

const MAX_DESCRIPTION = 2000

/** Данные поста, нужные меню. */
export interface MenuPost {
  id: number
  ownerId: number
  description: string
  pinned: boolean
  archived: boolean
  bookmarked: boolean
  /** Пост — статья: правится в редакторе статей, а не текстом. */
  articleId?: number
  /** Просматривающий управляет записью как администратор сообщества. */
  canManage?: boolean
}

const EditDialog = ({ post, onClose }: { post: MenuPost; onClose: () => void }) => {
  const [text, setText] = useState(post.description)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const save = async () => {
    setBusy(true)
    const result = await postActions.edit(post.id, text)
    setBusy(false)
    if (result.ok) onClose()
    else setError(result.error)
  }
  return (
    <Dialog title='Редактирование поста' onClose={onClose}>
      <MentionTextarea
        autoFocus
        className={cl.dialogText}
        value={text}
        maxLength={MAX_DESCRIPTION}
        rows={6}
        onChange={(e) => setText(e.target.value)}
        onValueChange={setText}
      />
      {error && <p className={cl.dialogError}>{error}</p>}
      <div className={cl.dialogButtons}>
        <ButtonUI disabled={busy} onClick={() => void save()}>
          Сохранить
        </ButtonUI>
        <ButtonUI disabled={busy} onClick={onClose}>
          Отмена
        </ButtonUI>
      </div>
    </Dialog>
  )
}

const ReportDialog = ({ post, onClose }: { post: MenuPost; onClose: () => void }) => {
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [sent, setSent] = useState(false)
  const send = async () => {
    setBusy(true)
    const result = await postActions.report(post.id, reason)
    setBusy(false)
    if (result.ok) setSent(true)
    else setError(result.error)
  }
  return (
    <Dialog title='Пожаловаться на пост' onClose={onClose}>
      {sent ? (
        <>
          <p className={cl.dialogHint}>Спасибо, жалоба отправлена.</p>
          <div className={cl.dialogButtons}>
            <ButtonUI onClick={onClose}>Закрыть</ButtonUI>
          </div>
        </>
      ) : (
        <>
          {REPORT_REASONS.map((r) => (
            <label key={r.key} className={cl.reason}>
              <input type='radio' name='report' checked={reason === r.key} onChange={() => setReason(r.key)} />
              {r.title}
            </label>
          ))}
          {error && <p className={cl.dialogError}>{error}</p>}
          <div className={cl.dialogButtons}>
            <ButtonUI disabled={!reason || busy} onClick={() => void send()}>
              Отправить
            </ButtonUI>
            <ButtonUI disabled={busy} onClick={onClose}>
              Отмена
            </ButtonUI>
          </div>
        </>
      )}
    </Dialog>
  )
}

/** Меню «⋯» поста: свои посты — править, закрепить, архив, удалить; чужие — закладки и жалоба. */
export const PostMenu = ({ post, onRemoved }: { post: MenuPost; onRemoved?: () => void }) => {
  const myId = useRefreshStore((s) => s.refreshData.id) ?? 0
  const navigate = useNavigate()
  const [dialog, setDialog] = useState<'edit' | 'report' | null>(null)
  const [error, setError] = useState('')
  const mine = (myId > 0 && myId === post.ownerId) || !!post.canManage
  const close = () => setDialog(null)

  const act = async (action: () => Promise<{ ok: boolean; error?: string }>) => {
    const result = await action()
    if (!result.ok) {
      setError(result.error ?? 'Не удалось выполнить действие')
      setTimeout(() => setError(''), 4000)
    }
    return result.ok
  }

  return (
    <>
      <Dropdown className={cl.menuWrap}>
        <Dropdown.Header>
          <span className={cl.menuButton} aria-label='Действия с записью'>
            <svg width='20' height='20' viewBox='0 0 24 24' fill='currentColor' aria-hidden>
              <circle cx='5' cy='12' r='1.8' />
              <circle cx='12' cy='12' r='1.8' />
              <circle cx='19' cy='12' r='1.8' />
            </svg>
          </span>
        </Dropdown.Header>
        <Dropdown.Body className={cl.wrapBody}>
          {mine && (
            <li onClick={() => (post.articleId ? navigate(`/article/${post.articleId}/edit`) : setDialog('edit'))}>
              <MenuIcon d={ICONS.edit} />
              Редактировать
            </li>
          )}
          {mine && !post.archived && (
            <li onClick={() => void act(() => postActions.pin(post.id, !post.pinned))}>
              <MenuIcon d={post.pinned ? ICONS.unpin : ICONS.pin} />
              {post.pinned ? 'Открепить от страницы' : 'Закрепить на странице'}
            </li>
          )}
          {mine && (
            <li onClick={() => void act(() => postActions.archive(post.id, !post.archived))}>
              <MenuIcon d={post.archived ? ICONS.unarchive : ICONS.archive} />
              {post.archived ? 'Убрать из архива' : 'Архивировать запись'}
            </li>
          )}
          {myId > 0 && (
            <li onClick={() => void act(() => postActions.bookmark(post.id, !post.bookmarked))}>
              <MenuIcon d={post.bookmarked ? ICONS.unbookmark : ICONS.bookmark} />
              {post.bookmarked ? 'Убрать из закладок' : 'Сохранить в закладках'}
            </li>
          )}
          <li onClick={() => void copyText(postLink(post.id))}>
            <MenuIcon d={ICONS.copy} />
            Скопировать ссылку
          </li>
          {myId > 0 && <li role='separator' className={cl.menuDivider} aria-hidden />}
          {myId > 0 && !mine && (
            <li className={cl.menuDanger} onClick={() => setDialog('report')}>
              <MenuIcon d={ICONS.report} />
              Пожаловаться
            </li>
          )}
          {mine && (
            <li
              className={cl.menuDanger}
              onClick={() => {
                if (!window.confirm('Удалить пост? Это нельзя отменить.')) return
                void act(() => postActions.remove(post.id)).then((ok) => ok && onRemoved?.())
              }}
            >
              <MenuIcon d={ICONS.remove} />
              Удалить
            </li>
          )}
        </Dropdown.Body>
      </Dropdown>
      {error && <p className={cl.menuError}>{error}</p>}
      {dialog === 'edit' && <EditDialog post={post} onClose={close} />}
      {dialog === 'report' && <ReportDialog post={post} onClose={close} />}
    </>
  )
}

/** Контурные иконки пунктов меню (24×24, обводка): цвет берут из текста пункта. */
const ICONS = {
  edit: 'M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z',
  pin: 'M12 17v5M9 10.8V4h6v6.8l2.5 3.2h-11Z',
  unpin: 'M12 17v5M9 4h6v6.8l2.5 3.2h-11L9 10.8ZM3 3l18 18',
  archive: 'M3 4h18v4H3zM5 8v12h14V8M10 12h4',
  unarchive: 'M3 4h18v4H3zM5 8v12h14V8M12 18v-6M9.5 14.5 12 12l2.5 2.5',
  bookmark: 'M6 3h12v18l-6-4-6 4Z',
  unbookmark: 'M6 3h12v18l-6-4-6 4ZM3 3l18 18',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
  report: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20ZM12 7v6M12 16.5v.01',
  remove: 'M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3',
} as const

const MenuIcon = ({ d }: { d: string }) => (
  <svg
    className={cl.menuItemIcon}
    width='20'
    height='20'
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
