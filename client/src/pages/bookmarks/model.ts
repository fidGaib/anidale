import { useCallback, useEffect, useRef, useState } from 'react'

import { postActions } from '@/features/post-viewer/post-actions'
import { usePostSync } from '@/features/post-viewer/sync'
import { Post, usePostStore } from '@/features/profile'
import { client } from '@/shared/api/apollo-client'
import { GET_SAVED_PHOTOS, SAVE_PHOTO } from '@/shared/graphql/documents/photos'
import { GET_SAVED_VIDEOS, SAVE_VIDEO } from '@/shared/graphql/documents/videos'
import { toTimestamp } from '@/shared/lib/time'

/** Типы закладок, которые реально сохраняются на сервере: записи (и статьи — это тоже записи), фото, видео. */
export type BookmarkFilter = 'all' | 'posts' | 'articles' | 'photos' | 'videos'

export const FILTERS: BookmarkFilter[] = ['all', 'posts', 'articles', 'photos', 'videos']

export const isFilter = (value: string | null): value is BookmarkFilter =>
  !!value && (FILTERS as string[]).includes(value)

export interface SavedPhoto {
  id: number
  source: string
  postId: number | null
  ownerId: number
  high: string
  medium: string
  small: string
  savedAt: number
}

export interface SavedVideo {
  id: number
  title: string
  file: string
  fileAv1: string
  hls: string
  postId: number | null
  savedAt: number
  user: { id: number; login: string; avatar: string }
}

/** Сервер отдаёт закладки страницами: записи — до 50, фото и видео — до 100 за раз. */
const POSTS_PAGE = 50
const MEDIA_PAGE = 100
/** Предел, чтобы случайно не выкачать бесконечный список: 1000 записей и по 1000 фото и видео. */
const MAX_PAGES = 20
const MAX_MEDIA_PAGES = 10

const loadAllPosts = async () => {
  const fetch = usePostStore.getState().fetchBookmarks
  const all: Post[] = []
  for (let page = 0; page < MAX_PAGES; page++) {
    const chunk = await fetch(page, POSTS_PAGE)
    all.push(...chunk)
    if (chunk.length < POSTS_PAGE) break
  }
  const seen = new Set<number>()
  return all.filter((post) => !seen.has(post.id) && !!seen.add(post.id))
}

const loadAllPhotos = async () => {
  const all: SavedPhoto[] = []
  for (let i = 0; i < MAX_MEDIA_PAGES; i++) {
    const { data } = await client.query({
      query: GET_SAVED_PHOTOS,
      variables: { limit: MEDIA_PAGE, offset: all.length },
      fetchPolicy: 'network-only',
    })
    const chunk = data?.getSavedPhotos ?? []
    all.push(
      ...chunk.map((p) => ({
        id: p.id,
        source: p.source,
        postId: p.postId ?? null,
        ownerId: p.ownerId,
        high: p.high,
        medium: p.medium,
        small: p.small,
        savedAt: toTimestamp(p.savedAt) || toTimestamp(p.date),
      })),
    )
    if (chunk.length < MEDIA_PAGE) break
  }
  return all
}

const loadAllVideos = async () => {
  const all: SavedVideo[] = []
  for (let i = 0; i < MAX_MEDIA_PAGES; i++) {
    const { data } = await client.query({
      query: GET_SAVED_VIDEOS,
      variables: { limit: MEDIA_PAGE, offset: all.length },
      fetchPolicy: 'network-only',
    })
    const chunk = data?.getSavedVideos ?? []
    all.push(
      ...chunk.map((v) => ({
        id: v.id,
        title: v.title,
        file: v.file,
        fileAv1: v.fileAv1,
        hls: v.hls,
        postId: v.postId ?? null,
        savedAt: toTimestamp(v.savedAt) || toTimestamp(v.date),
        user: { id: v.user.id ?? 0, login: v.user.login ?? '', avatar: v.user.avatar ?? '' },
      })),
    )
    if (chunk.length < MEDIA_PAGE) break
  }
  return all
}

const errorText = (error: unknown) => (error instanceof Error ? error.message : 'Не удалось загрузить закладки')

export const photoKey = (photo: Pick<SavedPhoto, 'source' | 'id'>) => `${photo.source}-${photo.id}`

/**
 * Все закладки пользователя: записи, фото и видео. Грузятся целиком (их немного), поэтому счётчики
 * у фильтров точные, а поиск идёт по всему списку сразу. Изменения из окна поста и просмотрщиков
 * (убрали из закладок, лайкнули) применяются без перезагрузки.
 */
