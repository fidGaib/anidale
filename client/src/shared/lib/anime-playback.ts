import { useQuery } from '@apollo/client'

import { ANIME_PLAYBACK } from '@/shared/graphql/documents/anime'

/**
 * Можно ли смотреть серии на сайте. Решает сервер (ANIME_PLAYBACK): пока прав на серии нет, просмотр
 * выключен и вместо плеера — ссылки «Где смотреть». Пока ответа нет, считаем выключенным: так плеер
 * не мелькнёт и не поведёт на страницу, которая всё равно не откроется.
 */
export const useAnimePlayback = () => {
  const { data } = useQuery(ANIME_PLAYBACK, { fetchPolicy: 'cache-first' })
  return data?.animePlayback === true
}

/** Куда ведёт серия: в плеер или, если просмотр выключен, на страницу релиза. */
export const episodeHref = (playback: boolean, releaseId: number, episodeId?: number) =>
  playback ? `/watch/${releaseId}${episodeId ? `?episode=${episodeId}` : ''}` : `/anime/${releaseId}`
