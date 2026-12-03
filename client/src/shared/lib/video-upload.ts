import { useQuery } from '@apollo/client'

import { VIDEO_UPLOAD } from '@/shared/graphql/documents/videos'

/**
 * Можно ли загружать видео. Решает сервер (VIDEO_UPLOAD): на маленьком сервере загрузка выключена,
 * кнопки «Видео» и «Добавить видео» скрыты. Пока ответа нет, считаем выключенной — кнопка не мелькнёт.
 */
export const useVideoUpload = () => {
  const { data } = useQuery(VIDEO_UPLOAD, { fetchPolicy: 'cache-first' })
  return data?.videoUpload === true
}
