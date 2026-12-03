import { useMutation, useQuery } from '@apollo/client'
import { useCallback, useEffect, useMemo, useRef } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'

import { VideoPlayer, usePlayerStore } from '@/entities/player'
import { useRefreshStore } from '@/entities/session'
import { EpisodeComments } from '@/features/episode-comments'
import { WatchPartyPanel } from '@/features/watch-party'
import { storageUrl } from '@/shared/config'
import Content from '@/shared/content'
import { ANIME_PLAYBACK, ANIME_RELEASE, ANIME_WATCH_PROGRESS, SAVE_ANIME_WATCH_PROGRESS } from '@/shared/graphql/documents/anime'
import { imageUrl } from '@/shared/lib/image-source'
import { useDarkModeStore } from '@/shared/lib/theme'
import { formatDateTime, formatMediaTime, toTimestamp } from '@/shared/lib/time'
import { pickEpisodeSource } from '@/shared/lib/video-source'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

/**
 * Просмотр выключен на сервере (ANIME_PLAYBACK) — плеера нет, ведём на страницу релиза с кнопками
 * «Где смотреть». Так продолжают работать старые ссылки: из уведомлений, поиска и закладок.
 */
export const Watch = () => {
  const { id } = useParams()
  const { data, loading } = useQuery(ANIME_PLAYBACK, { fetchPolicy: 'cache-first' })
  if (loading && !data) return null
  if (data?.animePlayback !== true) return <Navigate to={Number(id) > 0 ? `/anime/${Number(id)}` : '/anime'} replace />
  return <WatchPlayer />
}

