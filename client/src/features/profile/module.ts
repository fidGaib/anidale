import { create } from 'zustand'

import { client } from '@/shared/api/apollo-client'
import { toTrack } from '@/features/music/module'
import { POSTS_BY_TAG } from '@/shared/graphql/documents/mentions'
import { BOOKMARKS, POSTS, POSTS_BY_COMMUNITY, POST_BY_USER } from '@/shared/graphql/documents/posts'
import { draftInput, draftProblem, toPoll, usePollDraft } from '@/features/poll/model'
import type { RawPoll } from '@/features/poll/model'
import { originalFields } from '@/shared/lib/original-image'
import { UploadProgressEvent, toPercent } from '@/shared/lib/progress-fetch'
import { toTimestamp } from '@/shared/lib/time'
import { MAX_FILE_BYTES, validateUpload } from '@/shared/lib/upload-limits'
import { RawMention, toMentions } from '@/shared/ui/rich-text'

import { PickedTrack, PickedVideo, Post, PostStore, WallKind } from './types'

/** Сколько треков можно прикрепить к записи (как на сервере). */
export const MAX_POST_TRACKS = 10

interface RawPost {
  id?: number | null
  description?: string | null
  user?: { id?: number | null; login?: string | null; avatar?: string | null } | null
  likesCount?: number | null
  liked?: boolean | null
  commentsCount?: number | null
  date?: unknown
  editedAt?: unknown
  pinned?: boolean | null
  archived?: boolean | null
  views?: number | null
  repostsCount?: number | null
  bookmarked?: boolean | null
  imageLayout?: string | null
  repostDeleted?: boolean | null
  article?: { id: number; title: string; cover: string; excerpt: string } | null
  music?: RawTrackLike[] | null
  community?: { id: number; name: string; avatar: string } | null
  repostOf?: {
    id?: number | null
    description?: string | null
    date?: unknown
    user?: { id?: number | null; login?: string | null; avatar?: string | null } | null
    images?: (RawImage | null)[] | null
    videos?: (RawVideo | null)[] | null
    mentions?: RawMention[] | null
    poll?: RawPoll | null
  } | null
  poll?: RawPoll | null
  images?: (RawImage | null)[] | null
  videos?: (RawVideo | null)[] | null
  mentions?: RawMention[] | null
}

type RawTrackLike = Parameters<typeof toTrack>[0]

interface RawImage {
  id?: number | null
  high?: string | null
  original?: string | null
  originalSize?: number | null
  width?: number | null
  height?: number | null
  small?: string | null
  medium?: string | null
  type?: string | null
  saved?: boolean | null
}

interface RawVideo {
  id?: number | null
  title?: string | null
  file?: string | null
  fileAv1?: string | null
  hls?: string | null
  size?: number | null
  type?: string | null
  date?: unknown
  postId?: number | null
  saved?: boolean | null
  user?: { id?: number | null; login?: string | null; avatar?: string | null } | null
}

const toImages = (images?: (RawImage | null)[] | null) =>
  (images ?? []).flatMap((image) =>
    image
      ? [
          {
            id: image.id ?? 0,
            high: image.high ?? '',
            small: image.small ?? '',
            medium: image.medium ?? '',
            type: image.type ?? '',
            saved: !!image.saved,
            ...originalFields(image),
          },
        ]
      : [],
  )

const toVideos = (videos?: (RawVideo | null)[] | null) =>
  (videos ?? []).flatMap((video) =>
    video
      ? [
          {
            id: video.id ?? 0,
            title: video.title ?? '',
            file: video.file ?? '',
            fileAv1: video.fileAv1 ?? '',
            hls: video.hls ?? '',
            size: video.size ?? 0,
            type: video.type ?? '',
            date: video.date,
            postId: video.postId ?? null,
            saved: !!video.saved,
            user: video.user
              ? { id: video.user.id ?? 0, login: video.user.login ?? '', avatar: video.user.avatar ?? '' }
              : undefined,
          },
        ]
      : [],
  )