export const useBookmarks = (enabled: boolean) => {
  const [posts, setPosts] = useState<Post[]>([])
  const [photos, setPhotos] = useState<SavedPhoto[]>([])
  const [videos, setVideos] = useState<SavedVideo[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const requestRef = useRef(0)

  const reloadPhotos = useCallback(async () => {
    try {
      setPhotos(await loadAllPhotos())
    } catch (e) {
      setError(errorText(e))
    }
  }, [])

  const reloadVideos = useCallback(async () => {
    try {
      setVideos(await loadAllVideos())
    } catch (e) {
      setError(errorText(e))
    }
  }, [])

  const load = useCallback(async () => {
    const request = ++requestRef.current
    setLoading(true)
    setError('')
    const [p, ph, v] = await Promise.allSettled([loadAllPosts(), loadAllPhotos(), loadAllVideos()])
    if (request !== requestRef.current) return
    if (p.status === 'fulfilled') setPosts(p.value)
    if (ph.status === 'fulfilled') setPhotos(ph.value)
    if (v.status === 'fulfilled') setVideos(v.value)
    const failed = [p, ph, v].find((r): r is PromiseRejectedResult => r.status === 'rejected')
    if (failed) setError(errorText(failed.reason))
    setLoading(false)
  }, [])

  useEffect(() => {
    if (!enabled) return
    void load()
    return () => {
      requestRef.current += 1
    }
  }, [enabled, load])

  // Окно поста: убрали из закладок или удалили — запись пропадает; лайки и комментарии — обновляются
  const syncPatch = usePostSync((s) => s.patch)
  const syncVersion = usePostSync((s) => s.version)
  useEffect(() => {
    if (!syncPatch) return
    const { id, removed, removedVideoId, ...rest } = syncPatch
    if (removed || rest.bookmarked === false) {
      setPosts((prev) => prev.filter((post) => post.id !== id))
      return
    }
    if (removedVideoId !== undefined) {
      setVideos((prev) => prev.filter((video) => video.id !== removedVideoId))
      return
    }
    const patch = Object.fromEntries(Object.entries(rest).filter(([, value]) => value !== undefined))
    setPosts((prev) => prev.map((post) => (post.id === id ? { ...post, ...patch } : post)))
  }, [syncPatch, syncVersion])

  // Просмотр фото и видео: отметку «Сохранено» сняли или поставили там
  useEffect(() => {
    const onPhoto = (e: Event) => {
      const detail = (e as CustomEvent<{ source?: string; id?: number; saved?: boolean }>).detail
      if (detail?.saved === false && detail.id !== undefined) {
        setPhotos((prev) => prev.filter((p) => !(p.id === detail.id && (!detail.source || p.source === detail.source))))
      } else void reloadPhotos()
    }
    const onVideo = (e: Event) => {
      const detail = (e as CustomEvent<{ id?: number; saved?: boolean }>).detail
      if (detail?.saved === false && detail.id !== undefined) {
        setVideos((prev) => prev.filter((v) => v.id !== detail.id))
      } else void reloadVideos()
    }
    window.addEventListener('saved-photos-changed', onPhoto)
    window.addEventListener('saved-videos-changed', onVideo)
    return () => {
      window.removeEventListener('saved-photos-changed', onPhoto)
      window.removeEventListener('saved-videos-changed', onVideo)
    }
  }, [reloadPhotos, reloadVideos])

  const unbookmarkPost = async (post: Post) => {
    const result = await postActions.bookmark(post.id, false)
    if (!result.ok) throw new Error(result.error)
    setPosts((prev) => prev.filter((p) => p.id !== post.id))
  }

  const unsavePhoto = async (photo: SavedPhoto) => {
    await client.mutate({ mutation: SAVE_PHOTO, variables: { source: photo.source, id: photo.id, saved: false } })
    setPhotos((prev) => prev.filter((p) => photoKey(p) !== photoKey(photo)))
    // Отметка «Сохранено» на этой картинке в ленте и в профиле снимается сразу
    window.dispatchEvent(
      new CustomEvent('saved-photos-changed', { detail: { source: photo.source, id: photo.id, saved: false } }),
    )
  }

  const unsaveVideo = async (video: SavedVideo) => {
    await client.mutate({ mutation: SAVE_VIDEO, variables: { id: video.id, saved: false } })
    setVideos((prev) => prev.filter((v) => v.id !== video.id))
    window.dispatchEvent(new CustomEvent('saved-videos-changed', { detail: { id: video.id, saved: false } }))
  }

  return { posts, photos, videos, loading, error, reload: load, unbookmarkPost, unsavePhoto, unsaveVideo }
}

/** Поиск по закладкам: текст и автор записи, заголовок статьи, название и автор видео. Фото без подписей. */
export const matchPost = (post: Post, needle: string) =>
  !needle ||
  [
    post.description,
    post.user?.login,
    post.community?.name,
    post.article?.title,
    post.article?.excerpt,
    post.repostOf?.description,
  ].some((text) => text?.toLowerCase().includes(needle))

export const matchVideo = (video: SavedVideo, needle: string) =>
  !needle || [video.title, video.user.login].some((text) => text.toLowerCase().includes(needle))
