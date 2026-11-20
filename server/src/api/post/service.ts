// import { io } from '@/index'
import { createGraphQLError } from 'graphql-yoga'

import { storagePath } from '@/config'
import prisma from '@/db/db'
import { Post, PostImage } from '@/db/models/post-model'
import { transcodeWorker } from '@/media'

import { articleFiles } from '../article/content'
import {
  canManageContent,
  canModerate,
  canPublish,
  canViewCommunity,
  isBanned,
  isCommunityMember,
} from '../community/access'
import AudioStorageService from '../music/audio-service'
import MusicController from '../music/controller'
import VideoService from '../video/service'
import VideoStorageService from '../video/video-service'
import FileStorageService, { SaveImage } from './file-service'
import { PostCounts, countViews, postCounts, searchPostIds } from './queries'
import { canSeePost, visiblePostsWhere } from './visibility'

const MAX_PAGE_LIMIT = 50
/** Сколько треков можно прикрепить к одной записи. */
export const MAX_POST_TRACKS = 10

const userSel = { select: { id: true, avatar: true, login: true } }
const MAX_DESCRIPTION = 2000
const MAX_VIEW_IDS = 50
export const REPORT_REASONS = ['spam', 'abuse', 'adult', 'violence', 'other']

/** Что подгружать вместе с постом: картинки, автор, счётчики, исходный пост репоста и личные признаки просматривающего. */
/** Отметки «сохранено» просматривающим для картинок и видео поста. */
const savedBy = (viewerId?: number) =>
  viewerId ? { savedBy: { where: { userId: viewerId }, select: { id: true }, take: 1 } } : {}

const postInclude = (viewerId?: number) => ({
  images: viewerId ? { include: savedBy(viewerId) } : true,
  videos: { include: { user: userSel, ...savedBy(viewerId) } },
  user: userSel,
  article: { select: { id: true, title: true, cover: true, excerpt: true } },
  music: { include: { user: userSel }, orderBy: { id: 'asc' as const } },
  community: { select: { id: true, name: true, avatar: true } },
  repostOf: {
    select: {
      id: true,
      description: true,
      date: true,
      user: userSel,
      images: true,
      videos: { include: { user: userSel } },
    },
  },
  // Личные признаки (лайк, закладка) нужны только вошедшему пользователю
  ...(viewerId
    ? {
        likes: { where: { userId: viewerId }, select: { id: true }, take: 1 },
        bookmarks: { where: { userId: viewerId }, select: { id: true }, take: 1 },
      }
    : {}),
})

/** Превращает связь savedBy у картинок и видео поста в булево поле saved. Тип поста не меняется. */
const attachSaved = <P extends object>(post: P): P => {
  const mark = (items: unknown) =>
    Array.isArray(items)
      ? items.map(({ savedBy: saved, ...item }: { savedBy?: { id: number }[] }) => ({
          ...item,
          saved: (saved?.length ?? 0) > 0,
        }))
      : items
  const { images, videos } = post as { images?: unknown; videos?: unknown }
  return { ...post, ...(images ? { images: mark(images) } : {}), ...(videos ? { videos: mark(videos) } : {}) }
}

/** Вид стены профиля: все записи, только собственные (без репостов) или архив. */
export type WallKind = 'all' | 'own' | 'archive'
export const WALL_KINDS: WallKind[] = ['all', 'own', 'archive']

class PostService {
  /** Добавляет к посту счётчики и личные признаки просматривающего (лайк, закладка). */
  static withStats<T extends { likes?: { id: number }[]; bookmarks?: { id: number }[] }>(post: T, counts?: PostCounts) {
    const { likes, bookmarks, ...rest } = post
    return {
      ...attachSaved(rest),
      likesCount: counts?.likes ?? 0,
      commentsCount: counts?.comments ?? 0,
      repostsCount: counts?.reposts ?? 0,
      liked: (likes?.length ?? 0) > 0,
      bookmarked: (bookmarks?.length ?? 0) > 0,
    }
  }

  /** withStats для списка постов: счётчики всех постов страницы читаются одним запросом. */
  static async withStatsAll<T extends { id: number; likes?: { id: number }[]; bookmarks?: { id: number }[] }>(
    posts: T[],
  ) {
    const counts = await postCounts(posts.map((post) => post.id))
    return posts.map((post) => PostService.withStats(post, counts.get(post.id)))
  }

