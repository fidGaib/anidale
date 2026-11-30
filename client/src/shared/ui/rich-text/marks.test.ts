import { describe, expect, it } from 'vitest'

import { MAX_TAG_LENGTH, insertMention, loginVariants, mentionAt, normalizeTag, parseMarks, splitMarks } from './marks'

// Те же случаи, что в server-go/internal/post/marks_test.go: клиент и сервер разбирают текст одинаково
const cases: [string, string, string[], string[]][] = [
  ['пусто', '', [], []],
  ['обычный текст', 'просто текст без разметки', [], []],
  ['упоминание и тег', 'Привет, @Sakura! Смотрим #Фрирен вечером', ['sakura'], ['фрирен']],
  ['в начале текста', '@naruto #аниме', ['naruto'], ['аниме']],
  ['точка и дефис в конце — конец предложения', 'спасибо @vasya. и @petya- тоже', ['vasya', 'petya'], []],
  ['точка и дефис внутри логина', '@kot.ya-2 привет', ['kot.ya-2'], []],
  ['логин по умолчанию с #', '@bot#123 привет', ['bot#123'], []],
  ['почта не упоминание', 'пиши на mail@example.com', [], []],
  ['C# и номер не теги', 'люблю C# и #2024 и #_', [], []],
  ['цифры с буквой — тег', '#2024год', [], ['2024год']],
  ['html-сущность не тег', '&#123;', [], []],
  ['повторы без учёта регистра', '#Аниме #аниме @A @a', ['a'], ['аниме']],
  ['после знаков препинания', '(@sakura) [#тег], «#цитата»', ['sakura'], ['тег', 'цитата']],
  ['перенос строки', 'строка\n#тег\n@login', ['login'], ['тег']],
  ['тег обрывается на знаке', '#тег-второй #тег.', [], ['тег']],
  ['внутри ссылки — часть адреса', 'https://example.com/@user/#anchor и www.site.ru/#x', [], []],
  ['после ссылки', 'https://example.com @user #tag', ['user'], ['tag']],
  ['ссылка не с начала слова', 'xhttps://a.com/#t', [], ['t']],
  ['неразрывный пробел заканчивает ссылку', 'www.a.ru #тег', [], ['тег']],
  ['@ без логина', '@ и # и @. и #.', [], []],
  ['двойные знаки', '@@kot ##tag', ['kot'], ['tag']],
]

describe('parseMarks: упоминания и теги как на сервере', () => {
  it.each(cases)('%s', (_, text, mentions, tags) => {
    expect(parseMarks(text)).toEqual({ mentions, tags })
  })

  it('тег не длиннее MAX_TAG_LENGTH', () => {
    const long = 'я'.repeat(MAX_TAG_LENGTH)
    expect(parseMarks(`#${long}`).tags).toEqual([long])
    expect(parseMarks(`#${long}я`).tags).toEqual([])
  })

  it('normalizeTag', () => {
    expect(normalizeTag('#Аниме')).toBe('аниме')
    expect(normalizeTag(' Naruto ')).toBe('naruto')
    for (const bad of ['', '#', '123', 'два слова', 'тег!', '<script>']) expect(normalizeTag(bad)).toBeNull()
  })
})

describe('splitMarks: части текста', () => {
  const known = new Set(['sakura'])

  it('ссылкой становятся только упоминания, которые признал сервер', () => {
    expect(splitMarks('@Sakura и @ghost.', { mentions: known })).toEqual([
      { kind: 'mention', login: 'sakura', text: '@Sakura' },
      { kind: 'text', text: ' и @ghost.' },
    ])
  })

  it('точка после упоминания остаётся текстом', () => {
    expect(splitMarks('спасибо @sakura.', { mentions: known })).toEqual([
      { kind: 'text', text: 'спасибо ' },
      { kind: 'mention', login: 'sakura', text: '@sakura' },
      { kind: 'text', text: '.' },
    ])
  })

  it('теги — только если просят', () => {
    expect(splitMarks('про #Аниме')).toEqual([{ kind: 'text', text: 'про #Аниме' }])
    expect(splitMarks('про #Аниме', { hashtags: true })).toEqual([
      { kind: 'text', text: 'про ' },
      { kind: 'tag', tag: 'аниме', text: '#Аниме' },
    ])
  })

  it('без упоминаний и тегов ссылки разбираются как раньше', () => {
    expect(splitMarks('@www.site.ru')).toEqual([
      { kind: 'text', text: '@' },
      { kind: 'link', url: 'https://www.site.ru', text: 'www.site.ru' },
    ])
  })

  it('ссылка, тег и упоминание вместе; текст между ними не теряется', () => {
    const text = 'см. https://a.com/#x, #тег и @sakura!\nвторая строка'
    const parts = splitMarks(text, { mentions: known, hashtags: true })
    expect(parts.map((p) => p.kind)).toEqual(['text', 'link', 'text', 'tag', 'text', 'mention', 'text'])
    expect(parts.map((p) => p.text).join('')).toBe(text)
  })
})

describe('mentionAt и insertMention: подсказка при наборе @', () => {
  it('набираемое упоминание у курсора', () => {
    expect(mentionAt('привет @sak', 11)).toEqual({ start: 7, query: 'sak' })
    expect(mentionAt('@', 1)).toEqual({ start: 0, query: '' })
    expect(mentionAt('привет @sak и', 13)).toBeNull()
    expect(mentionAt('mail@exa', 8)).toBeNull()
    expect(mentionAt('https://x.ru/@us', 16)).toBeNull()
    expect(mentionAt('без собачки', 5)).toBeNull()
  })

  it('подставляет логин с пробелом и ставит курсор после него', () => {
    expect(insertMention('привет @sak', 11, 7, 'sakura')).toEqual({ value: 'привет @sakura ', caret: 15 })
    expect(insertMention('@na и всё', 3, 0, 'naruto')).toEqual({ value: '@naruto и всё', caret: 8 })
  })
})

describe('логины со знаками: Admin[F.I.D.]', () => {
  it('варианты логина — от целого слова до слова без знаков в конце', () => {
    expect(loginVariants('Admin[F.I.D.],')).toEqual(['Admin[F.I.D.],', 'Admin[F.I.D.]', 'Admin[F.I.D.', 'Admin[F.I.D'])
    expect(loginVariants('vasya!')).toEqual(['vasya!', 'vasya'])
    expect(loginVariants('.')).toEqual([])
  })

  it('ссылкой становится самый длинный логин, который признал сервер; запятая — текст', () => {
    const parts = splitMarks('привет @Admin[F.I.D.], и @vasya!', { mentions: new Set(['admin[f.i.d.]', 'vasya']) })
    expect(parts).toEqual([
      { kind: 'text', text: 'привет ' },
      { kind: 'mention', login: 'admin[f.i.d.]', text: '@Admin[F.I.D.]' },
      { kind: 'text', text: ', и ' },
      { kind: 'mention', login: 'vasya', text: '@vasya' },
      { kind: 'text', text: '!' },
    ])
  })

  it('подсказка открывается и для логина со скобками', () => {
    expect(mentionAt('@Admin[F', 8)).toEqual({ start: 0, query: 'Admin[F' })
  })
})
