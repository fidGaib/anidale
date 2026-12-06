import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'

import { MentionTextarea } from '@/features/mentions'
import { ReportDialog } from '@/features/report'
import { assetUrl } from '@/shared/config'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { formatDateTime } from '@/shared/lib/time'
import { RichText } from '@/shared/ui/rich-text'

import { CommentItem } from './model'
import cl from './ui.module.css'

export const MAX_LENGTH = 500

/** Поле ввода комментария: Enter отправляет, Shift+Enter — перенос строки, Escape — отмена. */
export const CommentInput = ({
  value,
  onChange,
  onSubmit,
  onCancel,
  placeholder,
  submitLabel,
  busy,
  autoFocus,
}: {
  value: string
  onChange: (value: string) => void
  onSubmit: () => void
  onCancel?: () => void
  placeholder: string
  submitLabel: string
  busy: boolean
  autoFocus?: boolean
}) => {
  const ref = useRef<HTMLTextAreaElement>(null)
  // Курсор — в конец готового текста («имя, » у ответа, старый текст у правки)
  useEffect(() => {
    const el = ref.current
    if (!autoFocus || !el) return
    el.focus()
    el.setSelectionRange(el.value.length, el.value.length)
  }, [autoFocus])
  // Поле растёт вместе с текстом (до max-height в стилях), тянуть угол не нужно
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight}px`
  }, [value])
  const ready = !busy && Boolean(value.trim())
  return (
    <div className={cl.form}>
      <div className={cl.field}>
        <MentionTextarea
          ref={ref}
          className={cl.input}
          placeholder={placeholder}
          value={value}
          maxLength={MAX_LENGTH}
          rows={1}
          onChange={(e) => onChange(e.target.value)}
          onValueChange={onChange}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault()
              if (ready) onSubmit()
            }
            if (e.key === 'Escape' && onCancel) {
              // Escape закрывает только поле, а не окно записи
              e.stopPropagation()
              onCancel()
            }
          }}
        />
        <button
          type='button'
          className={cl.send}
          title={submitLabel}
          aria-label={submitLabel}
          disabled={!ready}
          onClick={onSubmit}
        >
          <img src={assetUrl('/icons/send.svg')} alt='' />
        </button>
      </div>
      {onCancel && (
        <button type='button' className={cl.cancel} onClick={onCancel}>
          Отмена
        </button>
      )}
    </div>
  )
}

const Avatar = ({ src, small }: { src: string; small: boolean }) => (
  <ImageLoading className={small ? `${cl.avatar} ${cl.avatarSmall}` : cl.avatar} src={useSrcAvatar(src)} />
)

/** Один комментарий: «имя → имя», текст, дата, «изменено», «Ответить», правка и удаление. */
export const Comment = ({
  comment,
  canReply,
  canEdit,
  canRemove,
  canReport = false,
  onReply,
  onSave,
  onRemove,
}: {
  comment: CommentItem
  canReply: boolean
  canEdit: boolean
  canRemove: boolean
  /** Чужой комментарий: можно пожаловаться */
  canReport?: boolean
  onReply: () => void
  onSave: (text: string) => Promise<boolean>
  onRemove: () => void
}) => {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [saving, setSaving] = useState(false)
  const [reporting, setReporting] = useState(false)
  const isReply = comment.rootId != null

  if (comment.deleted || !comment.user) {
    return (
      <div className={cl.comment} data-testid='comment' data-comment-id={comment.id}>
        <div className={`${cl.avatar} ${cl.avatarGone}`} />
        <div className={cl.body}>
          <div className={cl.removed}>Комментарий удалён</div>
        </div>
      </div>
    )
  }

  const save = async () => {
    const value = draft.trim()
    if (!value || saving) return
    if (value === comment.text) {
      setEditing(false)
      return
    }
    setSaving(true)
    const ok = await onSave(value)
    setSaving(false)
    if (ok) setEditing(false)
  }

  return (
    <div className={cl.comment} data-testid='comment' data-comment-id={comment.id}>
      <Avatar src={comment.user.avatar} small={isReply} />
      <div className={cl.body}>
        <div className={cl.meta}>
          <Link to={`/profile/${comment.user.id}`} className={cl.login}>
            {comment.user.login}
          </Link>
          {comment.replyTo && (
            <>
              <span className={cl.arrow} aria-label='ответ для'>
                →
              </span>
              <Link to={`/profile/${comment.replyTo.id}`} className={cl.addressee}>
                {comment.replyTo.login}
              </Link>
            </>
          )}
        </div>
        {editing ? (
          <CommentInput
            value={draft}
            onChange={setDraft}
            onSubmit={() => void save()}
            onCancel={() => setEditing(false)}
            placeholder='Текст комментария'
            submitLabel='Сохранить'
            busy={saving}
            autoFocus
          />
        ) : (
          <div className={cl.text}>
            <RichText text={comment.text} mentions={comment.mentions} />
          </div>
        )}
        <div className={cl.actions}>
          <span className={cl.date}>{formatDateTime(comment.date)}</span>
          {comment.editedAt && (
            <span className={cl.edited} title={`Изменено ${formatDateTime(comment.editedAt)}`}>
              изменено
            </span>
          )}
          {canReply && !editing && (
            <button type='button' className={cl.action} onClick={onReply}>
              Ответить
            </button>
          )}
          {canEdit && !editing && (
            <button
              type='button'
              className={cl.action}
              onClick={() => {
                setDraft(comment.text)
                setEditing(true)
              }}
            >
              Изменить
            </button>
          )}
          {canRemove && !editing && (
            <button type='button' className={`${cl.action} ${cl.danger}`} onClick={onRemove}>
              Удалить
            </button>
          )}
          {canReport && !editing && (
            <button type='button' className={cl.action} onClick={() => setReporting(true)}>
              Пожаловаться
            </button>
          )}
        </div>
        {reporting && (
          <ReportDialog
            title='Пожаловаться на комментарий'
            target={{ type: 'comment', id: comment.id }}
            onClose={() => setReporting(false)}
          />
        )}
      </div>
    </div>
  )
}