  /**
   * Посты ленты или стены профиля. kind работает на стене (userId задан):
   * all — все записи, own — только собственные без репостов, archive — архив, виден лишь самому автору.
   * Архивные посты не попадают ни в ленту, ни в «Главную» и «Мои посты», даже у автора.
   */
  async find(limit: number, page: number, userId?: number, viewerId?: number, search?: string, kind: WallKind = 'all') {
    // Чужой архив не показываем никому: пустой ответ, а не ошибка, чтобы не выдавать наличие архива
    if (kind === 'archive' && (!userId || viewerId !== userId)) return []
    // Защита от запросов вида limit = 1000000 и отрицательных значений
    const take = Math.min(Math.max(Math.trunc(limit) || 1, 1), MAX_PAGE_LIMIT)
    const skip = Math.max(Math.trunc(page) || 0, 0) * take
    if (search) {
      // Поиск по тексту — на SQL (см. searchPostIds), сами посты подгружаются по найденным id в том же порядке
      const ids = await searchPostIds({
        search,
        userId,
        archived: kind === 'archive',
        ownOnly: kind === 'own',
        take,
        skip,
      })
      const found = await Post.findMany({ where: { id: { in: ids } }, include: postInclude(viewerId) })
      const byId = new Map(found.map((post) => [post.id, post]))
      return await PostService.withStatsAll(ids.flatMap((id) => byId.get(id) ?? []))
    }
    const posts = await Post.findMany({
      take,
      skip,
      where: {
        // На стене человека нет записей, которые он написал от имени сообщества
        ...(userId ? { owner: userId, communityId: null } : {}),
        archived: kind === 'archive',
        suggested: false,
        // Общая лента и поиск не показывают записи закрытых сообществ
        ...(userId ? {} : { OR: [{ communityId: null }, { community: { isClosed: false } }] }),
        ...(kind === 'own' ? { repostOfId: null } : {}),
      },
      // На странице автора закреплённый пост идёт первым
      orderBy: userId ? [{ pinned: 'desc' as const }, { id: 'desc' as const }] : [{ id: 'desc' as const }],
      include: postInclude(viewerId),
    })
    return await PostService.withStatsAll(posts)
  }

  /** Стена сообщества: закреплённая запись первой, архивные не показываются. */
  async findByCommunity(communityId: number, limit: number, page: number, viewerId?: number) {
    // Закрытое сообщество показывает стену только участникам
    if (!(await canViewCommunity(communityId, viewerId))) return []
    const take = Math.min(Math.max(Math.trunc(limit) || 1, 1), MAX_PAGE_LIMIT)
    const skip = Math.max(Math.trunc(page) || 0, 0) * take
    const posts = await Post.findMany({
      take,
      skip,
      where: { communityId, archived: false, suggested: false },
      orderBy: [{ pinned: 'desc' as const }, { id: 'desc' as const }],
      include: postInclude(viewerId),
    })
    return await PostService.withStatsAll(posts)
  }

  /** Предложенные записи, ожидающие решения администратора (старые первыми). */
  async findSuggested(communityId: number, adminId: number, limit: number, page: number) {
    if (!(await canModerate(communityId, adminId))) throw createGraphQLError('Нет доступа')
    const take = Math.min(Math.max(Math.trunc(limit) || 1, 1), MAX_PAGE_LIMIT)
    const skip = Math.max(Math.trunc(page) || 0, 0) * take
    const posts = await Post.findMany({
      take,
      skip,
      where: { communityId, suggested: true },
      orderBy: { id: 'asc' },
      include: postInclude(adminId),
    })
    return await PostService.withStatsAll(posts)
  }

  /** Принять предложенную запись (она появится на стене) или отклонить (будет удалена). Возвращает автора записи. */
  async reviewSuggested(adminId: number, postId: number, approve: boolean) {
    const post = await Post.findUnique({ where: { id: postId } })
    if (!post || !post.suggested || !post.communityId) throw createGraphQLError('Предложенная запись не найдена')
    if (!(await canModerate(post.communityId, adminId))) throw createGraphQLError('Нет доступа')
    if (approve) {
      // Дата обновляется: запись появляется на стене в момент одобрения
      await Post.update({ where: { id: postId }, data: { suggested: false, date: new Date() } })
    } else {
      await this.remove(postId, adminId)
    }
    return { authorId: post.owner, communityId: post.communityId }
  }

  /** Один пост; null, если его нет или он в архиве у другого автора. */
  async findOne(id: number, viewerId?: number) {
    const post = await Post.findUnique({ where: { id }, include: postInclude(viewerId) })
    if (!post || (post.archived && post.owner !== viewerId)) return null
    // Предложенную запись видят только автор и администраторы сообщества
    if (post.suggested && post.owner !== viewerId) {
      if (!viewerId || !post.communityId || !(await canModerate(post.communityId, viewerId))) return null
    }
    // Запись закрытого сообщества — только его участникам
    if (post.communityId && !(await canViewCommunity(post.communityId, viewerId))) return null
    return PostService.withStats(post, (await postCounts([post.id])).get(post.id))
  }

