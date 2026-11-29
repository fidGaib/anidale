import { OriginalImage, originalLabel } from '@/shared/lib/original-image'

import cl from './ui.module.css'

/** Метка на миниатюре картинки без сжатия: «4K · 12,3 МБ». Родитель должен быть position: relative. */
export const OriginalBadge = ({ original }: { original?: OriginalImage }) =>
  original ? (
    <span className={cl.badge} title='Отправлено без сжатия: по клику откроется оригинал'>
      <svg viewBox='0 0 16 16' width='12' height='12' aria-hidden>
        <path
          d='M2 4.5A1.5 1.5 0 0 1 3.5 3h9A1.5 1.5 0 0 1 14 4.5v7a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5zM4 11h8L9.5 7.5 7.5 10 6 8.5z'
          fill='currentColor'
        />
      </svg>
      {originalLabel(original) || 'Оригинал'}
    </span>
  ) : null
