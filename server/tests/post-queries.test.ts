import { beforeEach, describe, expect, it } from 'vitest'

import PostService from '@/api/post/service'
import SearchController from '@/api/search/controller'

import { createPost, createUsers, prisma, resetDb } from './helpers'

// Запросы постов, переписанные на SQL ради нагрузки (src/api/post/queries.ts): поведение то же, что у Prisma
describe('посты: счётчики, поиск и просмотры', () => {
  let author: Awaited<ReturnType<typeof createUsers>>[number]
  let reader: typeof author
  let other: typeof author

  beforeEach(async () => {
    await resetDb()
    ;[author, reader, other] = await createUsers(3)
  })

  it('лента отдаёт счётчики лайков, комментариев и репостов каждого поста', async () => {
    const popular = await createPost(author.id, 'популярный')
    const quiet = await createPost(author.id, 'тихий')
    await prisma.like.createMany({
      data: [
        { userId: reader.id, postId: popular.id },
        { userId: other.id, postId: popular.id },
      ],
    })
    await prisma.comment.createMany({
      data: [
        { userId: reader.id, postId: popular.id, text: 'a' },
        { userId: reader.id, postId: popular.id, text: 'b' },
        { userId: other.id, postId: popular.id, text: 'c' },
      ],
    })
    await PostService.repost(reader.id, popular.id)

    const feed = await PostService.find(10, 0, undefined, reader.id)
    const byId = new Map(feed.map((post) => [post.id, post]))
    expect(byId.get(popular.id)).toMatchObject({ likesCount: 2, commentsCount: 3, repostsCount: 1, liked: true })
    expect(byId.get(quiet.id)).toMatchObject({ likesCount: 0, commentsCount: 0, repostsCount: 0, liked: false })
    expect(await PostService.findOne(popular.id)).toMatchObject({ likesCount: 2, commentsCount: 3, repostsCount: 1 })
  })

  // % и _ — подстановочные знаки, как было у `contains` Prisma (он их не экранирует)
  it('поиск по тексту не зависит от регистра; % и _ работают как подстановочные знаки', async () => {
    const upper = await createPost(author.id, 'Смотрим АНИМЕ вечером')
    const lower = await createPost(other.id, 'новое аниме вышло')
    await createPost(author.id, 'про кино')
    const under = await createPost(author.id, 'файл my_file.txt')
    const anyChar = await createPost(author.id, 'файл myXfile')

    const ids = async (query: string) => (await SearchController.search(query, 'posts', 10, 0)).posts.map((p) => p.id)
    expect(await ids('аНиМе')).toEqual([lower.id, upper.id])
    expect((await SearchController.search('аниме', 'posts', 10, 0)).postsTotal).toBe(2)
    expect(await ids('my_file')).toEqual([anyChar.id, under.id])
    expect(await ids('смотрим%вечером')).toEqual([upper.id])
    expect((await SearchController.search('%', 'posts', 10, 0)).postsTotal).toBe(5)
  })

  it('поиск идёт постранично от новых к старым, предложенные записи не находит', async () => {
    const posts = []
    for (let i = 0; i < 5; i++) posts.push(await createPost(author.id, `серия ${i}`))
    await createPost(author.id, 'серия на модерации', { suggested: true })

    const first = await PostService.find(2, 0, undefined, reader.id, 'серия')
    const second = await PostService.find(2, 1, undefined, reader.id, 'серия')
    expect(first.map((p) => p.id)).toEqual([posts[4].id, posts[3].id])
    expect(second.map((p) => p.id)).toEqual([posts[2].id, posts[1].id])
    expect((await SearchController.search('серия', 'posts', 10, 0)).postsTotal).toBe(5)
  })

  it('поиск по стене: только записи автора, закреплённая первой; own без репостов; архив виден только автору', async () => {
    const old = await createPost(author.id, 'финал старый')
    const pinned = await createPost(author.id, 'финал закреплённый')
    const fresh = await createPost(author.id, 'финал новый')
    await createPost(other.id, 'финал чужой')
    const archived = await createPost(author.id, 'финал в архиве', { archived: true })
    await PostService.pin(author.id, pinned.id, true)
    const { post: repost } = await PostService.repost(
      author.id,
      (await createPost(other.id, 'исходник')).id,
      'финал репост',
    )

    const wall = await PostService.find(10, 0, author.id, reader.id, 'финал')
    expect(wall.map((p) => p.id)).toEqual([pinned.id, repost?.id, fresh.id, old.id])
    const own = await PostService.find(10, 0, author.id, reader.id, 'финал', 'own')
    expect(own.map((p) => p.id)).toEqual([pinned.id, fresh.id, old.id])
    expect((await PostService.find(10, 0, author.id, author.id, 'финал', 'archive')).map((p) => p.id)).toEqual([
      archived.id,
    ])
    expect(await PostService.find(10, 0, author.id, reader.id, 'финал', 'archive')).toEqual([])
  })

  it('просмотр засчитывается один раз на человека, без автора и архива', async () => {
    const a = await createPost(author.id, 'a')
    const b = await createPost(author.id, 'b')
    const archived = await createPost(author.id, 'c', { archived: true })
    const mine = await createPost(reader.id, 'свой')

    const result = await PostService.view(reader.id, [a.id, b.id, a.id, archived.id, mine.id, 999_999])
    expect(result.sort((x, y) => x.id - y.id)).toEqual([
      { id: a.id, views: 1 },
      { id: b.id, views: 1 },
      { id: mine.id, views: 0 },
    ])
    // Повтор и параллельные запросы того же человека счётчик не двигают, другой человек — двигает
    await Promise.all([PostService.view(reader.id, [a.id, b.id]), PostService.view(reader.id, [b.id, a.id])])
    await PostService.view(other.id, [b.id, a.id])

    const views = await prisma.post.findMany({
      where: { id: { in: [a.id, b.id, archived.id] } },
      orderBy: { id: 'asc' },
    })
    expect(views.map((p) => p.views)).toEqual([2, 2, 0])
    expect(await prisma.postView.count()).toBe(4)
    expect(await PostService.view(reader.id, [])).toEqual([])
  })
})
