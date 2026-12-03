import { useQuery } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { LIST_STATUSES } from '@/features/anime-list'
import { ANIME_LIST } from '@/shared/graphql/documents/anime'
import { imageUrl } from '@/shared/lib/image-source'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './anime.module.css'

type Status = (typeof LIST_STATUSES)[number]['value']

/** Вкладка «Аниме» в профиле: списки «Смотрю», «Запланировано», «Просмотрено», «Брошено» с оценками. */
export const ProfileAnime = ({ userId, isOwn }: { userId: number; isOwn: boolean }) => {
  const [status, setStatus] = useState<Status>('watching')
  const { data, loading, error } = useQuery(ANIME_LIST, {
    variables: { userId, status, limit: 100 },
    fetchPolicy: 'cache-and-network',
  })
  const counts = data?.animeListCounts
  const items = data?.animeList ?? []

  return (
    <section className={cl.section}>
      <div className={cl.tabs} role='tablist'>
        {LIST_STATUSES.map((item) => (
          <button
            key={item.value}
            type='button'
            role='tab'
            aria-selected={status === item.value}
            className={`${cl.tab} ${status === item.value ? cl.tabActive : ''}`}
            onClick={() => setStatus(item.value)}
          >
            {item.label}
            <span className={cl.tabCount}>{counts?.[item.value] ?? 0}</span>
          </button>
        ))}
      </div>

      {error && <FormError>{error.message}</FormError>}
      {!loading && items.length === 0 && (
        <Empty>
          {isOwn ? (
            <>
              Здесь пусто. Отмечайте аниме на странице релиза — <Link to='/anime/catalog'>в каталог</Link>
            </>
          ) : (
            'В этом списке пока ничего нет'
          )}
        </Empty>
      )}

      <div className={cl.grid}>
        {items.map((entry) => (
          <Link key={entry.release.id} to={`/anime/${entry.release.id}`} className={cl.card}>
            <span className={cl.poster}>
              {entry.release.poster ? (
                <img src={imageUrl(entry.release.poster, 480)} alt='' loading='lazy' />
              ) : (
                <span className={cl.noPoster}>{entry.release.title.slice(0, 1)}</span>
              )}
              {entry.score && <span className={cl.score}>★ {entry.score}</span>}
            </span>
            <span className={cl.title}>{entry.release.title}</span>
            <span className={cl.meta}>
              {entry.release.year} • {entry.release.type} • {entry.release.episodesCount} эп.
            </span>
          </Link>
        ))}
      </div>
    </section>
  )
}
