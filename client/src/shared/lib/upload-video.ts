import { API_URL } from '@/shared/config'

export interface UploadedAnimeVideo {
  file: string
  size: number
  type: string
  title: string
}

const UPLOAD_URL = `${API_URL}/uploads/anime/video`

const errorFrom = (xhr: XMLHttpRequest) => {
  try {
    const body = JSON.parse(xhr.responseText) as { message?: string }
    if (body?.message) return body.message
  } catch {
    // nginx отвечает html-страницей на слишком большое тело
  }
  if (xhr.status === 413) return 'Файл слишком большой'
  if (xhr.status === 403) return 'Нет доступа: войдите как администратор'
  return `Не удалось загрузить видео (${xhr.status})`
}

/**
 * Серия грузится отдельным потоковым запросом, а не через GraphQL: Yoga разбирает
 * multipart в память, и файл на гигабайт уронил бы сервер. Здесь браузер отправляет
 * файл как есть, сервер пишет его на диск по мере поступления.
 */
export const uploadAnimeVideo = (file: File, onProgress?: (percent: number) => void): Promise<UploadedAnimeVideo> =>
  new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', UPLOAD_URL)
    // Кука входа нужна эндпоинту: он пускает только администратора
    xhr.withCredentials = true
    xhr.responseType = 'text'
    xhr.setRequestHeader('Content-Type', 'application/octet-stream')
    // Кириллицу в заголовке не передать, поэтому имя кодируем
    xhr.setRequestHeader('X-File-Name', encodeURIComponent(file.name))

    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && onProgress) onProgress(Math.round((event.loaded / event.total) * 100))
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          resolve(JSON.parse(xhr.responseText) as UploadedAnimeVideo)
        } catch {
          reject(new Error('Сервер вернул неожиданный ответ'))
        }
        return
      }
      reject(new Error(errorFrom(xhr)))
    }
    xhr.onerror = () => reject(new Error('Сеть недоступна: проверьте соединение'))
    xhr.onabort = () => reject(new Error('Загрузка отменена'))
    // Большие файлы на медленном канале идут долго: таймаут не ставим
    xhr.send(file)
  })

/** Убирает файл, если серию не удалось сохранить: иначе он останется сиротой на диске. */
export const deleteUploadedAnimeVideo = (file: string) => {
  void fetch(`${UPLOAD_URL}?file=${encodeURIComponent(file)}`, {
    method: 'DELETE',
    credentials: 'include',
  }).catch(() => undefined)
}
