import { create } from 'zustand'

import type { PollInput } from '@/shared/graphql/gql/graphql'
import { toTimestamp } from '@/shared/lib/time'

/** Как на сервере (internal/poll). */
export const MIN_POLL_OPTIONS = 2
export const MAX_POLL_OPTIONS = 10
export const MAX_POLL_QUESTION = 255
export const MAX_POLL_OPTION = 100

export interface PollOption {
  id: number
  text: string
  votes: number
}

/** Опрос записи в том виде, с которым работает интерфейс. */
export interface PostPoll {
  id: number
  postId: number
  question: string
  anonymous: boolean
  multiple: boolean
  /** Окончание, мс; 0 — бессрочный. */
  endsAt: number
  closed: boolean
  votersCount: number
  /** Выбранные текущим пользователем варианты; пусто — не голосовал. */
  myVotes: number[]
  options: PollOption[]
}

/** Опрос из GraphQL или из события сокета (там дата — строка ISO, а myVotes может не быть). */
export interface RawPoll {
  id?: number | null
  postId?: number | null
  question?: string | null
  anonymous?: boolean | null
  multiple?: boolean | null
  endsAt?: unknown
  closed?: boolean | null
  votersCount?: number | null
  myVotes?: number[] | null
  options?: ({ id?: number | null; text?: string | null; votes?: number | null } | null)[] | null
}

export const toPoll = (raw?: RawPoll | null): PostPoll | null =>
  raw?.id
    ? {
        id: raw.id,
        postId: raw.postId ?? 0,
        question: raw.question ?? '',
        anonymous: !!raw.anonymous,
        multiple: !!raw.multiple,
        endsAt: raw.endsAt ? toTimestamp(raw.endsAt) : 0,
        closed: !!raw.closed,
        votersCount: raw.votersCount ?? 0,
        myVotes: raw.myVotes ?? [],
        options: (raw.options ?? []).flatMap((o) =>
          o?.id ? [{ id: o.id, text: o.text ?? '', votes: o.votes ?? 0 }] : [],
        ),
      }
    : null

/** Доля голосов за вариант, целые проценты. В опросе с несколькими ответами — от числа проголосовавших. */
export const percent = (votes: number, voters: number) => (voters > 0 ? Math.round((votes / voters) * 100) : 0)

/** Голосование закрыто: по флагу сервера или потому, что срок уже вышел у открытой страницы. */
export const isClosed = (poll: PostPoll, now = Date.now()) => poll.closed || (poll.endsAt > 0 && now >= poll.endsAt)

/** Новые итоги от других (сокет) поверх своего опроса: свой выбор остаётся. */
export const withResults = (mine: PostPoll, results: PostPoll): PostPoll => ({
  ...results,
  myVotes: mine.myVotes,
})

/** Подпись под опросом: «12 проголосовали». */
export const votersLabel = (n: number) => {
  const mod10 = n % 10
  const mod100 = n % 100
  if (n === 0) return 'Пока никто не голосовал'
  if (mod10 === 1 && mod100 !== 11) return `${n} человек проголосовал`
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${n} человека проголосовали`
  return `${n} человек проголосовали`
}

// ---------- Общее состояние опросов на странице ----------

/**
 * Последнее известное состояние каждого опроса: один и тот же опрос может быть в ленте и в окне записи —
 * голос в одном месте сразу виден в другом.
 */
interface PollsState {
  polls: Record<number, PostPoll>
  /** Свежие данные с сервера (загрузка записи или ответ на голос) — заменяют всё. */
  put: (poll: PostPoll) => void
  /** Итоги по сокету — свой выбор не трогают. */
  results: (poll: PostPoll) => void
}

export const usePolls = create<PollsState>()((set) => ({
  polls: {},
  put: (poll) => set((s) => ({ polls: { ...s.polls, [poll.id]: poll } })),
  results: (poll) =>
    set((s) => {
      const mine = s.polls[poll.id]
      return mine ? { polls: { ...s.polls, [poll.id]: withResults(mine, poll) } } : s
    }),
}))

// ---------- Черновик опроса в окне новой записи ----------

interface PollDraft {
  open: boolean
  question: string
  options: string[]
  anonymous: boolean
  multiple: boolean
  /** Значение поля datetime-local; пусто — без срока. */
  endsAt: string
  toggle: (open: boolean) => void
  setQuestion: (question: string) => void
  setOption: (index: number, text: string) => void
  addOption: () => void
  removeOption: (index: number) => void
  setAnonymous: (value: boolean) => void
  setMultiple: (value: boolean) => void
  setEndsAt: (value: string) => void
  reset: () => void
}

const emptyDraft = { open: false, question: '', options: ['', ''], anonymous: false, multiple: false, endsAt: '' }

export const usePollDraft = create<PollDraft>()((set) => ({
  ...emptyDraft,
  toggle: (open) => set(open ? { open } : { ...emptyDraft }),
  setQuestion: (question) => set({ question: question.slice(0, MAX_POLL_QUESTION) }),
  setOption: (index, text) =>
    set((s) => ({ options: s.options.map((o, i) => (i === index ? text.slice(0, MAX_POLL_OPTION) : o)) })),
  addOption: () => set((s) => (s.options.length < MAX_POLL_OPTIONS ? { options: [...s.options, ''] } : s)),
  removeOption: (index) =>
    set((s) => (s.options.length > MIN_POLL_OPTIONS ? { options: s.options.filter((_, i) => i !== index) } : s)),
  setAnonymous: (anonymous) => set({ anonymous }),
  setMultiple: (multiple) => set({ multiple }),
  setEndsAt: (endsAt) => set({ endsAt }),
  reset: () => set({ ...emptyDraft }),
}))

type DraftFields = Pick<PollDraft, 'open' | 'question' | 'options' | 'anonymous' | 'multiple' | 'endsAt'>

/** Что мешает отправить опрос; пусто — можно отправлять (или опроса нет). */
export const draftProblem = (d: DraftFields, now = Date.now()) => {
  if (!d.open) return ''
  if (!d.question.trim()) return 'Напишите вопрос опроса'
  if (d.options.filter((o) => o.trim()).length < MIN_POLL_OPTIONS) {
    return `Добавьте хотя бы ${MIN_POLL_OPTIONS} варианта ответа`
  }
  if (d.endsAt) {
    const ends = new Date(d.endsAt).getTime()
    if (Number.isNaN(ends)) return 'Неверная дата окончания'
    if (ends <= now) return 'Дата окончания опроса уже прошла'
  }
  return ''
}

/** Опрос для мутации createPost; null — опроса нет. Проверка — draftProblem. */
export const draftInput = (d: DraftFields): PollInput | null =>
  d.open
    ? {
        question: d.question.trim(),
        options: d.options.map((o) => o.trim()).filter(Boolean),
        anonymous: d.anonymous,
        multiple: d.multiple,
        endsAt: d.endsAt ? new Date(d.endsAt).getTime() : null,
      }
    : null
