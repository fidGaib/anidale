/**
 * Ошибки JavaScript у пользователей уходят на сервер (мутация reportClientError) и попадают в его журнал:
 * без этого о сломанной странице узнаёшь, только если кто-то напишет.
 *
 * Одна и та же ошибка отправляется один раз за загрузку страницы, всего — не больше MAX_REPORTS:
 * ошибка в цикле отрисовки не должна заваливать сервер. Сервер дополнительно ограничивает поток по адресу.
 */
import { GRAPHQL_URL } from '@/shared/config'

export const MAX_REPORTS = 10

export type ClientError = { message: string; stack?: string; url: string }

// Шум, по которому ничего не исправить: ошибки чужих скриптов без подробностей, расширения браузера,
// предупреждение ResizeObserver и отменённые загрузки
const NOISE = [/^Script error\.?$/i, /ResizeObserver loop/i, /extension:\/\//i, /AbortError/i]

export const isNoise = (e: ClientError) => NOISE.some((re) => re.test(e.message) || re.test(e.stack ?? ''))

export const createErrorReporter = (send: (e: ClientError) => void, max = MAX_REPORTS) => {
  const seen = new Set<string>()
  return (e: ClientError) => {
    if (!e.message || isNoise(e) || seen.size >= max) return
    const key = `${e.message}\n${(e.stack ?? '').split('\n')[1] ?? ''}`
    if (seen.has(key)) return
    seen.add(key)
    send(e)
  }
}

const MUTATION = 'mutation REPORT_CLIENT_ERROR($message: String!, $stack: String, $url: String) { reportClientError(message: $message, stack: $stack, url: $url) }'

const post = (e: ClientError) => {
  // keepalive — отчёт уйдёт, даже если страница в этот момент закрывается
  void fetch(GRAPHQL_URL, {
    method: 'POST',
    credentials: 'include',
    keepalive: true,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ query: MUTATION, variables: { message: e.message, stack: e.stack, url: e.url } }),
  }).catch(() => undefined)
}

const describe = (reason: unknown): { message: string; stack?: string } => {
  if (reason instanceof Error) return { message: `${reason.name}: ${reason.message}`, stack: reason.stack }
  return { message: typeof reason === 'string' ? reason : JSON.stringify(reason) ?? String(reason) }
}

export const installErrorReporter = (win: Window = window, send: (e: ClientError) => void = post) => {
  const report = createErrorReporter(send)
  const url = () => win.location.href
  win.addEventListener('error', (event: ErrorEvent) => {
    const d = event.error ? describe(event.error) : { message: event.message }
    report({ ...d, url: url() })
  })
  win.addEventListener('unhandledrejection', (event: PromiseRejectionEvent) => {
    report({ ...describe(event.reason), url: url() })
  })
}
