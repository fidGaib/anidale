import { useMutation, useQuery } from '@apollo/client'
import { useState } from 'react'

import { NOTIFICATION_SETTINGS, SET_NOTIFICATION_SETTING } from '@/shared/graphql/documents/notifications'
import { FormError } from '@/shared/ui/notice'

import { SectionCard } from './row'
import cl from './notifications.module.css'
import { WebPushRow } from './web-push'

type Group = 'posts' | 'anime' | 'music' | 'communities' | 'other'

/**
 * Подписи видов уведомлений (type с сервера, см. notify.Kinds) и их группа.
 * Новый вид — одна строка здесь; вид без строки всё равно показывается, в группе «Другое».
 */
const KINDS: Record<string, { label: string; hint: string; group: Group }> = {
  like: { label: 'Отметки «Нравится»', hint: 'Кто-то оценил вашу запись', group: 'posts' },
  comment: { label: 'Комментарии', hint: 'Новые комментарии к вашим записям', group: 'posts' },
  reply: { label: 'Ответы', hint: 'Ответили на ваш комментарий', group: 'posts' },
  mention: { label: 'Упоминания', hint: 'Вас упомянули через @ в записи или комментарии', group: 'posts' },
  repost: { label: 'Репосты', hint: 'Кто-то поделился вашей записью', group: 'posts' },
  episode: { label: 'Новые серии', hint: 'Вышла серия аниме из «Смотрю» или «Запланировано»', group: 'anime' },
  track: { label: 'Ваши треки', hint: 'Кто-то добавил себе ваш трек', group: 'music' },
  community_request: { label: 'Заявки на вступление', hint: 'В сообщества, которыми вы управляете', group: 'communities' },
  community_suggest: { label: 'Предложенные записи', hint: 'В предложку ваших сообществ', group: 'communities' },
  community_accept: { label: 'Ответы сообществ', hint: 'Заявку приняли или вашу запись опубликовали', group: 'communities' },
  community_invite: { label: 'Приглашения', hint: 'Вас пригласили в сообщество', group: 'communities' },
}

const GROUPS: { id: Group; title: string }[] = [
  { id: 'posts', title: 'Записи' },
  { id: 'anime', title: 'Аниме' },
  { id: 'music', title: 'Музыка' },
  { id: 'communities', title: 'Сообщества' },
  { id: 'other', title: 'Другое' },
]

const describe = (type: string) => KINDS[type] ?? { label: type, hint: '', group: 'other' as const }

/** Переключатель «вкл/выкл» в стиле строк настроек. */
export const Switch = ({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean
  onChange: (next: boolean) => void
  label: string
  disabled?: boolean
}) => (
  <button
    type='button'
    role='switch'
    aria-checked={checked}
    aria-label={label}
    disabled={disabled}
    className={`${cl.switch} ${checked ? cl.switchOn : ''}`}
    onClick={() => onChange(!checked)}
  >
    <span className={cl.knob} />
  </button>
)

/** Раздел «Уведомления»: какие уведомления присылать. Выключенные сервер не создаёт и не присылает. */
export const NotificationsSection = () => {
  const { data, loading, error } = useQuery(NOTIFICATION_SETTINGS, { fetchPolicy: 'network-only' })
  const [save] = useMutation(SET_NOTIFICATION_SETTING)
  // Переключение сразу видно; при ошибке возвращаем как было
  const [pending, setPending] = useState<Record<string, boolean>>({})
  const [saveError, setSaveError] = useState('')

  const settings = (data?.notificationSettings ?? []).map((s) => ({
    type: s.type,
    enabled: pending[s.type] ?? s.enabled,
  }))

  const toggle = async (type: string, enabled: boolean) => {
    setSaveError('')
    setPending((p) => ({ ...p, [type]: enabled }))
    try {
      await save({
        variables: { type, enabled },
        update: (cache, { data: saved }) => {
          const setting = saved?.setNotificationSetting
          if (!setting) return
          cache.updateQuery({ query: NOTIFICATION_SETTINGS }, (prev) =>
            prev
              ? {
                  notificationSettings: prev.notificationSettings.map((s) =>
                    s.type === setting.type ? { ...s, enabled: setting.enabled } : s,
                  ),
                }
              : prev,
          )
        },
      })
    } catch (e) {
      setSaveError(e instanceof Error ? e.message : 'Не удалось сохранить настройку')
      setPending((p) => ({ ...p, [type]: !enabled }))
      return
    }
    setPending((p) => {
      const next = { ...p }
      delete next[type]
      return next
    })
  }

  return (
    <SectionCard
      title='Уведомления'
      note='Выберите, о чём сообщать. Выключенные уведомления не появятся ни в списке, ни во всплывающих окнах.'
    >
      {loading && !data && <div className={cl.state}>Загрузка…</div>}
      {error && <div className={cl.state}><FormError>Не удалось загрузить настройки</FormError></div>}
      {saveError && <div className={cl.state}><FormError>{saveError}</FormError></div>}
      <WebPushRow />
      {GROUPS.map((group) => {
        const items = settings.filter((s) => describe(s.type).group === group.id)
        if (items.length === 0) return null
        return (
          <div key={group.id} className={cl.group} role='group' aria-label={group.title}>
            <h3 className={cl.groupTitle}>{group.title}</h3>
            {items.map((s) => {
              const kind = describe(s.type)
              return (
                <div key={s.type} className={cl.item} data-testid='notification-setting'>
                  <div className={cl.text}>
                    <div>{kind.label}</div>
                    {kind.hint && <small>{kind.hint}</small>}
                  </div>
                  <Switch checked={s.enabled} label={kind.label} onChange={(next) => void toggle(s.type, next)} />
                </div>
              )
            })}
          </div>
        )
      })}
    </SectionCard>
  )
}