  /** Закладки пользователя, новые посты сверху. Чужие посты из архива не показываются. */
  async findBookmarked(viewerId: number, limit: number, page: number) {
    const take = Math.min(Math.max(Math.trunc(limit) || 1, 1), MAX_PAGE_LIMIT)
    const skip = Math.max(Math.trunc(page) || 0, 0) * take
    const posts = await Post.findMany({
      take,
      skip,
      where: {
        bookmarks: { some: { userId: viewerId } },
        AND: [{ OR: [{ archived: false }, { owner: viewerId }] }, visiblePostsWhere(viewerId)],
      },
      orderBy: { id: 'desc' },
      include: postInclude(viewerId),
    })
    return await PostService.withStatsAll(posts)
  }

  /** Править запись может автор; запись на стене сообщества — ещё и любой администратор сообщества. */
  private async canManage(post: { owner: number; communityId: number | null }, userId: number) {
    if (post.owner === userId) return true
    return post.communityId !== null && (await canManageContent(post.communityId, userId))
  }

  private async own(userId: number, id: number) {
    const post = await Post.findUnique({
      where: { id },
      include: {
        images: { select: { id: true } },
        videos: { select: { id: true } },
        article: { select: { id: true } },
      },
    })
    if (!post) throw createGraphQLError('Пост не найден')
    if (!(await this.canManage(post, userId))) throw createGraphQLError('Нет доступа')
    return post
  }

  async edit(userId: number, id: number, description: string) {
    const post = await this.own(userId, id)
    if (post.article) throw createGraphQLError('Статью можно править только в редакторе статей')
    const clean = description.trim()
    if (clean.length > MAX_DESCRIPTION) throw createGraphQLError(`Текст длиннее ${MAX_DESCRIPTION} символов`)
    if (!clean && post.images.length === 0 && post.videos.length === 0 && !post.repostOfId)
      throw createGraphQLError('Пост не может быть пустым')
    await Post.update({ where: { id }, data: { description: clean, editedAt: new Date() } })
    return await this.findOne(id, userId)
  }

  /** Закрепляет пост на странице автора; закреплённым может быть только один. */
  async pin(userId: number, id: number, pinned: boolean) {
    const post = await this.own(userId, id)
    if (pinned && post.archived) throw createGraphQLError('Пост в архиве: сначала верните его')
    if (pinned) {
      // Закреплённая запись одна: у человека на стене или у сообщества
      const scope = post.communityId ? { communityId: post.communityId } : { owner: userId, communityId: null }
      await Post.updateMany({ where: { ...scope, pinned: true }, data: { pinned: false } })
    }
    await Post.update({ where: { id }, data: { pinned } })
    return true
  }

  async archive(userId: number, id: number, archived: boolean) {
    await this.own(userId, id)
    // В архиве пост не может оставаться закреплённым
    await Post.update({ where: { id }, data: { archived, ...(archived ? { pinned: false } : {}) } })
    return true
  }

  async bookmark(userId: number, id: number, bookmarked: boolean) {
    if (bookmarked) {
      const post = await this.findOne(id, userId)
      if (!post) throw createGraphQLError('Пост не найден')
      await prisma.bookmark.upsert({
        where: { userId_postId: { userId, postId: id } },
        create: { userId, postId: id },
        update: {},
      })
    } else {
      await prisma.bookmark.deleteMany({ where: { userId, postId: id } })
    }
    return true
  }

  async report(userId: number, id: number, reason: string) {
    if (!REPORT_REASONS.includes(reason)) throw createGraphQLError('Выберите причину жалобы')
    const post = await Post.findUnique({ where: { id }, select: { owner: true } })
    if (!post) throw createGraphQLError('Пост не найден')
    if (post.owner === userId) throw createGraphQLError('Нельзя пожаловаться на свой пост')
    await prisma.postReport.upsert({
      where: { userId_postId: { userId, postId: id } },
      create: { userId, postId: id, reason },
      update: { reason },
    })
    return true
  }