/** Страница просмотра: плеер выбранной серии и список всех вышедших серий релиза. */
const WatchPlayer = () => {
  const { id } = useParams()
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const releaseId = Number(id)
  const theme = useDarkModeStore((store) => store.theme)
  const userId = useRefreshStore((store) => store.refreshData.id)
  const playerDuration = usePlayerStore((store) => store.duration)
  const validRelease = Number.isFinite(releaseId) && releaseId > 0

  const { data, loading, error } = useQuery(ANIME_RELEASE, {
    variables: { id: releaseId },
    skip: !validRelease,
  })
  // Прогресс нужен только вошедшему: у гостя сервер вернёт пустой ответ
  const { data: progressData } = useQuery(ANIME_WATCH_PROGRESS, {
    variables: { releaseId },
    skip: !validRelease || !userId,
    fetchPolicy: 'cache-and-network',
  })
  const savedProgress = progressData?.animeWatchProgress
  const release = data?.animeRelease

  // Список серий приходит от новых к старым; для переходов «назад/вперёд» нужен порядок показа
  const episodes = useMemo(
    () => [...(release?.episodes ?? [])].sort((a, b) => a.number - b.number),
    [release?.episodes],
  )

  // Серия выбирается ссылкой (?episode=); иначе продолжаем сохранённую, иначе последнюю вышедшую
  const requested = Number(params.get('episode'))
  const savedIndex = episodes.findIndex((item) => item.id === savedProgress?.episode.id)
  const resumeEpisode =
    savedIndex >= 0
      ? savedProgress?.completed
        ? episodes[savedIndex + 1] ?? episodes[savedIndex]
        : episodes[savedIndex]
      : undefined
  const episode = episodes.find((item) => item.id === requested) ?? resumeEpisode ?? episodes[episodes.length - 1]
  const index = episodes.findIndex((item) => item.id === episode?.id)
  const previous = index > 0 ? episodes[index - 1] : undefined
  const following = index >= 0 && index < episodes.length - 1 ? episodes[index + 1] : undefined
  // Код комнаты совместного просмотра живёт в ссылке: её можно переслать другу
  const partyCode = params.get('party') ?? ''
  const setPartyCode = (code: string) => {
    const next = new URLSearchParams(params)
    if (code) next.set('party', code)
    else next.delete('party')
    setParams(next, { replace: true })
  }
  const openEpisodeById = (targetId: number) =>
    navigate(`/watch/${releaseId}?episode=${targetId}${partyCode ? `&party=${partyCode}` : ''}`)
  const openEpisode = (target?: typeof episode) => {
    if (target) openEpisodeById(target.id)
  }

  // С какой секунды начинать: сохранённая позиция этой же серии, если она не досмотрена
  const resumeAt =
    savedProgress && !savedProgress.completed && savedProgress.episode.id === episode?.id && savedProgress.position > 3
      ? savedProgress.position
      : 0

  // Прогресс сохраняем не чаще раза на 10 секунд движения, чтобы не заваливать сервер запросами
  const [saveProgress] = useMutation(SAVE_ANIME_WATCH_PROGRESS)
  const lastSaved = useRef(0)
  const episodeId = episode?.id
  useEffect(() => {
    lastSaved.current = 0
  }, [episodeId])

  const persistProgress = useCallback(
    (position: number, total: number, force = false) => {
      if (!userId || !episodeId || !Number.isFinite(position)) return
      if (!force && Math.abs(position - lastSaved.current) < 10) return
      lastSaved.current = position
      void saveProgress({
        variables: {
          input: {
            releaseId,
            episodeId,
            position: Math.round(position),
            duration: Math.round(total || 0),
          },
        },
      }).catch(() => {
        // Потеря позиции не должна мешать просмотру
      })
    },
    [episodeId, releaseId, saveProgress, userId],
  )

  const handleEnded = () => {
    persistProgress(playerDuration, playerDuration, true)
  }

  useEffect(() => {
    if (!release) return
    document.title = `AniDale - ${release.title}`
  }, [release])

  if (!validRelease) return <NotFoundRelease />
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
          <Link className={cl.back} to='/anime'>
            ← Вернуться в каталог
          </Link>
        </div>
      </Content>
    )
  }

  const title = episode
    ? `${release.title} — Эпизод ${episode.number}${
        episode.title && episode.title !== `Эпизод ${episode.number}` ? `: ${episode.title}` : ''
      }`
    : release.title

  return (
    <Content wide>
      <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
        <Link className={cl.back} to={`/anime/${releaseId}`}>
          ← Страница релиза
        </Link>

        {episode ? (
          <>
            {resumeAt > 0 && (
              <p className={cl.resume}>Продолжаем с {formatMediaTime(resumeAt)} — серия откроется с места остановки</p>
            )}
            <VideoPlayer
              key={episode.id}
              title={title}
              src={
                episode.video
                  ? storageUrl(pickEpisodeSource({ file: episode.video, fileAv1: episode.videoAv1, hls: episode.hls }))
                  : ''
              }
              description={episode.description || release.description}
              startAt={resumeAt}
              onProgressSave={persistProgress}
              onEnded={handleEnded}
              onNext={following ? () => openEpisode(following) : undefined}
              marks={episode}
            />
            <WatchPartyPanel
              releaseId={releaseId}
              episodeId={episode.id}
              code={partyCode}
              setCode={setPartyCode}
              openEpisode={openEpisodeById}
            />
            <div className={cl.episodeNav}>
              <button
                type='button'
                className={cl.episodeNavButton}
                disabled={!previous}
                onClick={() => openEpisode(previous)}
              >
                ← Предыдущая
              </button>
              <span className={cl.episodeNavInfo}>
                Эпизод {episode.number}
                {episodes.length > 1 ? ` из ${episodes.length}` : ''}
              </span>
              <button
                type='button'
                className={cl.episodeNavButton}
                disabled={!following}
                onClick={() => openEpisode(following)}
              >
                Следующая →
              </button>
            </div>
          </>
        ) : (
          <div className={cl.hero}>
            <img src={imageUrl(release.poster, 480)} alt='' />
            <div>
              <h1 className={cl.heroTitle}>{release.title}</h1>
              <p className={cl.heroText}>{release.description}</p>
              <Empty>Серий пока нет — они появятся после выхода эпизодов</Empty>
            </div>
          </div>
        )}

        <div className={cl.meta}>
          <span>{release.year}</span>
          <span>{release.season}</span>
          <span>{release.type}</span>
          <span className={cl.age}>{release.ageRating}</span>
          {release.genres.map((genre) => (
            <span className={cl.genre} key={genre.id}>
              {genre.name}
            </span>
          ))}
        </div>

        {release.nextEpisode && (
          <div className={cl.next}>
            <span className={cl.nextLabel}>Следующая серия</span>
            <span>
              Эпизод {release.nextEpisode.episodeNumber} — {formatDateTime(toTimestamp(release.nextEpisode.airAt))}
            </span>
          </div>
        )}

        {release.episodes.length > 0 && (
          <section className={cl.section}>
            <h2 className={cl.sectionTitle}>Серии</h2>
            <div className={cl.episodes}>
              {release.episodes.map((item) => (
                <Link
                  key={item.id}
                  to={`/watch/${release.id}?episode=${item.id}${partyCode ? `&party=${partyCode}` : ''}`}
                  className={`${cl.episode} ${item.id === episode?.id ? cl.episodeActive : ''}`}
                >
                  <span className={cl.episodeNumber}>{item.number}</span>
                  <span className={cl.episodeBody}>
                    <span className={cl.episodeTitle}>{item.title || `Эпизод ${item.number}`}</span>
                    <span className={cl.episodeMeta}>
                      {formatDateTime(toTimestamp(item.publishedAt))}
                      {item.duration ? ` • ${item.duration}` : ''}
                      {!item.video ? ' • без видео' : ''}
                    </span>
                  </span>
                </Link>
              ))}
            </div>
          </section>
        )}

        {episode && (
          <EpisodeComments episodeId={episode.id} episodeNumber={episode.number} total={episode.commentsCount} />
        )}
      </div>
    </Content>
  )
}

const NotFoundRelease = () => (
  <Content wide>
    <div className={cl.page}>
      <Empty>Релиз не найден</Empty>
      <Link className={cl.back} to='/anime'>
        ← Вернуться в каталог
      </Link>
    </div>
  </Content>
)
