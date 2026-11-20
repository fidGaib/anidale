/**
 * Адреса картинок из хранилища.
 *
 * Сервер хранит каждую картинку в нескольких вариантах (путь в базе — без расширения):
 *   <путь>.avif / <путь>.webp           — полный размер, до 1920 px
 *   <путь>-960.avif / <путь>-960.webp   — планшеты и ноутбуки
 *   <путь>-480.avif / <путь>-480.webp   — телефоны, аватары и карточки
 * Квадратные превью (small, 320 px) есть только в полном размере.
 *
 * AVIF примерно на треть легче webp. Поддержку браузер проверяет один раз при старте (detectAvif),
 * поэтому адрес можно получить синхронно где угодно: в <img>, в фоне CSS, в списке для просмотрщика.
 */
import { storageUrl } from '@/shared/config'

/** Ширины вариантов, которые пишет сервер. */
export type ImageWidth = 480 | 960

/** Картинка AVIF 2×2: если браузер её декодирует, AVIF поддерживается. */
const AVIF_PROBE =
  'data:image/avif;base64,AAAAIGZ0eXBhdmlmAAAAAGF2aWZtaWYxbWlhZk1BMUIAAAD5bWV0YQAAAAAAAAAvaGRscgAAAAAAAAAAcGljdAAAAAAAAAAAAAAAAFBpY3R1cmVIYW5kbGVyAAAAAA5waXRtAAAAAAABAAAAHmlsb2MAAAAARAAAAQABAAAAAQAAASEAAAAbAAAAKGlpbmYAAAAAAAEAAAAaaW5mZQIAAAAAAQAAYXYwMUNvbG9yAAAAAGppcHJwAAAAS2lwY28AAAAUaXNwZQAAAAAAAAACAAAAAgAAABBwaXhpAAAAAAMICAgAAAAMYXYxQ4EADAAAAAATY29scm5jbHgAAgACAAIAAAAAF2lwbWEAAAAAAAAAAQABBAECgwQAAAAjbWRhdAoFGAA2wCAyEhgAAABQAABAA1Lt5xf080WmIA=='

let avif = false

/** Проверяет поддержку AVIF. Не дольше timeout: до ответа и при ошибке используется webp. */
export const detectAvif = (timeout = 300): Promise<boolean> =>
  new Promise((resolve) => {
    if (typeof Image === 'undefined') return resolve(false)
    const img = new Image()
    const done = (ok: boolean) => {
      avif = ok
      resolve(ok)
    }
    const timer = setTimeout(() => done(false), timeout)
    img.onload = () => {
      clearTimeout(timer)
      done(img.width > 0)
    }
    img.onerror = () => {
      clearTimeout(timer)
      done(false)
    }
    img.src = AVIF_PROBE
  })

/** Для тестов: задать поддержку AVIF вручную. */
export const setAvifSupport = (value: boolean) => {
  avif = value
}

const ext = () => (avif ? 'avif' : 'webp')

/**
 * Адрес картинки по пути без расширения. width — вариант поменьше (если картинка уже́ варианта,
 * сервер положил под этим именем её же). Пустой путь — пустая строка.
 */
export const imageUrl = (path?: string | null, width?: ImageWidth) =>
  path ? storageUrl(`${path}${width ? `-${width}` : ''}.${ext()}`) : ''

/** srcset для <img>: браузер сам выберет вариант по ширине места и плотности экрана. */
export const imageSrcSet = (path?: string | null) =>
  path ? `${imageUrl(path, 480)} 480w, ${imageUrl(path, 960)} 960w, ${imageUrl(path)} 1920w` : ''

/** Превью для сетки: квадрат small, а если его нет — уменьшенный medium. */
export const thumbUrl = (small?: string | null, medium?: string | null) =>
  small ? imageUrl(small) : imageUrl(medium, 480)
