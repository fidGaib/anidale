import { useMutation, useQuery } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import Content from '@/shared/content'
import type { AnimeReleaseCardFragment, AnimeScheduleFieldsFragment } from '@/shared/graphql/gql/graphql'
import { ADMIN_ANIME_GENRES, ADMIN_ANIME_RELEASES, ADMIN_ANIME_SCHEDULE, DELETE_ANIME_GENRE, DELETE_ANIME_RELEASE, DELETE_ANIME_SCHEDULE } from '@/shared/graphql/documents/anime'
import { OPEN_REPORTS_COUNT } from '@/shared/graphql/documents/posts'
import { imageUrl } from '@/shared/lib/image-source'
import { useDarkModeStore } from '@/shared/lib/theme'
import { formatDateTime, toTimestamp } from '@/shared/lib/time'
import { Btn } from '@/shared/ui/btn'
import { Empty, FormError } from '@/shared/ui/notice'

import { EpisodesDialog } from './episodes-dialog'
import { ReleaseForm } from './release-form'
import { ReportsPanel } from './reports'
import { ScheduleForm } from './schedule-form'
import cl from './ui.module.css'
import { WatchLinksForm } from './watch-links-form'

type Tab = 'releases' | 'schedule' | 'genres' | 'reports'

const TABS: Array<{ id: Tab; label: string }> = [
  { id: 'releases', label: 'Релизы' },
  { id: 'schedule', label: 'Расписание' },
  { id: 'genres', label: 'Жанры' },
  { id: 'reports', label: 'Жалобы' },
]

const statusLabel = (status: string) =>
  status === 'completed' ? 'Завершён' : status === 'announced' ? 'Анонсирован' : 'Выходит'

