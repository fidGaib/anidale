/**
 * Соединение с сервером для событий в реальном времени: новые сообщения, уведомления, «печатает…»,
 * присутствие «в сети». Обычный WebSocket на /ws с сообщениями `{ type, data }`.
 *
 * Снаружи — те же методы, что были у сокета Socket.IO (`on`, `off`, `emit`), поэтому
 * компоненты, которые слушают события, не пришлось менять.
 */

type Handler<T = unknown> = (data: T) => void

/** Задержка переподключения: 1, 2, 4… секунды, но не дольше 15. */
const backoff = (attempt: number) => Math.min(1000 * 2 ** attempt, 15_000)

export class RealtimeSocket {
  private ws: WebSocket | null = null
  private handlers = new Map<string, Set<Handler>>()
  private attempt = 0
  private timer: ReturnType<typeof setTimeout> | null = null
  private closed = false
  /** Подписка на присутствие собеседника: сервер забывает её при обрыве, поэтому повторяем после переподключения. */
  private watched: unknown = null

  constructor(
    private url: string,
    private onState: (connected: boolean) => void,
  ) {
    this.connect()
  }

  get connected() {
    return this.ws?.readyState === WebSocket.OPEN
  }

  private connect() {
    if (this.closed) return
    const ws = new WebSocket(this.url)
    this.ws = ws
    ws.onopen = () => {
      this.attempt = 0
      if (this.watched !== null) this.send('watch', this.watched)
      this.onState(true)
    }
    ws.onmessage = (event) => {
      let message: { type?: string; data?: unknown }
      try {
        message = JSON.parse(String(event.data))
      } catch {
        return
      }
      if (!message.type) return
      for (const handler of this.handlers.get(message.type) ?? []) handler(message.data)
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = null
      this.onState(false)
      if (this.closed) return
      this.timer = setTimeout(() => this.connect(), backoff(this.attempt++))
    }
    // Ошибка всегда заканчивается onclose: переподключение там
    ws.onerror = () => undefined
  }

  private send(type: string, data: unknown) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify({ type, data }))
  }

  on<T>(event: string, handler: Handler<T>) {
    if (!this.handlers.has(event)) this.handlers.set(event, new Set())
    this.handlers.get(event)?.add(handler as Handler)
    return this
  }

  /** Без handler снимает все обработчики события, как socket.off в Socket.IO. */
  off<T>(event: string, handler?: Handler<T>) {
    if (handler) this.handlers.get(event)?.delete(handler as Handler)
    else this.handlers.delete(event)
    return this
  }

  emit(event: string, data?: unknown) {
    if (event === 'watch') this.watched = data ?? null
    this.send(event, data ?? null)
    return this
  }

  disconnect() {
    this.closed = true
    if (this.timer) clearTimeout(this.timer)
    this.ws?.close()
    this.ws = null
  }
}

/** Адрес /ws по адресу API: http → ws, https → wss. */
export const realtimeUrl = (apiUrl: string) => `${apiUrl.replace(/^http/, 'ws')}/ws`
