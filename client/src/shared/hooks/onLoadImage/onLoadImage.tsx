import { HTMLAttributes, useEffect, useState } from 'react'
import { useInView } from 'react-intersection-observer'

import cl from './style.module.css'

/** Свойства обычного блока плюс адрес и подпись картинки внутри него. */
export interface ImageLoadingProps extends HTMLAttributes<HTMLDivElement> {
  src?: string
  alt?: string
  /** Варианты по ширине (imageSrcSet) и сколько места картинка занимает — браузер выберет подходящий. */
  srcSet?: string
  sizes?: string
}

const ImageLoading = ({ srcSet, sizes, ...props }: ImageLoadingProps) => {
  const { ref, inView } = useInView({
    threshold: 0.1,
    triggerOnce: true,
  })
  const [isImageLoaded, setImageLoaded] = useState(false)
  const [hasError, setHasError] = useState(false)
  useEffect(() => {
    setImageLoaded(false)
    setHasError(false)
  }, [props.src])
  const handleImageLoad = () => {
    setImageLoaded(true)
  }
  const handleImageError = () => {
    setHasError(true)
    setImageLoaded(false)
  }
  return (
    <div
      ref={ref}
      id={`
      ${!inView ? cl.loading : ''}
      ${isImageLoaded ? cl.loaded : ''}
      ${hasError ? cl.error : ''}
    `.trim()}
      {...props}
    >
      {inView ? (
        <>
          {!isImageLoaded && !hasError && (
            <div className={cl.loader}>
              <span className={cl.spinner}></span>
            </div>
          )}
          {hasError && (
            // Картинка не загрузилась (удалена, нет адреса) — спокойная заглушка вместо текста ошибки
            <div className={cl.errorMsg} role='img' aria-label='Картинка недоступна'>
              <svg viewBox='0 0 24 24' width='28' height='28' aria-hidden='true'>
                <path
                  fill='currentColor'
                  d='M19 5v14H5V5h14m0-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zm-4.86 8.86-3 3.87L9 13.14 6 17h12l-3.86-5.14z'
                />
              </svg>
            </div>
          )}
          <img
            src={props.src}
            srcSet={srcSet || undefined}
            sizes={srcSet ? sizes : undefined}
            alt={props.alt || 'anidale'}
            onLoad={handleImageLoad}
            onError={handleImageError}
            style={{
              opacity: isImageLoaded ? 1 : 0,
              transition: 'opacity 0.5s ease-in-out',
            }}
          />
        </>
      ) : (
        <div className={cl.placeholder}></div>
      )}
    </div>
  )
}
export default ImageLoading
// !inView ? cl.loading : cl.div
