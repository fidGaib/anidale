/**
 * Иконки действий поста одним набором: линии одной толщины, цвет — currentColor,
 * поэтому они одинаково смотрятся в светлой и тёмной теме и красятся через CSS.
 */
const Icon = ({ children, filled = false }: { children: React.ReactNode; filled?: boolean }) => (
  <svg
    viewBox='0 0 24 24'
    width='22'
    height='22'
    fill={filled ? 'currentColor' : 'none'}
    stroke='currentColor'
    strokeWidth='1.9'
    strokeLinecap='round'
    strokeLinejoin='round'
    aria-hidden='true'
  >
    {children}
  </svg>
)

export const HeartIcon = ({ filled }: { filled?: boolean }) => (
  <Icon filled={filled}>
    <path d='M12 20.5s-7.5-4.6-9.3-9.4C1.5 7.8 3.6 4.5 7 4.5c2 0 3.3 1.1 5 3 1.7-1.9 3-3 5-3 3.4 0 5.5 3.3 4.3 6.6-1.8 4.8-9.3 9.4-9.3 9.4z' />
  </Icon>
)

export const CommentIcon = () => (
  <Icon>
    <path d='M20.5 11.5c0 4.4-3.8 8-8.5 8-1.3 0-2.6-.3-3.7-.8L3.5 20l1.4-3.9C4 14.8 3.5 13.2 3.5 11.5c0-4.4 3.8-8 8.5-8s8.5 3.6 8.5 8z' />
  </Icon>
)

export const ShareIcon = () => (
  <Icon>
    <path d='M14 5l6 6-6 6' />
    <path d='M20 11H11c-4.4 0-7 2.6-7 7v1' />
  </Icon>
)

export const ViewsIcon = () => (
  <Icon>
    <path d='M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z' />
    <circle cx='12' cy='12' r='3' />
  </Icon>
)