/** Приводит ответ GraphQL (все поля nullable) к типу, с которым работает UI. */
export const toPost = (post: RawPost): Post => ({
  date: toTimestamp(post.date),
  editedAt: toTimestamp(post.editedAt),
  pinned: post.pinned ?? false,
  archived: post.archived ?? false,
  views: post.views ?? 0,
  repostsCount: post.repostsCount ?? 0,
  bookmarked: post.bookmarked ?? false,
  imageLayout: post.imageLayout === 'grid' ? 'grid' : 'slider',
  repostDeleted: post.repostDeleted ?? false,
  article: post.article ?? null,
  community: post.community ?? null,
  music: (post.music ?? []).map(toTrack),
  poll: toPoll(post.poll),
  repostOf: post.repostOf
    ? {
        id: post.repostOf.id ?? 0,
        description: post.repostOf.description ?? '',
        date: toTimestamp(post.repostOf.date),
        user: {
          id: post.repostOf.user?.id ?? 0,
          login: post.repostOf.user?.login ?? '',
          avatar: post.repostOf.user?.avatar ?? '',
        },
        images: toImages(post.repostOf.images),
        videos: toVideos(post.repostOf.videos),
        mentions: toMentions(post.repostOf.mentions),
        poll: toPoll(post.repostOf.poll),
      }
    : null,
  id: post.id ?? 0,
  description: post.description ?? '',
  likesCount: post.likesCount ?? 0,
  liked: post.liked ?? false,
  commentsCount: post.commentsCount ?? 0,
  user: {
    id: post.user?.id ?? 0,
    login: post.user?.login ?? '',
    avatar: post.user?.avatar ?? '',
  },
  images: toImages(post.images),
  videos: toVideos(post.videos),
  mentions: toMentions(post.mentions),
})

