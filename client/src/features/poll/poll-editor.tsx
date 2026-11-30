import { Btn } from '@/shared/ui/btn'
import { DeleteIcon } from '@/shared/ui/delete-icon'

import { MAX_POLL_OPTIONS, MIN_POLL_OPTIONS, usePollDraft } from './model'
import cl from './ui.module.css'

/** Кнопка «Опрос» в окне новой записи: добавляет или убирает опрос. */
export const PollToggle = () => {
  const open = usePollDraft((s) => s.open)
  const toggle = usePollDraft((s) => s.toggle)
  return (
    <Btn variant='ghost' onClick={() => toggle(!open)} aria-pressed={open}>
      📊 {open ? 'Убрать опрос' : 'Опрос'}
    </Btn>
  )
}

/** Минимальное значение поля даты: сейчас, по местному времени. */
const localNow = () => {
  const d = new Date(Date.now() - new Date().getTimezoneOffset() * 60_000)
  return d.toISOString().slice(0, 16)
}

/** Опрос в черновике записи: вопрос, варианты, настройки и необязательный срок. */
export const PollEditor = () => {
  const d = usePollDraft()
  if (!d.open) return null
  return (
    <div className={cl.editor} data-testid='poll-editor'>
      <div className={cl.editorHead}>Опрос</div>
      <input
        className={cl.field}
        placeholder='Тема опроса'
        value={d.question}
        onChange={(e) => d.setQuestion(e.target.value)}
        aria-label='Вопрос опроса'
      />
      {d.options.map((option, index) => (
        <div key={index} className={cl.optionRow}>
          <input
            className={cl.field}
            placeholder={`Вариант ${index + 1}`}
            value={option}
            onChange={(e) => d.setOption(index, e.target.value)}
            aria-label={`Вариант ${index + 1}`}
          />
          {d.options.length > MIN_POLL_OPTIONS && (
            <button type='button' className={cl.optionRemove} title='Убрать вариант' onClick={() => d.removeOption(index)}>
              <DeleteIcon />
            </button>
          )}
        </div>
      ))}
      {d.options.length < MAX_POLL_OPTIONS && (
        <Btn variant='ghost' className={cl.addOption} onClick={d.addOption}>
          ＋ Добавить вариант
        </Btn>
      )}
      <label className={cl.setting}>
        <input type='checkbox' checked={d.anonymous} onChange={(e) => d.setAnonymous(e.target.checked)} />
        Анонимный опрос
      </label>
      <label className={cl.setting}>
        <input type='checkbox' checked={d.multiple} onChange={(e) => d.setMultiple(e.target.checked)} />
        Выбор нескольких вариантов
      </label>
      <label className={cl.setting}>
        Окончание
        <input
          type='datetime-local'
          className={cl.date}
          value={d.endsAt}
          min={localNow()}
          onChange={(e) => d.setEndsAt(e.target.value)}
          aria-label='Дата окончания опроса'
        />
        {d.endsAt && (
          <button type='button' className={cl.clearDate} onClick={() => d.setEndsAt('')}>
            без срока
          </button>
        )}
      </label>
    </div>
  )
}
