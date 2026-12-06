import { useState } from 'react'

import { API_URL } from '@/shared/config'

import { SettingRow } from './row'

/** Имя файла из Content-Disposition: attachment; filename="…" */
export const fileNameOf = (header: string | null, fallback: string) =>
  header?.match(/filename="([^"]+)"/)?.[1] ?? fallback

/**
 * «Мои данные»: архив со всем, что сайт хранит об аккаунте (152-ФЗ). Скачивается через fetch,
 * чтобы ошибку (лимит три раза в сутки) показать в строке, а не открыть страницей с текстом.
 */
export const ExportDataRow = () => {
  const [state, setState] = useState<'idle' | 'loading' | 'done'>('idle')
  const [error, setError] = useState('')

  const download = async () => {
    setState('loading')
    setError('')
    try {
      const res = await fetch(`${API_URL}/api/account/export`, { credentials: 'include' })
      if (!res.ok) throw new Error((await res.text()).trim() || 'Не удалось подготовить архив')
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = fileNameOf(res.headers.get('Content-Disposition'), 'anidale-data.zip')
      document.body.append(link)
      link.click()
      link.remove()
      setTimeout(() => URL.revokeObjectURL(url), 10_000)
      setState('done')
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось подготовить архив')
      setState('idle')
    }
  }

  return (
    <SettingRow
      label='Мои данные'
      value='Архив ZIP'
      hint={
        error ||
        (state === 'done'
          ? 'Архив скачан. Сообщения в нём расшифрованы — храните его в надёжном месте.'
          : 'Профиль, записи, комментарии, сообщения, список аниме, подписки и входы в аккаунт. Не чаще трёх раз в сутки.')
      }
      editLabel={state === 'loading' ? 'Готовим…' : 'Скачать'}
      onEdit={state === 'loading' ? undefined : () => void download()}
    />
  )
}
