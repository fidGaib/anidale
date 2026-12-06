import { useMutation } from '@apollo/client'
import { useState } from 'react'

import { BAN_USER, REPORT } from '@/shared/graphql/documents/moderation'
import ButtonUI from '@/shared/ui/button'
import { Dialog } from '@/shared/ui/dialog'

import { BAN_TERMS, REPORT_REASONS, ReportTarget } from './model'
import cl from './ui.module.css'

const errorText = (e: unknown) => (e instanceof Error ? e.message : 'Не получилось, попробуйте ещё раз')

/**
 * Выбор причины и отправка жалобы. send — своя отправка (у постов отдельная очередь);
 * без неё жалоба уходит общей мутацией report на target.
 */
export const ReportDialog = ({
  title,
  target,
  send,
  onClose,
}: {
  title: string
  target?: { type: ReportTarget; id: number }
  send?: (reason: string) => Promise<{ ok: true } | { ok: false; error: string }>
  onClose: () => void
}) => {
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [sent, setSent] = useState(false)
  const [report] = useMutation(REPORT)

  const submit = async () => {
    setBusy(true)
    setError('')
    try {
      if (send) {
        const result = await send(reason)
        if (!result.ok) throw new Error(result.error)
      } else if (target) {
        await report({ variables: { targetType: target.type, targetId: target.id, reason } })
      }
      setSent(true)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog title={title} onClose={onClose}>
      {sent ? (
        <>
          <p className={cl.hint}>Спасибо, жалоба отправлена. Модератор её проверит.</p>
          <div className={cl.buttons}>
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
          {target?.type === 'message' && (
            <p className={cl.hint}>Текст сообщения увидит модератор — только чтобы проверить жалобу.</p>
          )}
          {error && <p className={cl.error}>{error}</p>}
          <div className={cl.buttons}>
            <ButtonUI disabled={!reason || busy} onClick={() => void submit()}>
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

/** Блокировка пользователя на сайте (администратор): срок и причина. Закрывает все его сеансы. */
export const BanDialog = ({
  user,
  onClose,
  onDone,
}: {
  user: { id: number; login: string }
  onClose: () => void
  onDone?: () => void
}) => {
  const [days, setDays] = useState(7)
  const [reason, setReason] = useState('')
  const [ban, { loading, error }] = useMutation(BAN_USER)
  const submit = async () => {
    try {
      await ban({ variables: { userId: user.id, days, reason: reason.trim() } })
      onDone?.()
      onClose()
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }
  return (
    <Dialog title={`Заблокировать ${user.login}`} onClose={onClose}>
      {BAN_TERMS.map((t) => (
        <label key={t.days} className={cl.reason}>
          <input type='radio' name='ban' checked={days === t.days} onChange={() => setDays(t.days)} />
          {t.title}
        </label>
      ))}
      <input
        className={cl.field}
        placeholder='Причина — её увидит пользователь при входе'
        maxLength={500}
        value={reason}
        onChange={(e) => setReason(e.target.value)}
      />
      {error && <p className={cl.error}>{error.message}</p>}
      <div className={cl.buttons}>
        <ButtonUI disabled={loading} onClick={() => void submit()}>
          Заблокировать
        </ButtonUI>
        <ButtonUI disabled={loading} onClick={onClose}>
          Отмена
        </ButtonUI>
      </div>
    </Dialog>
  )
}
