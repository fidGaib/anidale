import { useMutation } from '@apollo/client'
import { useEffect, useRef, useState } from 'react'

import { useRefreshStore } from '@/entities/session'
import { UPDATE_PROFILE } from '@/shared/graphql/documents/users'
import { toTimestamp } from '@/shared/lib/time'
import { FormError } from '@/shared/ui/notice'

import { EditorActions, SectionCard, SettingRow } from './row'
import type { ProfileData } from './types'
import cl from './ui.module.css'

type FieldKey = 'login' | 'status' | 'city' | 'birthDate' | 'work' | 'education' | 'about' | 'website'
type Values = Record<FieldKey, string>

const FIELDS: {
  key: FieldKey
  label: string
  placeholder?: string
  maxLength?: number
  hint?: string
  type?: 'text' | 'date' | 'area'
}[] = [
  { key: 'login', label: 'Логин', placeholder: 'Введите логин...', hint: 'Под этим именем вас видят в ленте и сообщениях' },
  { key: 'status', label: 'Статус', placeholder: 'Пару слов о себе', hint: 'Короткая строка под именем в профиле' },
  { key: 'city', label: 'Город', placeholder: 'Где вы живёте' },
  { key: 'birthDate', label: 'Дата рождения', type: 'date' },
  { key: 'work', label: 'Место работы', placeholder: 'Где вы работаете', maxLength: 100 },
  { key: 'education', label: 'Образование', placeholder: 'Где вы учились', maxLength: 100 },
  { key: 'about', label: 'О себе', placeholder: 'Расскажите о себе', maxLength: 500, type: 'area' },
  { key: 'website', label: 'Сайт', placeholder: 'https://', maxLength: 200 },
]

const EMPTY: Values = { login: '', status: '', city: '', birthDate: '', work: '', education: '', about: '', website: '' }

const dateInput = (value: unknown) => {
  const timestamp = toTimestamp(value)
  return timestamp ? new Date(timestamp).toISOString().slice(0, 10) : ''
}

const showValue = (key: FieldKey, value: string) => {
  if (!value) return ''
  if (key === 'birthDate')
    return new Date(`${value}T00:00:00.000Z`).toLocaleDateString('ru-RU', {
      day: 'numeric',
      month: 'long',
      year: 'numeric',
      timeZone: 'UTC',
    })
  return value
}

/** Раздел «Профиль»: каждое поле — своя строка с раскрывающейся формой. */
export const ProfileSection = ({ user }: { user?: ProfileData }) => {
  const setRefreshData = useRefreshStore((state) => state.setRefreshData)
  const [values, setValues] = useState<Values>(EMPTY)
  const [editing, setEditing] = useState<FieldKey | null>(null)
  const [draft, setDraft] = useState('')
  const [savedKey, setSavedKey] = useState<FieldKey | null>(null)
  const [updateProfile, { loading, error, reset }] = useMutation(UPDATE_PROFILE)
  // Значения с сервера берём один раз: повторный запрос профиля не затирает сохранённое здесь.
  const initialized = useRef(false)

  useEffect(() => {
    if (!user || initialized.current) return
    initialized.current = true
    setValues({
      login: user.login ?? '',
      status: user.status ?? '',
      city: user.city ?? '',
      birthDate: dateInput(user.birthDate),
      work: user.work ?? '',
      education: user.education ?? '',
      about: user.about ?? '',
      website: user.website ?? '',
    })
  }, [user])

  const open = (key: FieldKey) => {
    reset()
    setSavedKey(null)
    setEditing(key)
    setDraft(values[key])
  }

  const save = async () => {
    if (!editing) return
    const next = { ...values, [editing]: editing === 'login' ? draft.trim() : draft }
    const timestamp = next.birthDate ? new Date(`${next.birthDate}T00:00:00.000Z`).getTime() : null
    try {
      const result = await updateProfile({
        variables: {
          login: next.login || null,
          status: next.status,
          city: next.city,
          work: next.work,
          education: next.education,
          about: next.about,
          website: next.website,
          birthDate: timestamp,
        },
      })
      const updated = result.data?.updateUser
      if (updated?.login) {
        setRefreshData({ login: updated.login })
        next.login = updated.login
      }
      setValues(next)
      setSavedKey(editing)
      setEditing(null)
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  return (
    <SectionCard title='Профиль' note='Эти данные видят другие пользователи на странице вашего профиля.'>
      {FIELDS.map((field) => (
        <SettingRow
          key={field.key}
          label={field.label}
          value={showValue(field.key, values[field.key])}
          hint={savedKey === field.key ? <span className={cl.success}>Сохранено</span> : undefined}
          open={editing === field.key}
          onEdit={() => open(field.key)}
        >
          {field.type === 'area' ? (
            <textarea
              className={cl.control}
              autoFocus
              rows={4}
              maxLength={field.maxLength}
              placeholder={field.placeholder}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
            />
          ) : (
            <input
              className={cl.control}
              autoFocus
              type={field.type === 'date' ? 'date' : 'text'}
              maxLength={field.maxLength}
              placeholder={field.placeholder}
              value={draft}
              aria-label={field.label}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && save()}
            />
          )}
          {field.hint && <p className={cl.controlHint}>{field.hint}</p>}
          {field.maxLength && field.type === 'area' && (
            <p className={cl.controlHint}>
              {draft.length} / {field.maxLength}
            </p>
          )}
          <FormError>{error?.message}</FormError>
          <EditorActions onSave={save} onCancel={() => setEditing(null)} loading={loading} />
        </SettingRow>
      ))}
    </SectionCard>
  )
}
