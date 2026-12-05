/**
 * Геометрия редактора аватара. Картинка (w × h) стоит центром в точке (x, y) относительно центра
 * рамки, повёрнута на angle градусов и увеличена в scale раз (экранных пикселей на пиксель картинки).
 * Рамка — круг радиуса r в центре. Картинка всегда должна закрывать круг целиком.
 */
export interface View {
  x: number
  y: number
  scale: number
  angle: number
}

const rad = (deg: number) => (deg * Math.PI) / 180

/** Поворот точки на angle градусов. */
export const rotate = (x: number, y: number, angle: number) => {
  const a = rad(angle)
  return { x: x * Math.cos(a) - y * Math.sin(a), y: x * Math.sin(a) + y * Math.cos(a) }
}

/** Меньше этого масштаба картинка не закроет круг. */
export const minScale = (w: number, h: number, r: number) => (2 * r) / Math.min(w, h)

/** Масштаб, при котором картинка ровно закрывает круг по короткой стороне, — начальный вид. */
export const initialView = (w: number, h: number, r: number): View => ({ x: 0, y: 0, scale: minScale(w, h, r), angle: 0 })

/**
 * Не даёт показать пустоту в круге: масштаб не меньше минимального, сдвиг — в пределах,
 * где круг ещё внутри повёрнутой картинки (проверяем в системе координат самой картинки).
 */
export const clampView = (view: View, w: number, h: number, r: number, maxZoom = 8): View => {
  const min = minScale(w, h, r)
  const scale = Math.min(min * maxZoom, Math.max(min, view.scale))
  // Центр круга относительно центра картинки, в её собственных осях
  const local = rotate(-view.x, -view.y, -view.angle)
  const limitX = Math.max(0, (w * scale) / 2 - r)
  const limitY = Math.max(0, (h * scale) / 2 - r)
  const clamped = {
    x: Math.min(limitX, Math.max(-limitX, local.x)),
    y: Math.min(limitY, Math.max(-limitY, local.y)),
  }
  const back = rotate(clamped.x, clamped.y, view.angle)
  return { x: -back.x || 0, y: -back.y || 0, scale, angle: view.angle }
}

/** Увеличение в factor раз так, чтобы точка (px, py) под пальцем или курсором осталась на месте. */
export const zoomAt = (view: View, factor: number, px: number, py: number): View => ({
  ...view,
  scale: view.scale * factor,
  x: px + (view.x - px) * factor,
  y: py + (view.y - py) * factor,
})

/** Поворот на delta градусов вокруг точки (px, py). */
export const rotateAt = (view: View, delta: number, px: number, py: number): View => {
  const moved = rotate(view.x - px, view.y - py, delta)
  return { ...view, angle: view.angle + delta, x: px + moved.x, y: py + moved.y }
}

/**
 * Рисует то, что видно в круге, на квадратный холст size × size.
 * Круг на экране радиуса r становится всем холстом.
 */
export const renderCrop = (image: CanvasImageSource, w: number, h: number, view: View, r: number, size: number) => {
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (!ctx) return canvas
  const k = size / (2 * r)
  ctx.imageSmoothingQuality = 'high'
  ctx.translate(size / 2 + view.x * k, size / 2 + view.y * k)
  ctx.rotate(rad(view.angle))
  ctx.scale(view.scale * k, view.scale * k)
  ctx.drawImage(image, -w / 2, -h / 2, w, h)
  return canvas
}
