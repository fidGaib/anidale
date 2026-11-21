import { formatFileSize } from '@/shared/lib/time'

import cl from './ui.module.css'

interface Props {
  /** Включено «Без сжатия». */
  checked: boolean
  onChange: (value: boolean) => void
  /** Выбранные картинки: под переключателем показывается, сколько они весят. */
  files: File[]
}

/**
 * Переключатель «Без сжатия» под выбранными картинками (как «отправить файлом» в Телеграме):
 * получатель увидит миниатюру, а по клику загрузит оригинал в полном качестве.
 */
export const CompressToggle = ({ checked, onChange, files }: Props) => {
  const total = files.reduce((sum, file) => sum + file.size, 0)
  return (
    <label className={`${cl.toggle} ${checked ? cl.on : ''}`}>
      <input type='checkbox' checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span className={cl.switch} aria-hidden />
      <span className={cl.text}>
        <b>Без сжатия</b>
        <span className={cl.hint}>
          {checked
            ? `Оригиналы, ${formatFileSize(total)}: в ленте — миниатюра, по клику — полное качество`
            : 'Картинки уменьшатся до 1920 px — так быстрее'}
        </span>
      </span>
    </label>
  )
}
