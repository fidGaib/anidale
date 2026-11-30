import { describe, expect, it } from 'vitest'

import { CommentItem, addComment, removeComment, replaceComment, repliesLabel, toComment, withReplies } from './model'

const user = (id: number) => ({ id, login: `u${id}`, avatar: '' })

const make = (id: number, rootId: number | null = null, extra: Partial<CommentItem> = {}): CommentItem => ({
  ...toComment({ id, text: `c${id}`, postId: 1, rootId, user: user(id) }),
  ...extra,
})

describe('комментарии: ветки', () => {
  it('toComment переносит адресата, пометку правки и ответы', () => {
    const c = toComment({
      id: 5,
      text: 'да',
      date: '2026-11-29T10:00:00Z',
      editedAt: '2026-11-29T11:00:00Z',
      rootId: 1,
      parentId: 3,
      user: user(2),
      replyTo: user(3),
      replies: null,
    })
    expect(c.replyTo?.login).toBe('u3')
    expect(c.editedAt).toBeGreaterThan(c.date)
    expect(c.replies).toEqual([])
    expect(toComment({ id: 1, deleted: true, user: null }).user).toBeNull()
  })

  it('корневой встаёт наверх, ответ — в конец своей ветки', () => {
    let list = [make(1, null, { repliesCount: 1, replies: [make(2, 1)] })]
    list = addComment(list, make(3))
    expect(list.map((c) => c.id)).toEqual([3, 1])
    list = addComment(list, make(4, 1))
    expect(list[1].replies.map((c) => c.id)).toEqual([2, 4])
    expect(list[1].repliesCount).toBe(2)
    // повтор с сокета не удваивает
    expect(addComment(list, make(4, 1))[1].repliesCount).toBe(2)
  })

  it('правка меняет текст и пометку', () => {
    const list = [make(1, null, { replies: [make(2, 1)], repliesCount: 1 })]
    const edited = replaceComment(list, { ...make(2, 1), text: 'новое', editedAt: 10 })
    expect(edited[0].replies[0]).toMatchObject({ text: 'новое', editedAt: 10 })
    const root = replaceComment(list, { ...make(1), text: 'корень', editedAt: 11, replies: [] })
    expect(root[0].replies).toHaveLength(1)
    expect(root[0].text).toBe('корень')
  })

  it('удалённый корень с ответами остаётся «удалён», без ответов — исчезает', () => {
    let list = [make(1, null, { replies: [make(2, 1)], repliesCount: 1 }), make(3)]
    list = removeComment(list, 1)
    expect(list[0]).toMatchObject({ id: 1, deleted: true, user: null, text: '' })
    list = removeComment(list, 3)
    expect(list.map((c) => c.id)).toEqual([1])
    // ушёл последний ответ — уходит и удалённый корень
    expect(removeComment(list, 2)).toEqual([])
    // с сервера пришло явное «удалён совсем»
    expect(removeComment([make(1, null, { repliesCount: 2 })], 1, false)).toEqual([])
  })

  it('подгрузка ответов без повторов и с проверкой счётчика', () => {
    const root = make(1, null, { replies: [make(2, 1)], repliesCount: 5 })
    const more = withReplies(root, [make(2, 1), make(3, 1)], false)
    expect(more.replies.map((c) => c.id)).toEqual([2, 3])
    expect(more.repliesCount).toBe(5)
    expect(withReplies(root, [make(3, 1)], true).repliesCount).toBe(2)
  })

  it('склонение числа ответов', () => {
    expect(repliesLabel(1)).toBe('1 ответ')
    expect(repliesLabel(3)).toBe('3 ответа')
    expect(repliesLabel(5)).toBe('5 ответов')
    expect(repliesLabel(11)).toBe('11 ответов')
    expect(repliesLabel(22)).toBe('22 ответа')
  })
})
