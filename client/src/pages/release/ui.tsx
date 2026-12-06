import { useQuery } from '@apollo/client'
import { useEffect, useMemo } from 'react'
import { Link, useParams } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { AnimeListControls } from '@/features/anime-list'
import { AnimeReviews } from '@/features/anime-reviews'
import Content from '@/shared/content'
import type { AnimeReleaseCardFragment } from '@/shared/graphql/gql/graphql'
import { ANIME_RELEASE, ANIME_WATCH_PROGRESS } from '@/shared/graphql/documents/anime'
import { useAnimePlayback } from '@/shared/lib/anime-playback'
import { imageUrl } from '@/shared/lib/image-source'
import { useDarkModeStore } from '@/shared/lib/theme'
import { formatDateTime, formatMediaTime, toTimestamp } from '@/shared/lib/time'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

const STATUS_LABEL: Record<string, string> = {
  ongoing: 'Онгоинг',
  completed: 'Завершён',
  announced: 'Анонс',
}

/** Постер: путь в хранилище (без расширения) или внешняя ссылка источника. */

const cardMeta = (release: AnimeReleaseCardFragment) => `${release.year} • ${release.type} • ${release.ageRating}`

/** Страница релиза: описание, серии и переход к просмотру. Каталог ведёт сюда, а не сразу в плеер. */
export const Release = () => {
  const { id } = useParams()
  const releaseId = Number(id)
  const validRelease = Number.isFinite(releaseId) && releaseId > 0
  const theme = useDarkModeStore((store) => store.theme)
  const userId = useRefreshStore((store) => store.refreshData.id)
  const playback = useAnimePlayback()

  const { data, loading, error } = useQuery(ANIME_RELEASE, {
    variables: { id: releaseId },
    skip: !validRelease,
  })
  const { data: progressData } = useQuery(ANIME_WATCH_PROGRESS, {
    variables: { releaseId },
    skip: !validRelease || !userId || !playback,
    fetchPolicy: 'cache-and-network',
  })
  const release = data?.animeRelease
  const progress = playback ? progressData?.animeWatchProgress : undefined

  // Похожие: общие жанры, сначала та же франшиза (считает сервер)
  const related = release?.similar ?? []

  // Серии приходят от новых к старым; на странице показываем по порядку
  const episodes = useMemo(
    () => [...(release?.episodes ?? [])].sort((a, b) => a.number - b.number),
    [release?.episodes],
  )

  useEffect(() => {
    if (release) document.title = `AniDale - ${release.title}`
  }, [release])

  if (!validRelease) {
    return (
      <Content wide>
        <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
          <Empty>Релиз не найден</Empty>
          <Link className={cl.back} to='/anime/catalog'>
            ← Вернуться в каталог
          </Link>
        </div>
      </Content>
    )
  }

  if (loading) {
    return (
      <Content wide>
        <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
          <Empty>Загружаем релиз…</Empty>
        </div>
      </Content>
    )
  }

  if (error || !release) {
    return (
      <Content wide>
        <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
          {error ? <FormError>{error.message}</FormError> : <Empty>Релиз не найден</Empty>}
          <Link className={cl.back} to='/anime/catalog'>
            ← Вернуться в каталог
          </Link>
        </div>
      </Content>
    )
  }

  const firstEpisode = episodes[0]
  const resumeEpisode = progress && !progress.completed ? progress.episode : undefined
  const startEpisode = resumeEpisode ?? firstEpisode
  const watchHref = startEpisode ? `/watch/${release.id}?episode=${startEpisode.id}` : `/watch/${release.id}`
  const percent =
    progress && progress.duration > 0 ? Math.min(100, Math.round((progress.position / progress.duration) * 100)) : 0

  return (
    <Content wide>
      <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
        <Link className={cl.back} to='/anime/catalog'>
          ← Все аниме
        </Link>

        <section className={cl.hero}>
          <div className={cl.posterBox}>
            {release.poster ? (
              <img src={imageUrl(release.poster, 960)} alt={release.title} />
            ) : (
              <span className={cl.noPoster}>{release.title.slice(0, 1)}</span>
            )}
            <span className={cl.status}>{STATUS_LABEL[release.status] ?? release.status}</span>
          </div>

          <div className={cl.info}>
            <h1 className={cl.title}>{release.title}</h1>
            {release.originalTitle && <p className={cl.original}>{release.originalTitle}</p>}

            <div className={cl.meta}>
              <span>{release.year}</span>
              <span>{release.season}</span>
              <span>{release.type}</span>
              <span className={cl.age}>{release.ageRating}</span>
              {release.score > 0 && <span className={cl.score}>★ {release.score.toFixed(1)}</span>}
              {release.episodesCount > 0 && <span>{release.episodesCount} серий</span>}
            </div>

            {release.genres.length > 0 && (
              <div className={cl.genres}>
                {release.genres.map((genre) => (
                  <span className={cl.genre} key={genre.id}>
                    {genre.name}
                  </span>
                ))}
              </div>
            )}

            {playback ? (
              <div className={cl.actions}>
                {episodes.length > 0 ? (
                  <Link className={cl.watch} to={watchHref}>
                    <span className={cl.playIcon} aria-hidden />
                    {resumeEpisode ? `Продолжить с эпизода ${resumeEpisode.number}` : 'Смотреть'}
                  </Link>
                ) : (
                  <span className={cl.watchDisabled}>Серий пока нет</span>
                )}
                {progress && progress.duration > 0 && (
                  <div className={cl.progress}>
                    <span className={cl.progressText}>
                      {progress.completed
                        ? 'Просмотрено'
                        : `${formatMediaTime(progress.position)} из ${formatMediaTime(progress.duration)}`}
                    </span>
                    <span className={cl.progressTrack} aria-hidden>
                      <span style={{ width: `${progress.completed ? 100 : percent}%` }} />
                    </span>
                  </div>
                )}
              </div>
            ) : null}

            <WatchLinks links={release.watchLinks} primary={!playback} />

            <AnimeListControls
              releaseId={release.id}
              signedIn={Boolean(userId)}
              status={release.myList?.status ?? ''}
              score={release.myList?.score ?? null}
              rating={release.rating}
            />

            {release.description && <p className={cl.description}>{release.description}</p>}

            {release.source && (
              <p className={cl.source}>
                Данные:{' '}
                {release.sourceUrl ? (
                  <a href={release.sourceUrl} target='_blank' rel='noopener noreferrer'>
                    {release.source}
                  </a>
                ) : (
                  release.source
                )}
              </p>
            )}

            {release.nextEpisode && (
              <div className={cl.next}>
                <span className={cl.nextLabel}>Следующая серия</span>
                <span>
                  Эпизод {release.nextEpisode.episodeNumber} — {formatDateTime(toTimestamp(release.nextEpisode.airAt))}
                </span>
              </div>
            )}
          </div>
        </section>

        <section className={cl.section}>
          <header className={cl.sectionHead}>
            <h2 className={cl.sectionTitle}>Серии</h2>
            {release.episodesCount > 0 && <span className={cl.sectionHint}>Всего {release.episodesCount}</span>}
          </header>

          {episodes.length === 0 && <Empty>Серий пока нет — они появятся после выхода эпизодов</Empty>}

          <div className={cl.episodes}>
            {episodes.map((episode) => {
              const active = progress?.episode.id === episode.id
              const body = (
                <>
                  <span className={cl.episodeNumber}>{episode.number}</span>
                  <span className={cl.episodeBody}>
                    <span className={cl.episodeTitle}>{episode.title || `Эпизод ${episode.number}`}</span>
                    <span className={cl.episodeMeta}>
                      {formatDateTime(toTimestamp(episode.publishedAt))}
                      {episode.duration ? ` • ${episode.duration}` : ''}
                      {playback && !episode.video ? ' • без видео' : ''}
                    </span>
                  </span>
                  {playback && (
                    <span className={`${cl.episodePlay} ${episode.video ? '' : cl.episodeNoVideo}`}>
                      {episode.video ? 'Смотреть' : 'Нет видео'}
                    </span>
                  )}
                </>
              )
              // Просмотр выключен — серия только строка списка, без перехода в плеер
              if (!playback) {
                return (
                  <div key={episode.id} className={`${cl.episode} ${cl.episodeStatic}`}>
                    {body}
                  </div>
                )
              }
              return (
                <Link
                  key={episode.id}
                  to={`/watch/${release.id}?episode=${episode.id}`}
                  className={`${cl.episode} ${active ? cl.episodeActive : ''}`}
                >
                  {body}
                </Link>
              )
            })}
          </div>
        </section>

        <AnimeReviews releaseId={release.id} />

        {related.length > 0 && (
          <section className={cl.section}>
            <header className={cl.sectionHead}>
              <h2 className={cl.sectionTitle}>Похожее</h2>
            </header>
            <div className={cl.related}>
              {related.map((item) => (
                <Link className={cl.relatedCard} to={`/anime/${item.id}`} key={item.id}>
                  <span className={cl.relatedPoster}>
                    {item.poster ? (
                      <img src={imageUrl(item.poster, 480)} alt={item.title} loading='lazy' />
                    ) : (
                      <span className={cl.noPoster}>{item.title.slice(0, 1)}</span>
                    )}
                  </span>
                  <span className={cl.relatedTitle}>{item.title}</span>
                  <span className={cl.relatedMeta}>{cardMeta(item)}</span>
                </Link>
              ))}
            </div>
          </section>
        )}
      </div>
    </Content>
  )
}