//post
export const usePostStore = create<PostStore>()((set, get) => ({
  description: '',
  images: [],
  uncompressed: false,
  setUncompressed: (value) => set({ uncompressed: value }),
  imageLayout: 'grid',
  setImageLayout: (value) => set({ imageLayout: value }),
  videos: [],
  music: [],
  pickedMusic: [],
  pickedVideos: [],
  error_create: '',
  createdPost: null,
  uploadProgress: null,
  clearCreatedPost() {
    set(() => ({ createdPost: null }))
  },
  setError(message) {
    set(() => ({ error_create: message }))
  },
  changeText(description) {
    if (description.length > 255) return
    set(() => ({ description }))
  },
  fetchBookmarks: async (page: number, limit: number) => {
    const { data } = await client.query({ query: BOOKMARKS, variables: { limit, page }, fetchPolicy: 'network-only' })
    return (data.getBookmarks ?? []).map(toPost)
  },
  fetchPostsFeed: async (page: number, limit: number) => {
    const { data } = await client.query({
      query: POSTS,
      variables: { limit, page },
      fetchPolicy: 'network-only',
    })

    return (data.getPosts ?? []).map(toPost)
  },
  fetchPostsProfile: async (id: number, page: number, limit: number, kind: WallKind = 'all', search = '') => {
    const { data } = await client.query({
      query: POST_BY_USER,
      variables: { id, limit, page, kind, search: search.trim() || null },
      fetchPolicy: 'network-only',
    })

    return (data.getPostsByUser ?? []).map(toPost)
  },
  fetchPostsCommunity: async (id: number, page: number, limit: number) => {
    const { data } = await client.query({
      query: POSTS_BY_COMMUNITY,
      variables: { id, limit, page },
      fetchPolicy: 'network-only',
    })
    return (data.getCommunityPosts ?? []).map(toPost)
  },
  fetchPostsByTag: async (tag: string, page: number, limit: number) => {
    const { data } = await client.query({
      query: POSTS_BY_TAG,
      variables: { tag, limit, page },
      fetchPolicy: 'network-only',
    })
    return (data.getPostsByTag ?? []).map(toPost)
  },
  setFiles: async (fileList) => {
    get().setError('')
    // Сжимаем при отправке: до неё можно включить «Без сжатия»
    const files = Array.from(fileList)
    // Картинки тоже входят в тот же запрос, что и видео
    const problem = validateUpload(files, [...get().images, ...get().videos])
    if (problem) return get().setError(problem)
    set((state) => ({ images: [...state.images, ...files] }))
  },

  removeImage: (image) => {
    const array = get().images.filter((item) => item !== image)
    set(() => ({
      images: array,
    }))
  },
  setVideoFiles: (fileList) => {
    get().setError('')
    const files = Array.from(fileList)
    const problem = validateUpload(files, [...get().images, ...get().videos])
    if (problem) return get().setError(problem)
    set((state) => ({ videos: [...state.videos, ...files] }))
  },
  removeVideo: (video) => {
    set(() => ({ videos: get().videos.filter((item) => item !== video) }))
  },
  setMusicFiles: (fileList) => {
    get().setError('')
    const files = Array.from(fileList)
    const notAudio = files.find((file) => !file.type.startsWith('audio/'))
    if (notAudio) return get().setError(`«${notAudio.name}» — это не аудио`)
    const tooBig = files.find((file) => file.size > MAX_FILE_BYTES)
    if (tooBig) return get().setError(`«${tooBig.name}» больше 2 ГБ`)
    if (get().music.length + get().pickedMusic.length + files.length > MAX_POST_TRACKS) {
      return get().setError(`К записи можно прикрепить не больше ${MAX_POST_TRACKS} треков`)
    }
    const problem = validateUpload(files, [...get().images, ...get().videos, ...get().music])
    if (problem) return get().setError(problem)
    set((state) => ({ music: [...state.music, ...files] }))
  },
  removeMusic: (file) => {
    set(() => ({ music: get().music.filter((item) => item !== file) }))
  },
  pickMusic: (tracks: PickedTrack[]) => {
    const rest = MAX_POST_TRACKS - get().music.length
    set((state) => ({ pickedMusic: tracks.slice(0, Math.max(rest, 0)), music: state.music }))
  },
  pickVideos: (videos: PickedVideo[]) => {
    set(() => ({ pickedVideos: videos }))
  },
  unpickVideo: (id) => {
    set(() => ({ pickedVideos: get().pickedVideos.filter((item) => item.id !== id) }))
  },
  unpickMusic: (id) => {
    set(() => ({ pickedMusic: get().pickedMusic.filter((item) => item.id !== id) }))
  },
  send: async (schemaFn, owner, communityId) => {
    const hasImages = get().images.length > 0
    const hasVideos = get().videos.length > 0
    const hasMusic = get().music.length > 0 || get().pickedMusic.length > 0
    const hasPicked = get().pickedVideos.length > 0
    const pollDraft = usePollDraft.getState()
    const pollProblem = draftProblem(pollDraft)
    if (pollProblem) return get().setError(pollProblem)
    const poll = draftInput(pollDraft)
    if (!get().description.trim() && !hasImages && !hasVideos && !hasMusic && !hasPicked && !poll) return
    const hasUploads = hasImages || hasVideos || get().music.length > 0
    // Прогресс показываем только когда есть что загружать
    if (hasUploads) set({ uploadProgress: 0 })
    try {
      const uncompressed = get().uncompressed && hasImages
      const images = uncompressed ? get().images : await Promise.all(get().images.map((f) => compressSafe(f)))
      const res = await schemaFn({
        variables: {
          owner,
          description: get().description,
          images,
          uncompressed,
          videos: get().videos,
          communityId,
          music: get().music,
          musicIds: get().pickedMusic.map((track) => track.id),
          videoIds: get().pickedVideos.map((video) => video.id),
          poll,
          imageLayout: get().imageLayout,
        },
        context: hasUploads
          ? {
              fetchOptions: { onProgress: (event: UploadProgressEvent) => set({ uploadProgress: toPercent(event) }) },
            }
          : undefined,
      })
      const created = res?.data?.createPost as RawPost | null | undefined
      usePollDraft.getState().reset()
      set(() => ({
        description: '',
        images: [],
        uncompressed: false,
        imageLayout: 'grid',
        videos: [],
        music: [],
        pickedMusic: [],
        pickedVideos: [],
        error: '',
        createdPost: created ? toPost(created) : null,
      }))
    } catch {
      // Ошибку показывает MakePost из состояния самой мутации
    } finally {
      set({ uploadProgress: null })
    }
  },
  handleHeight: (e) => {
    get().changeText(e.target.value)
    const el = e.target
    if (el) {
      el.style.height = '45px'
      el.style.height = el.scrollHeight + 'px'
    }
  },
  handleKeydown: ({ key, shiftKey }, createPost, owner) => {
    if (key === 'Enter' && !shiftKey) return get().send(createPost, owner)
  },
}))
/** Сжатие, которое не мешает отправке: формат, который браузер не открывает (heic и т. п.), уходит как есть. */
async function compressSafe(file: File): Promise<File> {
  try {
    return await compress(file)
  } catch {
    return file
  }
}

async function compress(file: File, maxSide = 1920, quality = 0.8): Promise<File> {
  if (file.type === 'image/gif') return file // gif не трогаем, анимацию испортим

  const bitmap = await createImageBitmap(file)
  const scale = Math.min(1, maxSide / Math.max(bitmap.width, bitmap.height))
  const w = Math.round(bitmap.width * scale)
  const h = Math.round(bitmap.height * scale)

  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas 2d недоступен')
  ctx.drawImage(bitmap, 0, 0, w, h)
  bitmap.close()

  const blob = await new Promise<Blob>((resolve, reject) =>
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('не удалось сжать изображение'))), 'image/webp', quality),
  )
  return new File([blob], file.name, { type: 'image/webp' })
}
