import {
  forwardRef,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import type { CSSProperties } from 'react'
import type { KeyboardEvent, TextareaHTMLAttributes } from 'react'
import { createPortal } from 'react-dom'

import { client } from '@/shared/api/apollo-client'
import { MENTION_SUGGESTIONS } from '@/shared/graphql/documents/mentions'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { insertMention, mentionAt } from '@/shared/ui/rich-text'

import cl from './ui.module.css'

/** Пауза перед запросом подсказки, мс: не спрашиваем сервер на каждую букву. */
const DEBOUNCE = 150
const LIMIT = 8
/** Высота списка подсказок (как max-height в ui.module.css) и зазор до поля. */
const LIST_HEIGHT = 260
const GAP = 4

/**
 * Где показать список: под полем, а если снизу экрана не хватает места — над ним.
 * Координаты экранные (position: fixed): список живёт в document.body, поэтому его не обрезает
 * прокручиваемое окно, в котором стоит поле (например, «Новый пост»).
 */
const placeList = (field: HTMLTextAreaElement): CSSProperties => {
  const r = field.getBoundingClientRect()
  const width = Math.min(280, r.width)
  // Видимая часть экрана: на телефоне снизу её закрывает клавиатура, и список под полем оказался бы за ней
  const vv = window.visualViewport
  const visibleTop = vv?.offsetTop ?? 0
  const visibleBottom = vv ? vv.offsetTop + vv.height : window.innerHeight
  const below = visibleBottom - r.bottom
  const above = r.top - visibleTop
  const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8))
  if (below < LIST_HEIGHT + GAP && above > below) {
    return { left, width, bottom: window.innerHeight - r.top + GAP, maxHeight: Math.min(LIST_HEIGHT, above - 8 - GAP) }
  }
  return { left, width, top: r.bottom + GAP, maxHeight: Math.min(LIST_HEIGHT, below - 8 - GAP) }
}

interface Person {
  id: number
  login: string
  avatar: string
}

type Props = Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'value'> & {
  value: string
  /** Новый текст после выбора человека из подсказки (onChange в этом случае не вызывается). */
  onValueChange: (value: string) => void
}

/** Аватар, а без него — первая буква логина (пустой ImageLoading показал бы «не найдено»). */
const Avatar = ({ person }: { person: Person }) => {
  const src = useSrcAvatar(person.avatar)
  if (!person.avatar) {
    return (
      <span className={`${cl.avatar} ${cl.letter}`} aria-hidden>
        {[...person.login][0]?.toUpperCase()}
      </span>
    )
  }
  return <ImageLoading className={cl.avatar} src={src} aria-hidden />
}

const Option = ({
  person,
  active,
  id,
  onPick,
  onHover,
}: {
  person: Person
  active: boolean
  id: string
  onPick: () => void
  onHover: () => void
}) => (
  <li
    id={id}
    role='option'
    aria-selected={active}
    className={`${cl.option} ${active ? cl.active : ''}`}
    // mousedown, а не click: поле не теряет фокус и курсор остаётся на месте
    onMouseDown={(e) => {
      e.preventDefault()
      onPick()
    }}
    onMouseEnter={onHover}
  >
    <Avatar person={person} />
    <span className={cl.login}>{person.login}</span>
  </li>
)

/**
 * Поле ввода с подсказкой упоминаний: после «@» показывает людей (сначала друзья), стрелки выбирают,
 * Enter или Tab подставляют «@логин », Escape закрывает. Остальное — как у обычного textarea.
 */