/** Админка каталога аниме: релизы, серии, расписание и жанры. */
export const AnimeAdmin = () => {
  const theme = useDarkModeStore((store) => store.theme)
  const isAdmin = useRefreshStore((store) => store.refreshData.isAdmin)
  const [tab, setTab] = useState<Tab>('releases')
  const [search, setSearch] = useState('')
  const [releaseForm, setReleaseForm] = useState<AnimeReleaseCardFragment | 'new' | null>(null)
  const [episodesOf, setEpisodesOf] = useState<{ release: AnimeReleaseCardFragment; upload: boolean } | null>(null)
  const [linksOf, setLinksOf] = useState<AnimeReleaseCardFragment | null>(null)
  const [scheduleForm, setScheduleForm] = useState<{ entry?: AnimeScheduleFieldsFragment; releaseId?: number } | null>(
    null,
  )

  const releases = useQuery(ADMIN_ANIME_RELEASES, {
    variables: { search: search.trim() || null, limit: 100 },
    skip: !isAdmin,
  })
  const schedule = useQuery(ADMIN_ANIME_SCHEDULE, { variables: { limit: 200 }, skip: !isAdmin })
  const genres = useQuery(ADMIN_ANIME_GENRES, { skip: !isAdmin })
  const openReports = useQuery(OPEN_REPORTS_COUNT, { skip: !isAdmin, pollInterval: 60_000 })
  const reportsCount = openReports.data?.openReportsCount ?? 0

  const [deleteRelease] = useMutation(DELETE_ANIME_RELEASE)
  const [deleteSchedule] = useMutation(DELETE_ANIME_SCHEDULE)
  const [deleteGenre] = useMutation(DELETE_ANIME_GENRE)

  if (!isAdmin) {
    return (
      <Content wide>
        <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
          <Empty>Раздел доступен только администратору сайта.</Empty>
          <Link className={cl.back} to='/anime'>
            ← Каталог аниме
          </Link>
        </div>
      </Content>
    )
  }

  const releaseList = releases.data?.adminAnimeReleases ?? []
  const scheduleList = schedule.data?.adminAnimeSchedule ?? []
  const genreList = genres.data?.adminAnimeGenres ?? []

  const refreshAll = async () => {
    await Promise.all([releases.refetch(), schedule.refetch(), genres.refetch()])
  }

  const removeRelease = async (release: AnimeReleaseCardFragment) => {
    if (
      !window.confirm(`Удалить «${release.title}»? Вместе с релизом удалятся все серии, расписание, постер и видео.`)
    ) {
      return
    }
    await deleteRelease({ variables: { id: release.id } })
    await refreshAll()
  }

  const removeSchedule = async (entry: AnimeScheduleFieldsFragment) => {
    if (!window.confirm(`Убрать из расписания: «${entry.release.title}», серия ${entry.episodeNumber}?`)) return
    await deleteSchedule({ variables: { id: entry.id } })
    await Promise.all([releases.refetch(), schedule.refetch()])
  }

  const removeGenre = async (id: number, name: string) => {
    if (!window.confirm(`Удалить жанр «${name}»?`)) return
    await deleteGenre({ variables: { id } })
    await genres.refetch()
  }

  /** После создания релиза сразу предлагаем загрузить серии: это самый частый следующий шаг. */
  const handleReleaseSaved = (saved: AnimeReleaseCardFragment) => {
    void refreshAll()
    if (releaseForm === 'new') setEpisodesOf({ release: saved, upload: true })
  }

  return (
    <Content wide>
      <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
        <Link className={cl.back} to='/anime'>
          ← Каталог аниме
        </Link>

        <header className={cl.head}>
          <div>
            <h1 className={cl.title}>Управление сайтом</h1>
            <p className={cl.subtitle}>
              Релизы, серии, расписание выхода, жанры и жалобы на посты. Черновики видны только здесь.
            </p>
          </div>
          {tab === 'releases' && (
            <Btn variant='primary' onClick={() => setReleaseForm('new')}>
              Добавить релиз
            </Btn>
          )}
          {tab === 'schedule' && (
            <Btn variant='primary' onClick={() => setScheduleForm({})}>
              Запланировать серию
            </Btn>
          )}
        </header>

        <nav className={cl.tabs} aria-label='Разделы админки'>
          {TABS.map((item) => (
            <button
              key={item.id}
              type='button'
              className={`${cl.tab} ${tab === item.id ? cl.tabActive : ''}`}
              onClick={() => setTab(item.id)}
            >
              {item.label}
              {item.id === 'reports' && reportsCount > 0 && <span className={cl.tabBadge}>{reportsCount}</span>}
            </button>
          ))}
        </nav>

        {tab === 'releases' && (
          <section className={cl.panel}>
            <div className={cl.banner}>
              <b>Видео серий загружается в «Серии и видео».</b>
              <span>
                Нажмите эту кнопку у релиза (или «Загрузить видео», если релиза ещё нет), выберите сразу несколько
                файлов — серии создадутся с номерами по порядку.
              </span>
            </div>
            <input
              className={cl.search}
              placeholder='Поиск по названию'
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <FormError>{releases.error?.message}</FormError>
            {releases.loading && releaseList.length === 0 && <Empty>Загружаем релизы…</Empty>}
            {!releases.loading && releaseList.length === 0 && <Empty>Релизов пока нет</Empty>}
            <div className={cl.releases}>
              {releaseList.map((release) => (
                <article className={cl.release} key={release.id}>
                  {release.poster ? (
                    <img className={cl.poster} src={imageUrl(release.poster, 480)} alt='' loading='lazy' />
                  ) : (
                    <span className={cl.poster} />
                  )}
                  <div className={cl.releaseBody}>
                    <div className={cl.releaseHead}>
                      <h3 className={cl.releaseTitle}>{release.title}</h3>
                      <span className={`${cl.badge} ${release.isPublished ? cl.published : cl.draft}`}>
                        {release.isPublished ? 'Опубликован' : 'Черновик'}
                      </span>
                    </div>
                    <p className={cl.releaseMeta}>
                      {release.year} • {release.season} • {release.type} • {release.ageRating} •{' '}
                      {statusLabel(release.status)} • {release.episodesCount} серий
                    </p>
                    {release.genres.length > 0 && (
                      <p className={cl.releaseGenres}>{release.genres.map((genre) => genre.name).join(' • ')}</p>
                    )}
                    <div className={cl.releaseActions}>
                      <Btn variant='primary' onClick={() => setEpisodesOf({ release, upload: true })}>
                        Загрузить видео
                      </Btn>
                      <Btn onClick={() => setEpisodesOf({ release, upload: false })}>Серии и видео</Btn>
                      <Btn onClick={() => setScheduleForm({ releaseId: release.id })}>В расписание</Btn>
                      <Btn onClick={() => setLinksOf(release)}>Где смотреть</Btn>
                      <Btn onClick={() => setReleaseForm(release)}>Изменить</Btn>
                      <Btn variant='danger' onClick={() => removeRelease(release)}>
                        Удалить
                      </Btn>
                    </div>
                  </div>
                </article>
              ))}
            </div>
          </section>
        )}

        {tab === 'schedule' && (
          <section className={cl.panel}>
            <FormError>{schedule.error?.message}</FormError>
            {schedule.loading && scheduleList.length === 0 && <Empty>Загружаем расписание…</Empty>}
            {!schedule.loading && scheduleList.length === 0 && <Empty>Расписание пустое</Empty>}
            <div className={cl.rows}>
              {scheduleList.map((entry) => (
                <div className={cl.row} key={entry.id}>
                  <span className={cl.rowDate}>{formatDateTime(toTimestamp(entry.airAt))}</span>
                  <span className={cl.rowMain}>
                    <b>{entry.release.title}</b>
                    <small>
                      Эпизод {entry.episodeNumber}
                      {entry.release.isPublished ? '' : ' • релиз в черновике'}
                    </small>
                  </span>
                  <Btn onClick={() => setScheduleForm({ entry })}>Изменить</Btn>
                  <Btn variant='danger' onClick={() => removeSchedule(entry)}>
                    Убрать
                  </Btn>
                </div>
              ))}
            </div>
          </section>
        )}

        {tab === 'genres' && (
          <section className={cl.panel}>
            <FormError>{genres.error?.message}</FormError>
            {genres.loading && genreList.length === 0 && <Empty>Загружаем жанры…</Empty>}
            {!genres.loading && genreList.length === 0 && <Empty>Жанров пока нет</Empty>}
            <div className={cl.rows}>
              {genreList.map((genre) => (
                <div className={cl.row} key={genre.id}>
                  <span className={cl.rowMain}>
                    <b>{genre.name}</b>
                    <small>{genre.releasesCount} релизов</small>
                  </span>
                  <Btn
                    variant='danger'
                    disabled={genre.releasesCount > 0}
                    title={genre.releasesCount > 0 ? 'Жанр используется релизами' : undefined}
                    onClick={() => removeGenre(genre.id, genre.name)}
                  >
                    Удалить
                  </Btn>
                </div>
              ))}
            </div>
            <p className={cl.hint}>Жанр удаляется, только когда его не использует ни один релиз.</p>
          </section>
        )}
        {tab === 'reports' && <ReportsPanel />}
      </div>

      {releaseForm && (
        <ReleaseForm
          release={releaseForm === 'new' ? null : releaseForm}
          onClose={() => setReleaseForm(null)}
          onSaved={handleReleaseSaved}
        />
      )}
      {episodesOf && (
        <EpisodesDialog
          releaseId={episodesOf.release.id}
          releaseTitle={episodesOf.release.title}
          startWithUpload={episodesOf.upload}
          onClose={() => setEpisodesOf(null)}
          onChanged={refreshAll}
        />
      )}
      {linksOf && (
        <WatchLinksForm releaseId={linksOf.id} releaseTitle={linksOf.title} onClose={() => setLinksOf(null)} />
      )}
      {scheduleForm && (
        <ScheduleForm
          entry={scheduleForm.entry ?? null}
          releaseId={scheduleForm.releaseId}
          releases={releaseList}
          onClose={() => setScheduleForm(null)}
          onSaved={refreshAll}
        />
      )}
    </Content>
  )
}
