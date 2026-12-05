/**
 * Заглушка вместо постера, который не загрузился. Постеры импортированных аниме — внешние ссылки
 * (Shikimori, AniList): их могут удалить, перенести на другой домен или заблокировать CSP.
 * Вместо «битой» картинки показываем нейтральную заглушку.
 *
 * Один обработчик на весь документ (событие error не всплывает, поэтому capture), чтобы не править
 * каждое место, где рисуется постер.
 */
export const POSTER_PLACEHOLDER = '/poster-placeholder.svg'

const EXTERNAL_POSTER = /^https:\/\/([a-z0-9-]+\.)*(shikimori\.(one|io)|anilist\.co)\//i

export const isExternalPoster = (src: string) => EXTERNAL_POSTER.test(src)

export const installPosterFallback = (doc: Document = document) => {
  doc.addEventListener(
    'error',
    (event) => {
      const img = event.target
      if (!(img instanceof HTMLImageElement)) return
      if (img.dataset.posterFallback || !isExternalPoster(img.currentSrc || img.src)) return
      // Метка — чтобы при ошибке самой заглушки не уйти в цикл
      img.dataset.posterFallback = '1'
      img.removeAttribute('srcset')
      img.src = POSTER_PLACEHOLDER
    },
    true,
  )
}