  /** Репост на свою страницу с необязательным комментарием. Репост репоста ссылается на исходный пост. */
  async repost(userId: number, id: number, comment?: string | null) {
    const source = await Post.findUnique({ where: { id } })
    if (!source || !(await canSeePost(id, userId))) throw createGraphQLError('Пост не найден')
    if (!source.repostOfId && source.repostDeleted) throw createGraphQLError('Исходный пост удалён')
    const rootId = source.repostOfId ?? source.id
    const root = source.repostOfId ? await Post.findUnique({ where: { id: rootId } }) : source
    if (!root || !(await canSeePost(root.id, userId))) throw createGraphQLError('Исходный пост недоступен')
    const text = (comment ?? '').trim()
    if (text.length > MAX_DESCRIPTION) throw createGraphQLError(`Текст длиннее ${MAX_DESCRIPTION} символов`)
    const created = await Post.create({ data: { owner: userId, description: text, repostOfId: rootId } })
    return { post: await this.findOne(created.id, userId), rootOwner: root.owner, rootId }
  }

  /**
   * Засчитывает просмотры постов вошедшим пользователем: один человек даёт посту не больше одного просмотра.
   * Автор своих постов просмотры не накручивает, архивные и несуществующие посты пропускаются.
   * Возвращает актуальные счётчики по всем запрошенным постам (в том числе по тем, где просмотр не засчитан).
   */
  async view(userId: number, ids: number[]) {
    const list = [...new Set(ids)].slice(0, MAX_VIEW_IDS)
    if (list.length === 0) return []
    const posts = await Post.findMany({
      where: { id: { in: list }, archived: false, ...visiblePostsWhere(userId) },
      select: { id: true, owner: true },
    })
    // Запись просмотра и счётчик меняются вместе: счётчик растёт, только если запись новая
    await countViews(
      userId,
      posts.filter((post) => post.owner !== userId).map((post) => post.id),
    )
    return await Post.findMany({ where: { id: { in: posts.map((p) => p.id) } }, select: { id: true, views: true } })
  }

  async create(
    owner: number,
    description: string,
    images?: File[],
    videos?: File[],
    communityId?: number | null,
    music?: File[],
    musicIds?: number[],
    videoIds?: number[],
  ) {
    const trackCount = (music?.length ?? 0) + (musicIds?.length ?? 0)
    if (trackCount > MAX_POST_TRACKS)
      throw createGraphQLError(`К записи можно прикрепить не больше ${MAX_POST_TRACKS} треков`)
    // Администратор публикует сразу, участник предлагает запись на модерацию
    let suggested = false
    if (communityId && !(await canPublish(communityId, owner))) {
      if (await isBanned(communityId, owner)) throw createGraphQLError('Вы в чёрном списке сообщества')
      if (!(await isCommunityMember(communityId, owner))) {
        throw createGraphQLError('Предлагать записи могут только участники сообщества')
      }
      suggested = true
    }
    const storage = new FileStorageService(storagePath)
    const videoStorage = new VideoStorageService(storagePath)
    // Файлы сохраняем до записи в БД; если запись не удалась, удаляем их, чтобы не копить мусор
    let postImages: SaveImage[] = []
    let postVideos: Awaited<ReturnType<VideoStorageService['save']>>[] = []
    const audioStorage = new AudioStorageService(storagePath)
    let pickedVideos: {
      title: string
      file: string
      size: number
      type: string
      fileAv1: string
      transcode: string
    }[] = []
    const postTracks: { title: string; artist: string; file: string; size: number }[] = []
    const uploadedTracks: string[] = []
    try {
      postImages = images?.length ? await Promise.all(images.map((image) => storage.saveImage(image, 'posts/'))) : []
      postVideos = videos?.length ? await Promise.all(videos.map((video) => videoStorage.save(video))) : []
      // Треки: загруженные файлы и копии из своей музыки (файл общий, в хранилище не дублируется)
      for (const file of music ?? []) {
        const saved = await audioStorage.save(file)
        uploadedTracks.push(saved.file)
        postTracks.push({
          title:
            file.name
              .replace(/\.[^.]+$/, '')
              .trim()
              .slice(0, 100) || 'Без названия',
          artist: 'Неизвестный исполнитель',
          file: saved.file,
          size: saved.size,
        })
      }
      if (musicIds?.length) {
        const own = await prisma.music.findMany({
          where: { id: { in: musicIds }, owner, communityId: null, postId: null, file: { not: '' } },
        })
        if (own.length !== new Set(musicIds).size) throw createGraphQLError('Выберите треки из своей музыки')
        postTracks.push(...own.map((t) => ({ title: t.title, artist: t.artist, file: t.file, size: t.size })))
      }
      // Видео из своей коллекции прикрепляются копиями записи: файл общий
      if (videoIds?.length) {
        const own = await prisma.video.findMany({
          where: { id: { in: videoIds }, ownerId: owner, postId: null, communityId: null },
        })
        if (own.length !== new Set(videoIds).size) throw createGraphQLError('Выберите видео из своей коллекции')
        // Копия записи разделяет и файл, и результат сжатия: второй раз то же видео не кодируем
        pickedVideos = own.map((v) => ({
          title: v.title,
          file: v.file,
          size: v.size,
          type: v.type,
          fileAv1: v.fileAv1,
          transcode: v.transcode,
        }))
      }
      // Пост, картинки, видео и треки создаются одним вложенным запросом, Prisma выполняет его атомарно
      const post = await Post.create({
        data: {
          owner,
          description,
          communityId: communityId || null,
          suggested,
          images: {
            create: postImages.map((info) => ({
              high: info.high,
              medium: info.medium,
              small: info.small,
              vertical: info.vertical,
              type: info.type,
            })),
          },
          music: { create: postTracks.map((track) => ({ ...track, owner })) },
          videos: {
            create: [
              // Новые файлы встают в очередь сжатия, копии своих видео берут готовый результат
              ...postVideos.map((info) => ({ ...info, fileAv1: '', transcode: 'pending' })),
              ...pickedVideos,
            ].map((info) => ({
              ownerId: owner,
              title: info.title,
              file: info.file,
              size: info.size,
              type: info.type,
              fileAv1: info.fileAv1,
              transcode: info.transcode,
            })),
          },
        },
        include: {
          images: true,
          videos: { include: { user: userSel } },
          music: { include: { user: userSel }, orderBy: { id: 'asc' as const } },
          community: { select: { id: true, name: true, avatar: true } },
          user: {
            select: {
              id: true,
              avatar: true,
              login: true,
            },
          },
        },
      })
      if (postVideos.length) transcodeWorker.nudge()
      return { post, images: post.images, videos: post.videos }
    } catch (error) {
      if (postImages.length) await storage.removeFiles(postImages)
      await Promise.all(postVideos.map((video) => videoStorage.remove(video.file)))
      await Promise.all(uploadedTracks.map((file) => audioStorage.remove(file).catch(() => undefined)))
      throw error
    }
  }
  // async getNewPosts(lastPostId: number) {
  //   return await Post.findMany({
  //     where: {
  //       id: { gt: lastPostId }, // Посты с ID больше последнего
  //     },
  //     orderBy: { id: 'desc' },
  //     include: {
  //       images: true,
  //       user: {
  //         select: {
  //           id: true,
  //           avatar: true,
  //           login: true,
  //         },
  //       },
  //     },
  //   });
  // }

