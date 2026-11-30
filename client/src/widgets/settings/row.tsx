import { ReactNode } from 'react'

import { Btn } from '@/shared/ui/btn'

import cl from './ui.module.css'

interface RowProps {
  /** Название настройки слева. */
  label: string
  /** Текущее значение; пустое — «Не указано». */
  value?: ReactNode
  /** Серое пояснение под значением. */
  hint?: ReactNode
  /** Строка раскрыта: вместо значения — форма редактирования (children). */
  open?: boolean
  /** Нет кнопки — нет onEdit. */
  onEdit?: () => void
  editLabel?: string
  children?: ReactNode
}

/** Строка раздела: «название — значение — Изменить», раскрывается в форму. */
export const SettingRow = ({ label, value, hint, open, onEdit, editLabel = 'Изменить', children }: RowProps) => {
  const empty = value === undefined || value === null || value === ''
  return (
    <div className={`${cl.row} ${open ? cl.rowOpen : ''}`} data-testid='settings-row'>
      <div className={cl.rowLabel}>{label}</div>
      {open ? (
        <div className={cl.rowEditor}>{children}</div>
      ) : (
        <>
          <div className={cl.rowValue}>
            <div className={empty ? cl.muted : ''}>{empty ? 'Не указано' : value}</div>
            {hint && <div className={cl.rowHint}>{hint}</div>}
          </div>
          {onEdit && (
            <Btn variant='ghost' className={cl.editBtn} onClick={onEdit} aria-label={`${editLabel}: ${label}`}>
              {editLabel}
            </Btn>
          )}
        </>
      )}
    </div>
  )
}

/** Кнопки под формой редактирования. */
export const EditorActions = ({
  onCancel,
  onSave,
  saveLabel = 'Сохранить',
  disabled,
  loading,
}: {
  onCancel: () => void
  onSave: () => void
  saveLabel?: string
  disabled?: boolean
  loading?: boolean
}) => (
  <div className={cl.editorActions}>
    <Btn variant='primary' onClick={onSave} disabled={disabled || loading}>
      {loading ? 'Сохранение…' : saveLabel}
    </Btn>
    <Btn variant='secondary' onClick={onCancel} disabled={loading}>
      Отмена
    </Btn>
  </div>
)

/** Карточка раздела с заголовком и пояснением. */
export const SectionCard = ({ title, note, children }: { title: string; note?: string; children: ReactNode }) => (
  <section className={cl.card}>
    <header className={cl.cardHead}>
      <h2>{title}</h2>
      {note && <p>{note}</p>}
    </header>
    <div className={cl.rows}>{children}</div>
  </section>
)
