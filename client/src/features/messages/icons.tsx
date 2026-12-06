/**
 * Иконки чата, нарисованные цветом текста (currentColor): на стеклянных плашках поверх обоев
 * они остаются читаемыми и в светлой, и в тёмной теме.
 */
import { SVGProps } from 'react'

const Svg = ({ children, ...props }: SVGProps<SVGSVGElement>) => (
  <svg
    viewBox='0 0 24 24'
    width='24'
    height='24'
    fill='none'
    stroke='currentColor'
    strokeWidth='2'
    strokeLinecap='round'
    strokeLinejoin='round'
    aria-hidden='true'
    {...props}
  >
    {children}
  </svg>
)

export const BackIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props} strokeWidth='2.4'>
    <path d='M15 4 7 12l8 8' />
  </Svg>
)

export const ClipIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props}>
    <path d='m20.5 11.5-8.3 8.3a5.3 5.3 0 0 1-7.5-7.5l8.6-8.6a3.5 3.5 0 0 1 5 5l-8.5 8.5a1.8 1.8 0 0 1-2.5-2.5l7.8-7.8' />
  </Svg>
)

export const SmileIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props}>
    <rect x='3' y='3' width='18' height='18' rx='6' />
    <path d='M8.5 14.5a4.5 4.5 0 0 0 7 0' />
    <path d='M9 9.5v.5M15 9.5v.5' strokeWidth='2.6' />
  </Svg>
)

export const MicIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props}>
    <rect x='9' y='3' width='6' height='11' rx='3' />
    <path d='M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21' />
  </Svg>
)

export const SendIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props} strokeWidth='2.4'>
    <path d='M12 19V5M5.5 11.5 12 5l6.5 6.5' />
  </Svg>
)

export const ChevronDownIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props} strokeWidth='2.4'>
    <path d='m6 9 6 6 6-6' />
  </Svg>
)

export const CloseIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props}>
    <path d='M6 6l12 12M18 6 6 18' />
  </Svg>
)

export const SearchIcon = (props: SVGProps<SVGSVGElement>) => (
  <Svg {...props}>
    <circle cx='11' cy='11' r='6.5' />
    <path d='m20 20-4.2-4.2' />
  </Svg>
)

/** Галочки статуса: одна — доставлено, две — прочитано. */
export const CheckIcon = ({ double, ...props }: SVGProps<SVGSVGElement> & { double?: boolean }) => (
  <svg
    viewBox='0 0 18 12'
    width='16'
    height='11'
    fill='none'
    stroke='currentColor'
    strokeWidth='1.7'
    strokeLinecap='round'
    strokeLinejoin='round'
    aria-hidden='true'
    {...props}
  >
    {double ? (
      <>
        <path d='m1 6.5 3.5 3.5L11 2.5' />
        <path d='m8 9.8.2.2L16.5 2.5' />
      </>
    ) : (
      <path d='m3 6.5 3.5 3.5L14 2.5' />
    )}
  </svg>
)
