import { ReactNode, useEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { Post } from '@/features/profile'
import Content from '@/shared/content'
import { imageUrl } from '@/shared/lib/image-source'
import { ViewerPhoto, openPhotos } from '@/shared/lib/photo-viewer'
import { openVideo } from '@/shared/lib/video-viewer'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import { PhotoTile, PostCard, VideoCard } from './cards'
import {
  BookmarkFilter,
  SavedPhoto,
  SavedVideo,
  isFilter,
  matchPost,
  matchVideo,
  photoKey,
  useBookmarks,
} from './model'
import cl from './ui.module.css'

const Icon = ({ d }: { d: string }) => (
  <svg viewBox='0 0 24 24' width='20' height='20' aria-hidden className={cl.icon}>
    <path d={d} fill='none' stroke='currentColor' strokeWidth='1.8' strokeLinecap='round' strokeLinejoin='round' />
  </svg>
)

const ICONS: Record<BookmarkFilter | 'search' | 'close', string> = {
  all: 'M6 3h12a1 1 0 0 1 1 1v17l-7-4-7 4V4a1 1 0 0 1 1-1Z',
  posts: 'M5 4h14v16H5zM8 8h8M8 12h8M8 16h5',
  articles: 'M4 5a2 2 0 0 1 2-1h5v16H6a2 2 0 0 0-2 1V5Zm16 0a2 2 0 0 0-2-1h-5v16h5a2 2 0 0 1 2 1V5Z',
  photos: 'M4 6h16v13H4zM4 16l5-5 4 4 3-3 4 4M15.5 9.5h.01',
  videos: 'M4 6h16v12H4zM10 9.5v5l4.5-2.5z',
  search: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-4.35-4.35',
  close: 'M6 6l12 12M18 6 6 18',
}

const TITLES: Record<BookmarkFilter, string> = {
  all: 'Все',
  posts: 'Записи',
  articles: 'Статьи',
  photos: 'Фото',
  videos: 'Видео',
}

const EMPTY: Record<BookmarkFilter, { title: string; hint: string }> = {
  all: {
    title: 'Здесь появится всё, что вы сохраните',
    hint: 'Добавляйте записи и статьи в закладки через меню «…», а фото и видео — кнопкой «Сохранить» при просмотре.',
  },
  posts: {
    title: 'Сохранённых записей пока нет',
    hint: 'Откройте меню «…» у записи в ленте или профиле и выберите «В закладки».',
  },
  articles: {
    title: 'Сохранённых статей пока нет',
    hint: 'Статьи сохраняются так же, как записи: через меню «…» у статьи в ленте.',
  },
  photos: {
    title: 'Сохранённых фото пока нет',
    hint: 'Откройте чужое фото на весь экран и нажмите «Сохранить».',
  },
  videos: {
    title: 'Сохранённых видео пока нет',
    hint: 'Откройте чужое видео и нажмите «Сохранить» — оно появится здесь.',
  },
}

/** Сколько карточек показывать сразу; остальное — по кнопке «Показать ещё». */
const STEP: Record<'posts' | 'photos' | 'videos', number> = { posts: 20, photos: 30, videos: 12 }
/** Превью в разделе «Все». */
const PREVIEW = { posts: 3, photos: 8, videos: 4 }

const Empty = ({ title, hint }: { title: string; hint?: string }) => (
  <div className={`playground ${cl.empty}`} data-testid='bookmarks-empty'>
    <svg viewBox='0 0 24 24' width='48' height='48' aria-hidden className={cl.emptyIcon}>
      <path d={ICONS.all} fill='none' stroke='currentColor' strokeWidth='1.4' strokeLinejoin='round' />
    </svg>
    <p className={cl.emptyTitle}>{title}</p>
    {hint && <p className={cl.emptyHint}>{hint}</p>}
  </div>
)

const Section = ({
  title,
  count,
  onAll,
  children,
}: {
  title: string
  count: number
  onAll?: () => void
  children: ReactNode
}) => (
  <section className={`playground ${cl.section}`} aria-label={title}>
    <header className={cl.sectionHead}>
      <h2 className={cl.sectionTitle}>
        {title}
        <span className={cl.count}>{count}</span>
      </h2>
      {onAll && (
        <button type='button' className={cl.showAll} onClick={onAll}>
          Показать все
        </button>
      )}
    </header>
    {children}
  </section>
)

export const Bookmarks = () => {
  const myId = useRefreshStore((state) => state.refreshData.id) ?? 0
  const [params, setParams] = useSearchParams()
  const typeParam = params.get('type')
  const filter: BookmarkFilter = isFilter(typeParam) ? typeParam : 'all'
  const [query, setQuery] = useState('')
  const [shown, setShown] = useState(STEP)
  const [notice, setNotice] = useState('')
  const [actionError, setActionError] = useState('')
  const { posts, photos, videos, loading, error, reload, unbookmarkPost, unsavePhoto, unsaveVideo } = useBookmarks(
    myId > 0,
  )

  useEffect(() => {
    document.title = 'AniDale - Закладки'
  }, [])

  useEffect(() => {
    setShown(STEP)
  }, [filter, query])

  useEffect(() => {
    if (!notice) return
    const timer = setTimeout(() => setNotice(''), 2500)
    return () => clearTimeout(timer)
  }, [notice])

  const changeFilter = (next: BookmarkFilter) => {
    // Окно поста (?post=) при смене фильтра не тащим за собой
    setParams(next === 'all' ? {} : { type: next })
    setActionError('')
    window.scrollTo({ top: 0 })
  }

  const needle = query.trim().toLowerCase()
  const searching = needle.length > 0

  const notes = useMemo(() => posts.filter((post) => !post.article), [posts])
  const articles = useMemo(() => posts.filter((post) => !!post.article), [posts])
  const foundNotes = useMemo(() => notes.filter((post) => matchPost(post, needle)), [notes, needle])
  const foundArticles = useMemo(() => articles.filter((post) => matchPost(post, needle)), [articles, needle])
  const foundVideos = useMemo(() => videos.filter((video) => matchVideo(video, needle)), [videos, needle])

  const counts: Record<BookmarkFilter, number> = {
    all: posts.length + photos.length + videos.length,
    posts: notes.length,
    articles: articles.length,
    photos: photos.length,
    videos: videos.length,
  }

  const run = async (action: () => Promise<void>) => {
    setActionError('')
    try {
      await action()
      setNotice('Убрано из закладок')
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'Не получилось, попробуйте ещё раз')
    }
  }
  const removePost = (post: Post) => void run(() => unbookmarkPost(post))
  const removePhoto = (photo: SavedPhoto) => void run(() => unsavePhoto(photo))
  const removeVideo = (video: SavedVideo) => void run(() => unsaveVideo(video))

  const showPhotos = (list: SavedPhoto[], index: number) => {
    const items: ViewerPhoto[] = list.map((photo) => {
      const src = imageUrl(photo.medium || photo.small || photo.high)
      return {
        src,
        name: `${photoKey(photo)}.${src.split('.').pop()}`,
        save:
          photo.ownerId === myId
            ? undefined
            : { source: photo.source, id: photo.id, postId: photo.postId, ownerId: photo.ownerId, saved: true },
      }
    })
    openPhotos(items, index)
  }

  const showVideo = (video: SavedVideo) =>
    openVideo(
      {
        id: video.id,
        title: video.title,
        file: video.file,
        fileAv1: video.fileAv1,
        hls: video.hls,
        ownerId: video.user.id,
        ownerLogin: video.user.login,
        ownerAvatar: video.user.avatar,
        saved: true,
      },
      video.postId,
    )

  const postList = (list: Post[], limit: number) => (
    <div className={cl.cards}>
      {list.slice(0, limit).map((post) => (
        <PostCard key={post.id} post={post} onRemove={removePost} onNotice={setNotice} />
      ))}
    </div>
  )

  const photoGrid = (list: SavedPhoto[], limit: number) => (
    <div className={cl.photos}>
      {list.slice(0, limit).map((photo, index) => (
        <PhotoTile key={photoKey(photo)} photo={photo} onOpen={() => showPhotos(list, index)} onRemove={removePhoto} />
      ))}
    </div>
  )

  const videoGrid = (list: SavedVideo[], limit: number) => (
    <div className={cl.videos}>
      {list.slice(0, limit).map((video) => (
        <VideoCard key={video.id} video={video} onOpen={() => showVideo(video)} onRemove={removeVideo} />
      ))}
    </div>
  )

  const more = (kind: 'posts' | 'photos' | 'videos', total: number) =>
    total > shown[kind] ? (
      <Btn block className={cl.moreBtnRow} onClick={() => setShown((s) => ({ ...s, [kind]: s[kind] + STEP[kind] }))}>
        Показать ещё
      </Btn>
    ) : null

  const nothingFound = (
    <Empty
      title={`По запросу «${query.trim()}» ничего не нашлось`}
      hint='Поиск идёт по тексту и авторам записей, заголовкам статей и названиям видео.'
    />
  )

  const renderContent = () => {
    if (loading && counts.all === 0) return <div className={`playground ${cl.loading}`}>Загрузка закладок…</div>

    if (filter === 'all') {
      const blocks: ReactNode[] = []
      if (foundNotes.length)
        blocks.push(
          <Section
            key='posts'
            title='Записи'
            count={foundNotes.length}
            onAll={foundNotes.length > PREVIEW.posts ? () => changeFilter('posts') : undefined}
          >
            {postList(foundNotes, searching ? shown.posts : PREVIEW.posts)}
            {searching && more('posts', foundNotes.length)}
          </Section>,
        )
      if (foundArticles.length)
        blocks.push(
          <Section
            key='articles'
            title='Статьи'
            count={foundArticles.length}
            onAll={foundArticles.length > PREVIEW.posts ? () => changeFilter('articles') : undefined}
          >
            {postList(foundArticles, searching ? shown.posts : PREVIEW.posts)}
          </Section>,
        )
      // У фото нет подписей — при поиске их не показываем
      if (!searching && photos.length)
        blocks.push(
          <Section
            key='photos'
            title='Фото'
            count={photos.length}
            onAll={photos.length > PREVIEW.photos ? () => changeFilter('photos') : undefined}
          >
            {photoGrid(photos, PREVIEW.photos)}
          </Section>,
        )
      if (foundVideos.length)
        blocks.push(
          <Section
            key='videos'
            title='Видео'
            count={foundVideos.length}
            onAll={foundVideos.length > PREVIEW.videos ? () => changeFilter('videos') : undefined}
          >
            {videoGrid(foundVideos, searching ? shown.videos : PREVIEW.videos)}
          </Section>,
        )
      if (blocks.length) return blocks
      return searching ? nothingFound : <Empty {...EMPTY.all} />
    }

    if (filter === 'posts' || filter === 'articles') {
      const all = filter === 'posts' ? notes : articles
      const found = filter === 'posts' ? foundNotes : foundArticles
      if (!all.length) return <Empty {...EMPTY[filter]} />
      if (!found.length) return nothingFound
      return (
        <section className={`playground ${cl.section}`} aria-label={TITLES[filter]}>
          {postList(found, shown.posts)}
          {more('posts', found.length)}
        </section>
      )
    }

    if (filter === 'photos') {
      if (!photos.length) return <Empty {...EMPTY.photos} />
      return (
        <section className={`playground ${cl.section}`} aria-label='Фото'>
          {photoGrid(photos, shown.photos)}
          {more('photos', photos.length)}
        </section>
      )
    }

    if (!videos.length) return <Empty {...EMPTY.videos} />
    if (!foundVideos.length) return nothingFound
    return (
      <section className={`playground ${cl.section}`} aria-label='Видео'>
        {videoGrid(foundVideos, shown.videos)}
        {more('videos', foundVideos.length)}
      </section>
    )
  }

  return (
    <Content className={cl.content}>
      <div className={cl.layout}>
        <div className={`playground ${cl.top}`}>
          <h1 className={cl.title}>
            Закладки
            {counts.all > 0 && <span className={cl.count}>{counts.all}</span>}
          </h1>
          {filter !== 'photos' && (
            <label className={cl.search}>
              <Icon d={ICONS.search} />
              <input
                type='search'
                placeholder='Поиск по закладкам'
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
              {query && (
                <button type='button' className={cl.clear} aria-label='Очистить поиск' onClick={() => setQuery('')}>
                  <Icon d={ICONS.close} />
                </button>
              )}
            </label>
          )}
          <FormError>{error || actionError}</FormError>
          {error && (
            <Btn className={cl.retry} onClick={() => void reload()}>
              Повторить
            </Btn>
          )}
        </div>

        <div className={cl.main}>{renderContent()}</div>

        <aside className={cl.aside}>
          <nav className={`playground ${cl.nav}`} aria-label='Типы закладок'>
            {(Object.keys(TITLES) as BookmarkFilter[]).map((id) => (
              <button
                key={id}
                type='button'
                aria-current={filter === id ? 'page' : undefined}
                className={`${cl.navItem} ${filter === id ? cl.navItemActive : ''}`}
                onClick={() => changeFilter(id)}
              >
                <Icon d={ICONS[id]} />
                <span className={cl.navTitle}>{TITLES[id]}</span>
                {counts[id] > 0 && <span className={cl.navCount}>{counts[id]}</span>}
              </button>
            ))}
          </nav>
        </aside>
      </div>

      {notice && (
        <div className={cl.toast} role='status'>
          {notice}
        </div>
      )}
    </Content>
  )
}
