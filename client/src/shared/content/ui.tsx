import React from 'react'

import cl from './ui.module.css'

interface Props extends React.PropsWithChildren {
  className?: string
  id?: string
  /**
   * Широкая страница (каталог аниме, плеер, музыка): 1240 px вместо узкой колонки.
   * Шапка, пока такая страница открыта, становится той же ширины (data-wide, см. widgets/header).
   */
  wide?: boolean
}

export const Content: React.FC<Props> = ({ children, id, className, wide }) => {
  return (
    <div className={`${cl.content} ${wide ? cl.wide : ''} ${className ?? ''}`} id={id} data-wide={wide || undefined}>
      {children}
    </div>
  )
}
