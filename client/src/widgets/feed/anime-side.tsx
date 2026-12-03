import { useQuery } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { ANIME_CONTINUE_WATCHING, ANIME_HOME } from '@/shared/graphql/documents/anime'
import { episodeHref, useAnimePlayback } from '@/shared/lib/anime-playback'
import { imageUrl } from '@/shared/lib/image-source'

import cl from './anime-side.module.css'

const NEW_LIMIT = 6

/** Расписание на сегодня: с начала до конца суток по местному времени. */
const todayRange = () => {
  const from = new Date()
  from.setHours(0, 0, 0, 0)
  const to = new Date()
  to.setHours(23, 59, 59, 999)
  return { from: from.getTime(), to: to.getTime() }
}

const timeOf = (value: string | number) =>
  new Date(value).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })

const Card = ({ title, link, children }: { title: string; link?: string; children: React.ReactNode }) => (
  <section className={`playground ${cl.card}`}>
    <div className={cl.cardHead}>
      <h3 className={cl.cardTitle}>{title}</h3>
      {link && (
        <Link to={link} className={cl.more}>
          Все
        </Link>
      )}
    </div>
    {children}
  </section>
)

const useFeedAnime = () => {
  const userId = useRefreshStore((s) => s.refreshData.id) ?? 0
  const [range] = useState(todayRange)
  const playback = useAnimePlayback()
  const { data } = useQuery(ANIME_HOME, { variables: range, fetchPolicy: 'cache-and-network' })
  const { data: progress } = useQuery(ANIME_CONTINUE_WATCHING, {
    variables: { limit: 3 },
    skip: !userId || !playback,
    fetchPolicy: 'cache-and-network',
  })
  return {
    // По одной строке на релиз — его самая свежая серия (список уже отсортирован от новых к старым)
    newEpisodes: (data?.animeHome.newEpisodes ?? [])
      .filter((episode, i, all) => all.findIndex((other) => other.releaseId === episode.releaseId) === i)
      .slice(0, NEW_LIMIT),
    today: data?.animeHome.schedule ?? [],
    genres: [...(data?.animeHome.genres ?? [])].sort((a, b) => b.releasesCount - a.releasesCount).slice(0, 12),
    // Просмотр выключен — досматривать нечего
    continueWatching: playback ? progress?.animeContinueWatching ?? [] : [],
    playback,
  }
}

/** Правая колонка ленты: что досмотреть, свежие серии и что выходит сегодня. */
export const FeedAnimeSide = () => {
  const { newEpisodes, today, continueWatching, genres, playback } = useFeedAnime()

  return (
    <aside className={cl.side} aria-label='Аниме'>
      {continueWatching.length > 0 && (
        <Card title='Продолжить просмотр' link='/anime'>
          {continueWatching.map((item) => {
            const percent = item.duration > 0 ? Math.min(100, Math.round((item.position / item.duration) * 100)) : 0
            return (
              <Link
                key={item.release.id}
                to={`/watch/${item.release.id}?episode=${item.episode.id}`}
                className={cl.continue}
              >
                <span className={cl.wideThumb}>
                  <img
                    src={imageUrl(item.episode.preview || item.release.preview || item.release.poster, 480)}
                    alt=''
                    loading='lazy'
                  />
                  <span className={cl.progress}>
                    <span style={{ width: `${percent}%` }} />
                  </span>
                </span>
                <span className={cl.rowText}>
                  <span className={cl.rowTitle}>{item.release.title}</span>
                  <span className={cl.rowMeta}>Серия {item.episode.number}</span>
                </span>
              </Link>
            )
          })}
        </Card>
      )}

      {newEpisodes.length > 0 && (
        <Card title='Новые серии' link='/anime'>
          {newEpisodes.map((episode) => (
            <Link key={episode.id} to={episodeHref(playback, episode.releaseId, episode.id)} className={cl.row}>
              <span className={cl.thumb}>
                <img src={imageUrl(episode.release.poster || episode.release.preview, 480)} alt='' loading='lazy' />
              </span>
              <span className={cl.rowText}>
                <span className={cl.rowTitle}>{episode.release.title}</span>
                <span className={cl.rowMeta}>
                  <span className={cl.badge}>Серия {episode.number}</span>
                </span>
              </span>
            </Link>
          ))}
        </Card>
      )}

      {today.length > 0 && (
        <Card title='Сегодня в эфире'>
          {today.map((entry) => (
            <Link
              key={`${entry.releaseId}-${entry.episodeNumber}`}
              to={`/anime/${entry.releaseId}`}
              className={cl.airRow}
            >
              <span className={cl.airTime}>{timeOf(entry.airAt)}</span>
              <span className={cl.rowText}>
                <span className={cl.rowTitle}>{entry.release.title}</span>
                <span className={cl.rowMeta}>Серия {entry.episodeNumber}</span>
              </span>
            </Link>
          ))}
        </Card>
      )}

      {genres.length > 0 && (
        <Card title='Жанры' link='/anime/catalog'>
          <div className={cl.chips}>
            {genres.map((genre) => (
              <Link key={genre.id} to={`/anime/catalog?genre=${genre.id}`} className={cl.chip}>
                {genre.name}
                <span className={cl.chipCount}>{genre.releasesCount}</span>
              </Link>
            ))}
          </div>
        </Card>
      )}
    </aside>
  )
}

/** На узком экране вместо колонки — лента постеров свежих серий над постами. */
export const FeedAnimeStrip = () => {
  const { newEpisodes, playback } = useFeedAnime()
  if (newEpisodes.length === 0) return null
  return (
    <section className={cl.strip} aria-label='Новые серии'>
      <div className={cl.cardHead}>
        <h3 className={cl.cardTitle}>Новые серии</h3>
        <Link to='/anime' className={cl.more}>
          Все
        </Link>
      </div>
      <div className={cl.stripRow}>
        {newEpisodes.map((episode) => (
          <Link
            key={episode.id}
            to={episodeHref(playback, episode.releaseId, episode.id)}
            className={cl.stripItem}
            title={episode.release.title}
          >
            <span className={cl.stripPoster}>
              <img src={imageUrl(episode.release.poster || episode.release.preview, 480)} alt='' loading='lazy' />
              <span className={cl.stripBadge}>{episode.number}</span>
            </span>
            <span className={cl.stripTitle}>{episode.release.title}</span>
          </Link>
        ))}
      </div>
    </section>
  )
}
