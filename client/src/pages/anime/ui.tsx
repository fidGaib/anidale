import { useQuery } from '@apollo/client'
import { PropsWithChildren, ReactNode, useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import Content from '@/shared/content'
import type {
  AnimeEpisodeFieldsFragment,
  AnimeReleaseCardFragment,
  AnimeScheduleFieldsFragment,
} from '@/shared/graphql/gql/graphql'
import { ANIME_CONTINUE_WATCHING, ANIME_HOME } from '@/shared/graphql/documents/anime'
import { episodeHref, useAnimePlayback } from '@/shared/lib/anime-playback'
import { imageUrl } from '@/shared/lib/image-source'
import { useDarkModeStore } from '@/shared/lib/theme'
import { formatMediaTime } from '@/shared/lib/time'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

const PAGE_NAV = [
  { href: '#new-episodes', label: 'Новые эпизоды' },
  { href: '#schedule', label: 'Расписание' },
  { href: '#videos', label: 'Видео' },
  { href: '#franchises', label: 'Франшизы' },
  { href: '#genres', label: 'Жанры' },
]

type ScheduleDay = 'yesterday' | 'today' | 'tomorrow'

const SCHEDULE_DAYS: Array<{ id: ScheduleDay; label: string }> = [
  { id: 'yesterday', label: 'Вчера' },
  { id: 'today', label: 'Сегодня' },
  { id: 'tomorrow', label: 'Завтра' },
]

/** Сколько релизов крутится в баннере наверху. */
const HERO_LIMIT = 6
/** Пауза между слайдами баннера. */
const HERO_INTERVAL = 7000

/** Начало суток в местном времени: по нему раскладываем расписание на три дня. */
const startOfDay = (value: Date | number) => {
  const date = new Date(value)
  date.setHours(0, 0, 0, 0)
  return date.getTime()
}

/** Промежуток расписания: вчера, сегодня и завтра целиком. */
const scheduleRange = () => {
  const from = new Date()
  from.setDate(from.getDate() - 1)
  from.setHours(0, 0, 0, 0)
  const to = new Date()
  to.setDate(to.getDate() + 1)
  to.setHours(23, 59, 59, 999)
  return { from: from.getTime(), to: to.getTime() }
}

/** Превью серии: кадр, затем превью релиза, затем постер. */
const episodeImage = (episode: AnimeEpisodeFieldsFragment) =>
  imageUrl(episode.preview || episode.release.preview || episode.release.poster, 960)

const releaseMeta = (release: AnimeReleaseCardFragment) =>
  [release.year, release.season, release.type, release.ageRating, release.score > 0 ? `★ ${release.score.toFixed(1)}` : '']
    .filter(Boolean)
    .join(' • ')

const genreList = (release: AnimeReleaseCardFragment, limit = 3) =>
  release.genres
    .slice(0, limit)
    .map((genre) => genre.name)
    .join(' • ')

/** «1 релиз», «3 релиза», «12 релизов». */
const plural = (count: number, one: string, few: string, many: string) => {
  const mod10 = count % 10
  const mod100 = count % 100
  if (mod10 === 1 && mod100 !== 11) return `${count} ${one}`
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${count} ${few}`
  return `${count} ${many}`
}

const timeOf = (value: number | string) =>
  new Date(value).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })

const emptyDay = () =>
  ({ yesterday: [], today: [], tomorrow: [] } as Record<ScheduleDay, AnimeScheduleFieldsFragment[]>)

/** Страница каталога аниме: баннер, новые эпизоды, расписание, видео, франшизы и жанры. */
export const Anime = () => {
  const theme = useDarkModeStore((store) => store.theme)
  const isAdmin = useRefreshStore((store) => store.refreshData.isAdmin)
  const userId = useRefreshStore((store) => store.refreshData.id)
  const playback = useAnimePlayback()
  const [day, setDay] = useState<ScheduleDay>('today')
  const [range] = useState(scheduleRange)
  const { data, loading, error } = useQuery(ANIME_HOME, {
    variables: { from: range.from, to: range.to },
  })
  // «Продолжить просмотр» есть только у вошедших: гостю запрос не нужен
  const { data: progressData } = useQuery(ANIME_CONTINUE_WATCHING, {
    variables: { limit: 8 },
    skip: !userId || !playback,
    fetchPolicy: 'cache-and-network',
  })
  const continueWatching = progressData?.animeContinueWatching ?? []

  const home = data?.animeHome
  const schedule = useMemo(() => {
    const groups = emptyDay()
    const today = startOfDay(Date.now())
    for (const entry of home?.schedule ?? []) {
      const diff = Math.round((startOfDay(entry.airAt) - today) / 86_400_000)
      if (diff === -1) groups.yesterday.push(entry)
      else if (diff === 0) groups.today.push(entry)
      else if (diff === 1) groups.tomorrow.push(entry)
    }
    return groups
  }, [home?.schedule])

  // В баннер идут релизы со свежими сериями, потом — из расписания, каждый по одному разу
  const featured = useMemo(() => {
    const seen = new Set<number>()
    const releases: AnimeReleaseCardFragment[] = []
    const candidates = [
      ...(home?.newEpisodes.map((episode) => episode.release) ?? []),
      ...(home?.schedule.map((entry) => entry.release) ?? []),
    ]
    for (const release of candidates) {
      if (seen.has(release.id) || !(release.preview || release.poster)) continue
      seen.add(release.id)
      releases.push(release)
      if (releases.length === HERO_LIMIT) break
    }
    return releases
  }, [home])

  return (
    <Content wide>
      <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
        <nav className={cl.nav} aria-label='Разделы каталога'>
          <Link to='/anime/catalog' className={`${cl.navLink} ${cl.navLinkActive}`}>
            Все аниме
          </Link>
          {PAGE_NAV.filter((item) => playback || item.href !== '#videos').map((item) => (
            <a key={item.href} href={item.href} className={cl.navLink}>
              {item.label}
            </a>
          ))}
          {isAdmin && (
            <Link to='/admin/anime' className={`${cl.navLink} ${cl.navAdmin}`}>
              Управление каталогом
            </Link>
          )}
        </nav>

        {error && <FormError>{error.message}</FormError>}
        {loading && !home && <div className={cl.heroSkeleton} aria-label='Загружаем каталог…' />}

        {home && (
          <>
            {featured.length > 0 && <Hero releases={featured} playback={playback} />}

            {playback && continueWatching.length > 0 && (
              <Section id='continue' title='Продолжить просмотр' subtitle='Серии, на которых вы остановились'>
                <div className={cl.wideGrid}>
                  {continueWatching.map((item) => {
                    const percent =
                      item.duration > 0 ? Math.min(100, Math.round((item.position / item.duration) * 100)) : 0
                    return (
                      <Link
                        to={`/watch/${item.release.id}?episode=${item.episode.id}`}
                        className={cl.wideCard}
                        key={item.release.id}
                      >
                        <span className={cl.wideThumb}>
                          <img
                            src={imageUrl(item.episode.preview || item.release.preview || item.release.poster, 960)}
                            alt=''
                            loading='lazy'
                          />
                          <span className={cl.badge}>Эпизод {item.episode.number}</span>
                          <span className={cl.progress} aria-hidden>
                            <span style={{ width: `${item.completed ? 100 : percent}%` }} />
                          </span>
                        </span>
                        <span className={cl.wideBody}>
                          <span className={cl.cardTitle}>{item.release.title}</span>
                          <span className={cl.cardMeta}>
                            {item.completed
                              ? 'Просмотрено'
                              : `${formatMediaTime(item.position)} из ${formatMediaTime(item.duration)}`}
                          </span>
                        </span>
                      </Link>
                    )
                  })}
                </div>
              </Section>
            )}

            <Section
              id='new-episodes'
              title='Новые эпизоды'
              subtitle='Свежие серии, которые только что вышли'
              more='/anime/catalog'
            >
              {home.newEpisodes.length === 0 ? (
                <Empty>Пока нет вышедших эпизодов</Empty>
              ) : (
                <div className={cl.posters}>
                  {home.newEpisodes.map((episode) => (
                    <Link
                      to={episodeHref(playback, episode.releaseId, episode.id)}
                      className={cl.posterCard}
                      key={episode.id}
                      title={episode.release.title}
                    >
                      <span className={cl.poster}>
                        <img
                          src={imageUrl(episode.release.poster || episode.release.preview, 480)}
                          alt={episode.release.title}
                          loading='lazy'
                        />
                        <span className={cl.badge}>Эпизод {episode.number}</span>
                      </span>
                      <span className={cl.posterTitle}>{episode.release.title}</span>
                      <span className={cl.posterMeta}>{releaseMeta(episode.release)}</span>
                    </Link>
                  ))}
                </div>
              )}
            </Section>

            <div className={cl.promoRow}>
              <div className={cl.promo}>
                <span className={cl.promoMark} aria-hidden>
                  ▶
                </span>
                <div className={cl.promoText}>
                  <h2 className={cl.promoTitle}>Смотрите аниме на AniDale</h2>
                  <p className={cl.promoSubtitle}>
                    Новые серии по расписанию, без рекламы. Сайт запомнит, где вы остановились, — продолжите с того же
                    места на любом устройстве.
                  </p>
                  <a className={cl.button} href='#schedule'>
                    Расписание серий
                  </a>
                </div>
              </div>
              <Link to='/anime/catalog' className={cl.promoCatalog}>
                <span className={cl.promoCatalogTitle}>Весь каталог</span>
                <span className={cl.promoCatalogText}>Поиск по названию, жанру и году</span>
                <span className={cl.promoCatalogArrow} aria-hidden>
                  →
                </span>
              </Link>
            </div>

            <Section
              id='schedule'
              title='Расписание релизов'
              subtitle='Когда выходят следующие серии'
              aside={
                <div className={cl.tabs} role='tablist' aria-label='День показа'>
                  {SCHEDULE_DAYS.map((tab) => (
                    <button
                      key={tab.id}
                      type='button'
                      role='tab'
                      aria-selected={day === tab.id}
                      className={`${cl.tab} ${day === tab.id ? cl.tabActive : ''}`}
                      onClick={() => setDay(tab.id)}
                    >
                      {tab.label}
                    </button>
                  ))}
                </div>
              }
            >
              {schedule[day].length === 0 ? (
                <Empty>На этот день ничего не запланировано</Empty>
              ) : (
                <div className={cl.schedule}>
                  {schedule[day].map((entry) => (
                    <Link to={`/anime/${entry.releaseId}`} className={cl.scheduleCard} key={entry.id}>
                      <span className={cl.scheduleName}>{entry.release.title}</span>
                      <span className={cl.scheduleEpisode}>Эпизод {entry.episodeNumber}</span>
                      <span className={cl.scheduleMeta}>{releaseMeta(entry.release)}</span>
                      {entry.release.genres.length > 0 && (
                        <span className={cl.scheduleMeta}>{genreList(entry.release)}</span>
                      )}
                      <span className={cl.scheduleFoot}>
                        <span className={cl.smallButton}>
                          <span className={cl.playGlyph} aria-hidden />
                          {entry.release.latestEpisode ? 'Смотреть' : 'О релизе'}
                        </span>
                        <span className={cl.scheduleTime}>{timeOf(entry.airAt)}</span>
                      </span>
                    </Link>
                  ))}
                </div>
              )}
            </Section>

            {playback && (
              <Section id='videos' title='Последние видео' subtitle='Серии, которые можно посмотреть прямо сейчас'>
                {home.videos.length === 0 ? (
                  <Empty>Пока нет серий с видео</Empty>
                ) : (
                  <div className={cl.wideGrid}>
                    {home.videos.map((episode) => (
                      <Link
                        to={`/watch/${episode.releaseId}?episode=${episode.id}`}
                        className={cl.wideCard}
                        key={episode.id}
                      >
                        <span className={cl.wideThumb}>
                          <img src={episodeImage(episode)} alt='' loading='lazy' />
                          {episode.duration && <span className={cl.duration}>{episode.duration}</span>}
                        </span>
                        <span className={cl.wideBody}>
                          <span className={cl.cardTitle}>
                            {episode.release.title} — Эпизод {episode.number}
                          </span>
                          <span className={cl.cardMeta}>{episode.title || releaseMeta(episode.release)}</span>
                          <span className={cl.smallButton}>
                            <span className={cl.playGlyph} aria-hidden />
                            Смотреть
                          </span>
                        </span>
                      </Link>
                    ))}
                  </div>
                )}
              </Section>
            )}

            <Section id='franchises' title='Франшизы' subtitle='Сериалы с продолжениями, собранные вместе'>
              {home.franchises.length === 0 ? (
                <Empty>Франшизы появятся, когда у релизов будет общее название</Empty>
              ) : (
                <div className={cl.franchises}>
                  {home.franchises.map((franchise) => (
                    <Link
                      to={`/anime/catalog?q=${encodeURIComponent(franchise.name)}`}
                      className={cl.franchiseCard}
                      key={franchise.name}
                    >
                      <span className={cl.franchiseImage}>
                        {franchise.poster && <img src={imageUrl(franchise.poster, 480)} alt='' loading='lazy' />}
                      </span>
                      <span className={cl.franchiseBody}>
                        <span className={cl.franchiseTitle}>{franchise.name}</span>
                        <span className={cl.franchiseMeta}>
                          <span>
                            {franchise.firstYear === franchise.lastYear
                              ? franchise.firstYear
                              : `${franchise.firstYear} — ${franchise.lastYear}`}
                          </span>
                          <span>
                            {plural(franchise.releasesCount, 'релиз', 'релиза', 'релизов')} •{' '}
                            {plural(franchise.episodesCount, 'эпизод', 'эпизода', 'эпизодов')}
                          </span>
                        </span>
                      </span>
                    </Link>
                  ))}
                </div>
              )}
            </Section>

            <Section id='genres' title='Жанры' subtitle='Выберите настроение на вечер' more='/anime/catalog'>
              {home.genres.length === 0 ? (
                <Empty>Жанры появятся вместе с первыми релизами</Empty>
              ) : (
                <div className={cl.genres}>
                  {home.genres.map((genre) => (
                    <Link to={`/anime/catalog?genre=${genre.id}`} className={cl.genre} key={genre.id}>
                      {genre.poster ? (
                        <img src={imageUrl(genre.poster, 480)} alt='' loading='lazy' />
                      ) : (
                        <span className={cl.genreLetter} aria-hidden>
                          {genre.name.slice(0, 1)}
                        </span>
                      )}
                      <span className={cl.genreBody}>
                        <span className={cl.genreName}>{genre.name}</span>
                        <span className={cl.genreCount}>
                          {plural(genre.releasesCount, 'релиз', 'релиза', 'релизов')}
                        </span>
                      </span>
                    </Link>
                  ))}
                </div>
              )}
            </Section>
          </>
        )}
      </div>
    </Content>
  )
}

/** Большой баннер наверху: релизы со свежими сериями, листаются сами и стрелками. */
const Hero = ({ releases, playback }: { releases: AnimeReleaseCardFragment[]; playback: boolean }) => {
  const [index, setIndex] = useState(0)
  const [paused, setPaused] = useState(false)
  const count = releases.length
  const current = releases[Math.min(index, count - 1)]

  useEffect(() => {
    if (paused || count < 2) return
    // Кто просил меньше движения на экране, листает сам
    if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
    const timer = setTimeout(() => setIndex((value) => (value + 1) % count), HERO_INTERVAL)
    return () => clearTimeout(timer)
  }, [index, paused, count])

  const go = (step: number) => setIndex((value) => (value + step + count) % count)
  const watchHref = episodeHref(playback, current.id, current.latestEpisode?.id)

  return (
    <section
      className={cl.hero}
      aria-roledescription='карусель'
      aria-label='Популярное сейчас'
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
    >
      {releases.map((release, position) => (
        <img
          key={release.id}
          className={`${cl.heroImage} ${position === index ? cl.heroImageActive : ''}`}
          src={imageUrl(release.preview || release.poster)}
          alt=''
          loading={position === 0 ? 'eager' : 'lazy'}
        />
      ))}
      <div className={cl.heroBody} key={current.id}>
        {current.latestEpisode && <span className={cl.heroEpisode}>Эпизод {current.latestEpisode.number}</span>}
        <h2 className={cl.heroTitle}>{current.title}</h2>
        {current.originalTitle && <p className={cl.heroOriginal}>{current.originalTitle}</p>}
        <p className={cl.heroMeta}>
          {releaseMeta(current)}
          {current.genres.length > 0 && ` • ${genreList(current)}`}
        </p>
        {current.description && <p className={cl.heroDescription}>{current.description}</p>}
        <div className={cl.heroActions}>
          {playback ? (
            <>
              <Link to={watchHref} className={cl.button}>
                <span className={cl.playGlyph} aria-hidden />
                Смотреть
              </Link>
              <Link to={`/anime/${current.id}`} className={cl.ghostButton}>
                О релизе
              </Link>
            </>
          ) : (
            <Link to={`/anime/${current.id}`} className={cl.button}>
              Где смотреть
            </Link>
          )}
        </div>
      </div>

      {count > 1 && (
        <>
          <div className={cl.heroArrows}>
            <button type='button' className={cl.arrow} onClick={() => go(-1)} aria-label='Предыдущий релиз'>
              ‹
            </button>
            <button type='button' className={cl.arrow} onClick={() => go(1)} aria-label='Следующий релиз'>
              ›
            </button>
          </div>
          <div className={cl.heroDots}>
            {releases.map((release, position) => (
              <button
                key={release.id}
                type='button'
                className={`${cl.dot} ${position === index ? cl.dotActive : ''}`}
                aria-label={`Показать «${release.title}»`}
                aria-current={position === index}
                onClick={() => setIndex(position)}
              />
            ))}
          </div>
        </>
      )}
    </section>
  )
}

type SectionProps = PropsWithChildren<{
  id: string
  title: string
  subtitle?: string
  /** Ссылка со стрелки рядом с заголовком. */
  more?: string
  /** Элемент справа от заголовка, например переключатель дней. */
  aside?: ReactNode
}>

const Section = ({ id, title, subtitle, more, aside, children }: SectionProps) => (
  <section className={cl.section} id={id}>
    <header className={cl.sectionHead}>
      <div>
        <h2 className={cl.sectionTitle}>
          {more ? (
            <Link to={more} className={cl.sectionLink}>
              {title}
              <span className={cl.chevron} aria-hidden>
                ›
              </span>
            </Link>
          ) : (
            title
          )}
        </h2>
        {subtitle && <p className={cl.sectionSubtitle}>{subtitle}</p>}
      </div>
      {aside}
    </header>
    {children}
  </section>
)
