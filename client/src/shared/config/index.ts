const trimTrailingSlashes = (value: string) => value.replace(/\/+$/, '')

/**
 * Базовый адрес API (GraphQL и сокет).
 * Переопределяется через VITE_API_URL, по умолчанию — локальная разработка.
 */
export const API_URL = trimTrailingSlashes(import.meta.env.VITE_API_URL ?? 'http://localhost:5000')

/**
 * Базовый адрес статики: иконки, картинки, /storage.
 * Переопределяется через VITE_STATIC_URL. Пустое значение = тот же origin, что и фронтенд.
 */
export const STATIC_URL = trimTrailingSlashes(import.meta.env.VITE_STATIC_URL ?? 'http://localhost')

/** Сокет можно вынести на отдельный хост, по умолчанию совпадает с API. */
export const SOCKET_URL = trimTrailingSlashes(import.meta.env.VITE_SOCKET_URL ?? API_URL)

export const GRAPHQL_URL = `${API_URL}/graphql`

/** Ссылка на файл статики: assetUrl('icons/like.svg') → http://host/icons/like.svg */
export const assetUrl = (path: string) => `${STATIC_URL}/${path.replace(/^\/+/, '')}`

/**
 * Публичный адрес бакета S3 (VITE_PUBLIC_STORAGE_URL). Открытые всем папки — аниме, аватарки, обложки —
 * берутся прямо оттуда: видео серий не идёт через наш сервер. Пусто — всё через /storage.
 */
export const PUBLIC_STORAGE_URL = trimTrailingSlashes(import.meta.env.VITE_PUBLIC_STORAGE_URL ?? '')

/** Папки, которые сервер отдаёт всем без проверки прав (fileaccess.PublicDirs); anime/incoming — закрыта */
const PUBLIC_DIRS = new Set(['anime', 'avatars', 'covers', 'communities'])

const isPublicFile = (path: string) => {
  const [dir, sub] = path.split('/', 2)
  return PUBLIC_DIRS.has(dir) && !(dir === 'anime' && sub === 'incoming')
}

/**
 * Ссылка на файл хранилища: storageUrl('ab/cd.webp') → http://host/storage/ab/cd.webp.
 * Открытый всем файл при настроенном бакете — сразу из бакета; остальные идут через /storage, где сервер
 * проверяет права, а nginx берёт файл с диска или из бакета.
 */
export const storageUrl = (path: string) => {
  const clean = path.replace(/^\/+/, '')
  return PUBLIC_STORAGE_URL && isPublicFile(clean) ? `${PUBLIC_STORAGE_URL}/${clean}` : `${STATIC_URL}/storage/${clean}`
}
