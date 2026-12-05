import { useQuery } from '@apollo/client'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useInView } from 'react-intersection-observer'
import { Link, useSearchParams } from 'react-router-dom'

import { useDarkModeStore } from '@/shared/lib/theme'
import Content from '@/shared/content'
import type { AnimeReleaseCardFragment } from '@/shared/graphql/gql/graphql'
import { ANIME_CATALOG, ANIME_FILTERS } from '@/shared/graphql/documents/anime'
import { imageUrl } from '@/shared/lib/image-source'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

const PAGE_SIZE = 24

const STATUS_LABEL: Record<string, string> = {
  ongoing: 'Онгоинг',
  completed: 'Завершён',
  announced: 'Анонс',
}

/** Постер: путь в хранилище (без расширения) или внешняя ссылка источника. */

const releaseMeta = (release: AnimeReleaseCardFragment) =>
  `${release.year} • ${release.type} • ${release.ageRating}${release.score > 0 ? ` • ★ ${release.score.toFixed(1)}` : ''}`

/** Каталог аниме: поиск по названию, фильтры по жанру, году и типу, сортировка. */
export const AnimeCatalog = () => {
  const theme = useDarkModeStore((store) => store.theme)
  // Ссылки с главной (плитки жанров и франшизы) открывают каталог уже с фильтром
  const [params] = useSearchParams()
  const [search, setSearch] = useState(() => params.get('q') ?? '')
  const [query, setQuery] = useState(() => (params.get('q') ?? '').trim())
  const [genreId, setGenreId] = useState(() => params.get('genre') ?? '')
  const [year, setYear] = useState('')
  const [type, setType] = useState('')
  const [sort, setSort] = useState('new')

  // Поиск с паузой: запрос уходит, когда пользователь перестал печатать
  useEffect(() => {
    const timer = setTimeout(() => setQuery(search.trim()), 350)
    return () => clearTimeout(timer)
  }, [search])

  const filter = useMemo(
    () => ({
      ...(query ? { search: query } : {}),
      ...(genreId ? { genreId: Number(genreId) } : {}),
      ...(year ? { year: Number(year) } : {}),
      ...(type ? { type } : {}),
    }),
    [query, genreId, year, type],
  )

  // Первая страница — запросом, следующие догружаются fetchMore и дописываются в конец.
  // Смена фильтра меняет переменные запроса, и список начинается заново.
  const { data, loading, error, fetchMore } = useQuery(ANIME_CATALOG, {
    variables: { filter, sort, limit: PAGE_SIZE, offset: 0 },
    fetchPolicy: 'cache-and-network',
  })
  const { data: filtersData } = useQuery(ANIME_FILTERS)
  const filters = filtersData?.animeFilters
  const page = data?.animeCatalog
  const items = page?.items ?? []
  const hasMore = !!page && items.length < page.total

  // Ленивая загрузка: когда низ списка подходит к экрану, догружаем следующую страницу
  const [moreLoading, setMoreLoading] = useState(false)
  const busy = useRef(false)
  const { ref: sentinel, inView } = useInView({ rootMargin: '800px 0px' })
  useEffect(() => {
    if (!inView || !hasMore || loading || busy.current) return
    busy.current = true
    setMoreLoading(true)
    void fetchMore({
      variables: { offset: items.length },
      updateQuery: (prev, { fetchMoreResult }) => {
        if (!fetchMoreResult) return prev
        const seen = new Set(prev.animeCatalog.items.map((item) => item.id))
        return {
          ...prev,
          animeCatalog: {
            ...fetchMoreResult.animeCatalog,
            items: [
              ...prev.animeCatalog.items,
              ...fetchMoreResult.animeCatalog.items.filter((item) => !seen.has(item.id)),
            ],
          },
        }
      },
    })
      .catch(() => undefined)
      .finally(() => {
        busy.current = false
        setMoreLoading(false)
      })
  }, [inView, hasMore, loading, fetchMore, items.length])

  return (
    <Content wide>
      <div className={`${cl.page} ${theme === 'dark' ? cl.dark : cl.light}`}>
        <Link className={cl.back} to='/anime'>
          ← Каталог аниме
        </Link>

        <header className={cl.head}>
          <h1 className={cl.title}>Все аниме</h1>
          <p className={cl.subtitle}>Найдите сериал по названию, жанру или году выпуска</p>
        </header>

        <div className={cl.filters}>
          <input
            type='search'
            className={cl.search}
            placeholder='Поиск по названию…'
            aria-label='Поиск по названию'
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <select
            className={cl.select}
            aria-label='Жанр'
            value={genreId}
            onChange={(event) => setGenreId(event.target.value)}
          >
            <option value=''>Все жанры</option>
            {filters?.genres.map((genre) => (
              <option value={genre.id} key={genre.id}>
                {genre.name}
              </option>
            ))}
          </select>
          <select className={cl.select} aria-label='Год' value={year} onChange={(event) => setYear(event.target.value)}>
            <option value=''>Все годы</option>
            {filters?.years.map((item) => (
              <option value={item} key={item}>
                {item}
              </option>
            ))}
          </select>
          <select className={cl.select} aria-label='Тип' value={type} onChange={(event) => setType(event.target.value)}>
            <option value=''>Все типы</option>
            {filters?.types.map((item) => (
              <option value={item} key={item}>
                {item}
              </option>
            ))}
          </select>
          <select
            className={cl.select}
            aria-label='Сортировка'
            value={sort}
            onChange={(event) => setSort(event.target.value)}
          >
            <option value='new'>Сначала новые</option>
            <option value='title'>По названию</option>
          </select>
        </div>

        {error && <FormError>{error.message}</FormError>}
        {loading && !page && <Empty>Загружаем каталог…</Empty>}

        {page && (
          <p className={cl.count}>
            {page.total === 0
              ? 'Ничего не найдено'
              : `Найдено: ${page.total} ${page.total === 1 ? 'релиз' : page.total < 5 ? 'релиза' : 'релизов'}`}
          </p>
        )}

        {page && items.length === 0 && !loading && <Empty>Попробуйте изменить запрос или сбросить фильтры</Empty>}

        <div className={cl.grid}>
          {items.map((release) => (
            <Link to={`/anime/${release.id}`} className={cl.card} key={release.id}>
              <span className={cl.poster}>
                {release.poster ? (
                  <img src={imageUrl(release.poster, 480)} alt={release.title} loading='lazy' />
                ) : (
                  <span className={cl.noPoster}>{release.title.slice(0, 1)}</span>
                )}
                {release.latestEpisode && <span className={cl.badge}>Эпизод {release.latestEpisode.number}</span>}
                <span className={cl.status}>{STATUS_LABEL[release.status] ?? release.status}</span>
              </span>
              <span className={cl.cardTitle}>{release.title}</span>
              <span className={cl.cardMeta}>{releaseMeta(release)}</span>
              <span className={cl.cardGenres}>
                {release.genres.length > 0
                  ? release.genres
                      .slice(0, 3)
                      .map((genre) => genre.name)
                      .join(' • ')
                  : 'Жанры не указаны'}
                {release.episodesCount > 0 ? ` • ${release.episodesCount} эп.` : ''}
              </span>
            </Link>
          ))}
        </div>

        {hasMore && (
          <div ref={sentinel} className={cl.more} aria-live='polite'>
            {moreLoading ? 'Загружаем…' : ''}
          </div>
        )}
      </div>
    </Content>
  )
}
