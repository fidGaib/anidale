import { beforeEach, describe, expect, it } from 'vitest'

import { draftInput, draftProblem, isClosed, percent, toPoll, usePollDraft, usePolls, votersLabel, withResults } from './model'

const raw = {
  id: 1,
  postId: 5,
  question: 'Кто?',
  anonymous: false,
  multiple: true,
  endsAt: '2030-01-01T00:00:00Z',
  closed: false,
  votersCount: 2,
  myVotes: null,
  options: [{ id: 10, text: 'А', votes: 2 }, null, { id: 11, text: 'Б', votes: 1 }],
}

const poll = (value: Parameters<typeof toPoll>[0]) => {
  const p = toPoll(value)
  if (!p) throw new Error('нет опроса')
  return p
}

describe('опрос из ответа сервера и сокета', () => {
  it('дата строкой, пустой выбор, пропуски вариантов', () => {
    const parsed = poll(raw)
    expect(parsed.endsAt).toBe(Date.UTC(2030, 0, 1))
    expect(parsed.myVotes).toEqual([])
    expect(parsed.options.map((o) => o.id)).toEqual([10, 11])
    expect(toPoll(null)).toBeNull()
  })

  it('проценты от числа проголосовавших, закрытие по сроку', () => {
    expect(percent(1, 3)).toBe(33)
    expect(percent(2, 2)).toBe(100)
    expect(percent(0, 0)).toBe(0)
    const closing = poll({ ...raw, endsAt: 1000 })
    expect(isClosed(closing, 999)).toBe(false)
    expect(isClosed(closing, 1000)).toBe(true)
  })

  it('итоги по сокету не стирают свой выбор', () => {
    const mine = { ...poll(raw), myVotes: [10] }
    usePolls.getState().put(mine)
    usePolls.getState().results({ ...poll(raw), votersCount: 7 })
    expect(usePolls.getState().polls[1]).toMatchObject({ votersCount: 7, myVotes: [10] })
    expect(withResults(mine, poll(raw)).myVotes).toEqual([10])
  })

  it('склонение числа проголосовавших', () => {
    expect(votersLabel(0)).toBe('Пока никто не голосовал')
    expect(votersLabel(1)).toBe('1 человек проголосовал')
    expect(votersLabel(3)).toBe('3 человека проголосовали')
    expect(votersLabel(11)).toBe('11 человек проголосовали')
    expect(votersLabel(22)).toBe('22 человека проголосовали')
  })
})

describe('черновик опроса', () => {
  beforeEach(() => usePollDraft.getState().reset())

  it('без опроса — нет ни ошибки, ни данных', () => {
    const d = usePollDraft.getState()
    expect(draftProblem(d)).toBe('')
    expect(draftInput(d)).toBeNull()
  })

  it('проверка вопроса, вариантов и срока', () => {
    const s = usePollDraft.getState
    s().toggle(true)
    expect(draftProblem(s())).toBe('Напишите вопрос опроса')
    s().setQuestion(' Что? ')
    s().setOption(0, 'да')
    expect(draftProblem(s())).toBe('Добавьте хотя бы 2 варианта ответа')
    s().setOption(1, ' нет ')
    s().setEndsAt('2000-01-01T10:00')
    expect(draftProblem(s())).toBe('Дата окончания опроса уже прошла')
    s().setEndsAt('')
    expect(draftProblem(s())).toBe('')
    expect(draftInput(s())).toEqual({ question: 'Что?', options: ['да', 'нет'], anonymous: false, multiple: false, endsAt: null })
  })

  it('от 2 до 10 вариантов', () => {
    const s = usePollDraft.getState
    s().toggle(true)
    s().removeOption(0)
    expect(s().options).toHaveLength(2)
    for (let i = 0; i < 20; i++) s().addOption()
    expect(s().options).toHaveLength(10)
    s().toggle(false)
    expect(s().options).toHaveLength(2)
  })
})