export const MentionTextarea = forwardRef<HTMLTextAreaElement, Props>(
  ({ value, onValueChange, onKeyDown, onBlur, className, ...rest }, ref) => {
    const field = useRef<HTMLTextAreaElement>(null)
    useImperativeHandle(ref, () => field.current as HTMLTextAreaElement)
    const listId = useId()
    const [typing, setTyping] = useState<{ start: number; query: string } | null>(null)
    const [people, setPeople] = useState<Person[]>([])
    const [active, setActive] = useState(0)
    // Закрыли Escape — не открываем снова, пока не начнут новое упоминание
    const [dismissed, setDismissed] = useState<number | null>(null)

    const update = useCallback(() => {
      const el = field.current
      if (!el) return
      const at = el.selectionStart === el.selectionEnd ? mentionAt(el.value, el.selectionStart) : null
      setTyping((prev) => (prev?.start === at?.start && prev?.query === at?.query ? prev : at))
    }, [])

    // Текст меняют и снаружи (смайлик, очистка после отправки)
    useEffect(update, [value, update])

    const open = !!typing && typing.start !== dismissed
    useEffect(() => {
      if (!open || !typing) {
        setPeople([])
        return
      }
      let cancelled = false
      const timer = setTimeout(() => {
        client
          .query({ query: MENTION_SUGGESTIONS, variables: { search: typing.query, limit: LIMIT } })
          .then(({ data }) => {
            if (cancelled) return
            setPeople(
              (data?.mentionSuggestions ?? []).flatMap((o) =>
                o.id && o.login ? [{ id: o.id, login: o.login, avatar: o.avatar ?? '' }] : [],
              ),
            )
            setActive(0)
          })
          .catch(() => !cancelled && setPeople([]))
      }, DEBOUNCE)
      return () => {
        cancelled = true
        clearTimeout(timer)
      }
    }, [open, typing])

    const pick = (person: Person) => {
      const el = field.current
      if (!el || !typing) return
      const next = insertMention(value, el.selectionStart, typing.start, person.login)
      onValueChange(next.value)
      setPeople([])
      setTyping(null)
      // Курсор — после вставленного логина, когда React применит новое значение
      requestAnimationFrame(() => {
        el.focus()
        el.setSelectionRange(next.caret, next.caret)
      })
    }

    const showList = open && people.length > 0

    // Список следует за полем при прокрутке окна и смене размера
    const [place, setPlace] = useState<CSSProperties>({})
    useLayoutEffect(() => {
      const el = field.current
      if (!showList || !el) return
      const follow = () => setPlace(placeList(el))
      follow()
      window.addEventListener('scroll', follow, true)
      window.addEventListener('resize', follow)
      return () => {
        window.removeEventListener('scroll', follow, true)
        window.removeEventListener('resize', follow)
      }
    }, [showList, value])

    const keyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
      if (showList) {
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          e.preventDefault()
          const step = e.key === 'ArrowDown' ? 1 : -1
          setActive((i) => (i + step + people.length) % people.length)
          return
        }
        if ((e.key === 'Enter' && !e.shiftKey) || e.key === 'Tab') {
          // Enter выбирает человека, а не отправляет сообщение
          e.preventDefault()
          pick(people[active] ?? people[0])
          return
        }
        if (e.key === 'Escape') {
          e.preventDefault()
          e.stopPropagation()
          setDismissed(typing?.start ?? null)
          return
        }
      }
      onKeyDown?.(e)
    }

    return (
      <div className={cl.wrap}>
        <textarea
          {...rest}
          ref={field}
          className={className}
          value={value}
          role='combobox'
          aria-autocomplete='list'
          aria-expanded={showList}
          aria-controls={showList ? listId : undefined}
          aria-activedescendant={showList ? `${listId}-${active}` : undefined}
          onKeyDown={keyDown}
          onSelect={update}
          onInput={update}
          onBlur={(e) => {
            setTyping(null)
            onBlur?.(e)
          }}
        />
        {showList &&
          createPortal(
            <ul
              id={listId}
              role='listbox'
              aria-label='Упомянуть'
              className={`playground ${cl.list}`}
              style={place}
              // Клик по списку не должен уводить фокус из поля (иначе onBlur закроет подсказку раньше выбора)
              onMouseDown={(e) => e.preventDefault()}
            >
              {people.map((person, index) => (
                <Option
                  key={person.id}
                  id={`${listId}-${index}`}
                  person={person}
                  active={index === active}
                  onPick={() => pick(person)}
                  onHover={() => setActive(index)}
                />
              ))}
            </ul>,
            document.body,
          )}
      </div>
    )
  },
)
MentionTextarea.displayName = 'MentionTextarea'
