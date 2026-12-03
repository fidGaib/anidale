import { useMutation, useQuery } from '@apollo/client'
import { FormEvent, useEffect, useState } from 'react'

import { ADMIN_ANIME_WATCH_LINKS, SAVE_ANIME_WATCH_LINKS } from '@/shared/graphql/documents/anime'
import { Btn } from '@/shared/ui/btn'
import { Dialog } from '@/shared/ui/dialog'
import { Field } from '@/shared/ui/field'
import { Empty, FormError, Hint } from '@/shared/ui/notice'

import cl from './ui.module.css'

interface Props {
  releaseId: number
  releaseTitle: string
  onClose: () => void
}

type Row = { key: number; title: string; url: string }

const MAX_LINKS = 12
let nextKey = 1
const row = (title = '', url = ''): Row => ({ key: nextKey++, title, url })

/** «Где смотреть»: ссылки релиза на легальные площадки, в том числе партнёрские. Порядок — как в списке. */
export const WatchLinksForm = ({ releaseId, releaseTitle, onClose }: Props) => {
  const {
    data,
    loading: loadingLinks,
    error: loadError,
  } = useQuery(ADMIN_ANIME_WATCH_LINKS, {
    variables: { releaseId },
    fetchPolicy: 'network-only',
  })
  const [rows, setRows] = useState<Row[] | null>(null)
  useEffect(() => {
    if (data && rows === null) setRows(data.adminAnimeWatchLinks.map((link) => row(link.title, link.url)))
  }, [data, rows])

  const [save, { loading, error }] = useMutation(SAVE_ANIME_WATCH_LINKS, {
    // Страница релиза берёт ссылки из ANIME_RELEASE: после правки перечитываем её
    refetchQueries: ['ANIME_RELEASE'],
    onCompleted: onClose,
  })

  const list = rows ?? []
  const update = (key: number, patch: Partial<Row>) =>
    setRows(list.map((item) => (item.key === key ? { ...item, ...patch } : item)))
  const move = (index: number, step: number) => {
    const next = [...list]
    const [item] = next.splice(index, 1)
    next.splice(index + step, 0, item)
    setRows(next)
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const links = list
      .map((item) => ({ title: item.title.trim(), url: item.url.trim() }))
      .filter((item) => item.title || item.url)
    await save({ variables: { releaseId, links } })
  }

  return (
    <Dialog
      title={`Где смотреть — ${releaseTitle}`}
      width={640}
      busy={loading}
      onClose={onClose}
      footer={
        <div className={cl.formFooter}>
          <FormError>{error?.message ?? loadError?.message}</FormError>
          <div className={cl.formActions}>
            <Btn onClick={onClose} disabled={loading}>
              Отмена
            </Btn>
            <Btn variant='primary' type='submit' form='anime-watch-links-form' disabled={loading || rows === null}>
              {loading ? 'Сохраняем…' : 'Сохранить'}
            </Btn>
          </div>
        </div>
      }
    >
      {loadingLinks && rows === null ? (
        <Empty>Загружаем ссылки…</Empty>
      ) : (
        <form id='anime-watch-links-form' className={cl.form} onSubmit={submit}>
          {list.length === 0 && <Hint>Ссылок пока нет. На странице релиза будет «Ссылок на просмотр пока нет».</Hint>}
          {list.map((item, index) => (
            <div className={cl.linkRow} key={item.key}>
              <Field
                label='Площадка'
                placeholder='Кинопоиск'
                maxLength={60}
                value={item.title}
                onChange={(e) => update(item.key, { title: e.target.value })}
                required
              />
              <Field
                label='Ссылка'
                type='url'
                placeholder='https://…'
                value={item.url}
                onChange={(e) => update(item.key, { url: e.target.value })}
                required
              />
              <div className={cl.linkTools}>
                <Btn onClick={() => move(index, -1)} disabled={index === 0} title='Выше'>
                  ↑
                </Btn>
                <Btn onClick={() => move(index, 1)} disabled={index === list.length - 1} title='Ниже'>
                  ↓
                </Btn>
                <Btn
                  variant='danger'
                  onClick={() => setRows(list.filter((other) => other.key !== item.key))}
                  title='Убрать'
                >
                  ✕
                </Btn>
              </div>
            </div>
          ))}
          <div>
            <Btn onClick={() => setRows([...list, row()])} disabled={list.length >= MAX_LINKS}>
              Добавить ссылку
            </Btn>
          </div>
          <Hint>
            Первая ссылка — главная кнопка страницы, пока просмотр на сайте выключен. Партнёрские ссылки вставляйте
            целиком, с метками партнёрской программы.
          </Hint>
        </form>
      )}
    </Dialog>
  )
}