  async remove(post_id: number, userId: number): Promise<boolean> {
    const storageService = new FileStorageService(storagePath)
    const post = await Post.findUnique({
      where: { id: post_id },
      include: { images: true, videos: true },
    })
    if (!post) throw createGraphQLError('Пост не найден')
    // Удалять можно свои посты, а на стене сообщества — любому его администратору
    if (!(await this.canManage(post, userId))) throw createGraphQLError('Нет доступа')
    // Файлы статьи нужно собрать до удаления записи: вместе с постом удалится и она
    const trackFiles = (await prisma.music.findMany({ where: { postId: post_id }, select: { file: true } })).map(
      (t) => t.file,
    )
    const articleToClean = await prisma.article.findUnique({ where: { postId: post_id } })
    const filesToRemove = articleToClean ? articleFiles(articleToClean) : []
    try {
      if (post.images && post.images.length > 0) {
        const removalPromises = post.images.map(async (item) => {
          const otherPostsWithImage = await PostImage.findMany({
            where: {
              medium: item.medium,
              postId: { not: post_id },
            },
          })
          if (otherPostsWithImage.length === 0) await storageService.removeFiles(item)
        })
        await Promise.all(removalPromises)
        await PostImage.deleteMany({
          where: { postId: post_id },
        })
      }
      // Репосты этого поста остаются, но показывают «исходный пост удалён»
      await Post.updateMany({ where: { repostOfId: post_id }, data: { repostDeleted: true } })
      await Post.delete({
        where: { id: post_id },
      })
      // Файлы видео записи: удаляются, если ролик не прикреплён к другим записям или не лежит в коллекции
      await VideoService.removeFilesIfUnused(post.videos.flatMap((video) => [video.file, video.fileAv1]))
      // Треки записи удалились вместе с ней: их файлы нужны, только если трек есть в чьём-то профиле
      await MusicController.removeFilesIfUnused(trackFiles)
      if (filesToRemove.length) {
        await storageService
          .removeFiles(filesToRemove)
          .catch((error) => console.error('Не удалось удалить файлы статьи', post_id, error))
      }
      return true
    } catch (error) {
      console.error('Error removing post:', error)
      throw error
    }
  }
}
export default new PostService()
