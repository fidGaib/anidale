import { type CSSProperties, type PointerEvent, type WheelEvent, useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

import { type View, clampView, initialView, renderCrop, rotateAt, zoomAt } from './geometry'
import cl from './editor.module.css'

interface Props {
  file: File
  /** Готовая квадратная миниатюра (JPEG). Вернуть строку — текст ошибки, окно останется открытым. */
  onDone: (file: File) => Promise<string | void> | string | void
  onCancel: () => void
  /** Идёт загрузка: кнопка «Продолжить» недоступна. */
  busy?: boolean
  title?: string
}

/** Сторона итоговой миниатюры: с запасом для экранов с высокой плотностью. */
const OUTPUT = 800

interface Point {
  x: number
  y: number
}

/**
 * Редактор аватара во весь экран, как во ВКонтакте: картинка под круглой рамкой.
 * Пальцами — сдвиг, щипок для масштаба и поворот двумя пальцами. Мышью — перетаскивание,
 * колёсико для масштаба, Shift + колёсико для поворота; ниже кнопка поворота на 90° и точная подстройка угла.
 */
export const AvatarEditor = ({ file, onDone, onCancel, busy = false, title = 'Миниатюра' }: Props) => {
  const stageRef = useRef<HTMLDivElement>(null)
  const [image, setImage] = useState<HTMLImageElement | null>(null)
  const [src, setSrc] = useState('')
  const [stage, setStage] = useState({ w: 0, h: 0 })
  const [view, setView] = useState<View | null>(null)
  const [error, setError] = useState('')
  // Активные касания и снимок вида на начало жеста
  const pointers = useRef(new Map<number, Point>())
  const gesture = useRef<{ view: View; points: Point[] } | null>(null)

  const r = Math.max(60, Math.min(stage.w, stage.h) * 0.42)
  const w = image?.naturalWidth ?? 0
  const h = image?.naturalHeight ?? 0

  useEffect(() => {
    const url = URL.createObjectURL(file)
    setSrc(url)
    const img = new Image()
    img.onload = () => setImage(img)
    img.onerror = () => setError('Не удалось открыть картинку')
    img.src = url
    return () => URL.revokeObjectURL(url)
  }, [file])

  useEffect(() => {
    const el = stageRef.current
    if (!el) return
    const measure = () => setStage({ w: el.clientWidth, h: el.clientHeight })
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  // Первый вид — когда известны и картинка, и размер рамки
  useEffect(() => {
    if (image && stage.w && !view) setView(initialView(w, h, r))
  }, [image, stage.w, view, w, h, r])

  // Рамка поменяла размер (поворот телефона) — вид снова в допустимых пределах
  useEffect(() => {
    if (image && view) setView((v) => (v ? clampView(v, w, h, r) : v))
  }, [r])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onCancel()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onCancel])

  const apply = useCallback((next: View) => setView(clampView(next, w, h, r)), [w, h, r])

  /** Точка указателя относительно центра рамки. */
  const local = (e: { clientX: number; clientY: number }): Point => {
    const rect = stageRef.current?.getBoundingClientRect()
    if (!rect) return { x: 0, y: 0 }
    return { x: e.clientX - rect.left - rect.width / 2, y: e.clientY - rect.top - rect.height / 2 }
  }

  const restart = () => {
    gesture.current = view ? { view, points: [...pointers.current.values()].slice(0, 2) } : null
  }

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (!view) return
    try {
      e.currentTarget.setPointerCapture(e.pointerId)
    } catch {
      // Указатель уже ушёл — жест всё равно отследим по move/up
    }
    pointers.current.set(e.pointerId, local(e))
    restart()
  }

  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    if (!pointers.current.has(e.pointerId) || !gesture.current) return
    pointers.current.set(e.pointerId, local(e))
    const start = gesture.current
    const now = [...pointers.current.values()].slice(0, 2)
    if (start.points.length === 1 && now.length >= 1) {
      const [p0] = start.points
      apply({ ...start.view, x: start.view.x + now[0].x - p0.x, y: start.view.y + now[0].y - p0.y })
      return
    }
    if (start.points.length === 2 && now.length === 2) {
      const [a0, b0] = start.points
      const [a, b] = now
      const mid0 = { x: (a0.x + b0.x) / 2, y: (a0.y + b0.y) / 2 }
      const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
      const dist0 = Math.hypot(b0.x - a0.x, b0.y - a0.y) || 1
      const dist = Math.hypot(b.x - a.x, b.y - a.y) || 1
      const turn = ((Math.atan2(b.y - a.y, b.x - a.x) - Math.atan2(b0.y - a0.y, b0.x - a0.x)) * 180) / Math.PI
      let next: View = { ...start.view, x: start.view.x + mid.x - mid0.x, y: start.view.y + mid.y - mid0.y }
      next = zoomAt(next, dist / dist0, mid.x, mid.y)
      next = rotateAt(next, turn, mid.x, mid.y)
      apply(next)
    }
  }

  const onPointerUp = (e: PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId)
    // Убрали один палец из двух — дальше двигаем оставшимся с текущего вида
    restart()
  }

  const onWheel = (e: WheelEvent<HTMLDivElement>) => {
    if (!view) return
    const p = local(e)
    if (e.shiftKey) {
      // Shift + колёсико — поворот (у некоторых мышей с Shift прокрутка идёт по deltaX)
      const delta = e.deltaY || e.deltaX
      apply(rotateAt(view, delta > 0 ? 3 : -3, 0, 0))
      return
    }
    apply(zoomAt(view, Math.exp(-e.deltaY * 0.0015), p.x, p.y))
  }

  // Колёсико не должно прокручивать страницу под окном (React вешает wheel пассивным)
  useEffect(() => {
    const el = stageRef.current
    if (!el) return
    const stop = (e: globalThis.WheelEvent) => e.preventDefault()
    el.addEventListener('wheel', stop, { passive: false })
    return () => el.removeEventListener('wheel', stop)
  }, [])

  // Точная подстройка — остаток угла от ближайших 90°, кнопка — целые 90°
  const fine = view ? view.angle - Math.round(view.angle / 90) * 90 : 0
  const setFine = (value: number) => view && apply(rotateAt(view, value - fine, 0, 0))
  const turn90 = () => view && apply(rotateAt(view, -90, 0, 0))
  const reset = () => image && setView(initialView(w, h, r))

  const done = async () => {
    if (!image || !view || busy) return
    setError('')
    const canvas = renderCrop(image, w, h, view, r, OUTPUT)
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.92))
    if (!blob) return setError('Не удалось подготовить картинку')
    const result = await onDone(new File([blob], 'avatar.jpg', { type: 'image/jpeg', lastModified: Date.now() }))
    if (typeof result === 'string' && result) setError(result)
  }

  return createPortal(
    <div className={cl.root} data-scroll-lock role='dialog' aria-modal='true' aria-label={title}>
      <header className={cl.head}>
        <button type='button' className={cl.close} onClick={onCancel} aria-label='Закрыть'>
          <svg width='22' height='22' viewBox='0 0 24 24' fill='none' stroke='currentColor' strokeWidth='2' strokeLinecap='round'>
            <path d='M6 6l12 12M18 6 6 18' />
          </svg>
        </button>
        <h2 className={cl.title}>{title}</h2>
      </header>

      <div
        ref={stageRef}
        className={cl.stage}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerUp}
        onWheel={onWheel}
      >
        {src && view && (
          <img
            className={cl.image}
            src={src}
            alt=''
            draggable={false}
            style={{
              width: w,
              height: h,
              transform: `translate(-50%, -50%) translate(${view.x}px, ${view.y}px) rotate(${view.angle}deg) scale(${view.scale})`,
            }}
          />
        )}
        <div className={cl.ring} style={{ width: r * 2, height: r * 2 }} aria-hidden />
      </div>

      <footer className={cl.foot}>
        <div className={cl.tools}>
          <button type='button' className={cl.tool} onClick={turn90} title='Повернуть на 90°' aria-label='Повернуть на 90°'>
            <svg width='20' height='20' viewBox='0 0 24 24' fill='none' stroke='currentColor' strokeWidth='2' strokeLinecap='round' strokeLinejoin='round'>
              <path d='M3 12a9 9 0 1 0 3-6.7L3 8' />
              <path d='M3 3v5h5' />
            </svg>
          </button>
          <label className={cl.angle}>
            <span className={cl.angleValue}>{Math.round(fine)}°</span>
            <input
              type='range'
              min={-45}
              max={45}
              step={1}
              value={Math.round(fine)}
              aria-label='Наклон'
              style={{ '--range-pct': `${((fine + 45) / 90) * 100}%` } as CSSProperties}
              onChange={(e) => setFine(parseInt(e.target.value, 10))}
            />
          </label>
          <button type='button' className={cl.tool} onClick={reset} title='Сбросить' aria-label='Сбросить'>
            <svg width='20' height='20' viewBox='0 0 24 24' fill='none' stroke='currentColor' strokeWidth='2' strokeLinecap='round' strokeLinejoin='round'>
              <path d='M4 4v6h6' />
              <path d='M20 20v-6h-6' />
              <path d='M5 15a7 7 0 0 0 12.5 2M19 9A7 7 0 0 0 6.5 7' />
            </svg>
          </button>
        </div>
        <p className={cl.hint}>
          <span className={cl.hintMouse}>Тяните мышью · колёсико — масштаб · Shift + колёсико — поворот</span>
          <span className={cl.hintTouch}>Двигайте пальцем · двумя пальцами — масштаб и поворот</span>
        </p>
        {error && <p className={cl.error}>{error}</p>}
        <button type='button' className={cl.done} onClick={() => void done()} disabled={!view || busy}>
          {busy ? 'Сохраняем…' : 'Продолжить'}
        </button>
      </footer>
    </div>,
    document.body,
  )
}
