import { useMutation, useQuery } from '@apollo/client'
import { useState } from 'react'

import { PRIVACY_SETTINGS, UPDATE_PRIVACY } from '@/shared/graphql/documents/privacy'
import { FormError } from '@/shared/ui/notice'

import { PRIVACY_ROWS, fromServer, optionLabel } from './privacy-model'
import type { PrivacyKey, Settings } from './privacy-model'
import pcl from './privacy.module.css'
import { EditorActions, SectionCard, SettingRow } from './row'
import cl from './ui.module.css'

/** Раздел «Приватность»: каждая настройка — строка с выбором из вариантов. */
export const PrivacySection = () => {
  const { data, loading: loadingSettings } = useQuery(PRIVACY_SETTINGS, { fetchPolicy: 'network-only' })
  const [saved, setSaved] = useState<Settings | null>(null)
  const [editing, setEditing] = useState<PrivacyKey | null>(null)
  const [draft, setDraft] = useState('')
  const [savedKey, setSavedKey] = useState<PrivacyKey | null>(null)
  const [update, { loading, error, reset }] = useMutation(UPDATE_PRIVACY)
  const settings = saved ?? fromServer(data?.getPrivacy)

  const open = (key: PrivacyKey) => {
    if (!settings) return
    reset()
    setSavedKey(null)
    setEditing(key)
    setDraft(settings[key])
  }

  const save = async () => {
    if (!editing) return
    const input = editing === 'showOnline' ? { showOnline: draft === 'true' } : { [editing]: draft }
    try {
      const result = await update({ variables: { input } })
      const next = fromServer(result.data?.updatePrivacy)
      if (next) setSaved(next)
      setSavedKey(editing)
      setEditing(null)
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  return (
    <SectionCard
      title='Приватность'
      note='Кто видит вашу страницу и может с вами связаться. Правила действуют на сервере.'
    >
      {PRIVACY_ROWS.map((row) => (
        <SettingRow
          key={row.key}
          label={row.label}
          value={settings ? optionLabel(row.key, settings[row.key]) : loadingSettings ? 'Загрузка…' : ''}
          hint={savedKey === row.key ? <span className={cl.success}>Сохранено</span> : row.hint}
          open={editing === row.key}
          onEdit={settings ? () => open(row.key) : undefined}
        >
          <div className={pcl.options} role='radiogroup' aria-label={row.label}>
            {row.options.map((option) => (
              <label key={option.value} className={pcl.option}>
                <input
                  type='radio'
                  name={`privacy-${row.key}`}
                  value={option.value}
                  checked={draft === option.value}
                  onChange={() => setDraft(option.value)}
                />
                {option.label}
              </label>
            ))}
          </div>
          <FormError>{error?.message}</FormError>
          <EditorActions onSave={save} onCancel={() => setEditing(null)} loading={loading} />
        </SettingRow>
      ))}
    </SectionCard>
  )
}