type WatchLink = { title: string; url: string }

/**
 * «Где смотреть»: кнопки на легальные площадки, в том числе партнёрские. primary — главные кнопки
 * страницы (когда своего плеера нет): первая ссылка выделена. rel="sponsored" — так поисковики
 * понимают партнёрские ссылки; партнёрская программа узнаёт зрителя по меткам в самой ссылке.
 */
const WatchLinks = ({ links, primary }: { links: WatchLink[]; primary: boolean }) => {
  if (links.length === 0) {
    return primary ? (
      <div className={cl.where}>
        <span className={cl.whereLabel}>Где смотреть</span>
        <span className={cl.watchDisabled}>Ссылок на просмотр пока нет</span>
      </div>
    ) : null
  }
  return (
    <div className={cl.where}>
      <span className={cl.whereLabel}>Где смотреть</span>
      <div className={cl.whereLinks}>
        {links.map((link, i) => (
          <a
            key={`${link.url}-${i}`}
            className={primary && i === 0 ? cl.watch : cl.whereLink}
            href={link.url}
            target='_blank'
            rel='noopener noreferrer sponsored'
          >
            {primary && i === 0 && <span className={cl.playIcon} aria-hidden />}
            {link.title}
            <span className={cl.whereArrow} aria-hidden>
              ↗
            </span>
          </a>
        ))}
      </div>
    </div>
  )
}
