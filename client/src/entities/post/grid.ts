/**
 * Сетка картинок записи без пустых мест, как во ВКонтакте: картинки делятся на ряды по 1–3,
 * внутри ряда ширина каждой пропорциональна её соотношению сторон, а высота ряда одна на всех.
 * Так ряд всегда заполнен целиком при любом количестве и форме картинок.
 */

/** Сколько картинок показывает сетка; остальные — «+N» на последней. */
export const GRID_MAX = 10

/** Сколько картинок в каждом ряду. */
export const gridRowSizes = (count: number): number[] => {
  const n = Math.min(Math.max(count, 0), GRID_MAX)
  if (n === 0) return []
  if (n <= 2) return [n]
  // Три — одна крупная сверху и две под ней
  if (n === 3) return [1, 2]
  const rows: number[] = []
  let rest = n
  // Остаток при делении на 3 раздаём первым рядам по 2, чтобы ни один ряд не остался с одной картинкой
  if (n % 3 === 1) {
    rows.push(2, 2)
    rest -= 4
  } else if (n % 3 === 2) {
    rows.push(2)
    rest -= 2
  }
  while (rest > 0) {
    rows.push(3)
    rest -= 3
  }
  return rows
}

/** Соотношение сторон для раскладки: без размеров — квадрат; слишком узкие и широкие ограничиваем. */
export const gridRatio = (width?: number | null, height?: number | null) => {
  if (!width || !height) return 1
  return Math.min(1.8, Math.max(0.6, width / height))
}

export interface GridCell {
  index: number
  ratio: number
}

export interface GridRow {
  cells: GridCell[]
  /** Соотношение сторон всего ряда: сумма соотношений его картинок. */
  aspect: number
}

/** Ряды сетки по соотношениям сторон картинок (в порядке записи). */
export const gridRows = (ratios: number[]): GridRow[] => {
  const rows: GridRow[] = []
  let index = 0
  for (const size of gridRowSizes(ratios.length)) {
    const cells = ratios.slice(index, index + size).map((ratio, i) => ({ index: index + i, ratio }))
    index += size
    let aspect = cells.reduce((sum, cell) => sum + cell.ratio, 0)
    // Одна картинка на ряд — не выше квадрата и не ниже 2:1, иначе портрет займёт весь экран
    if (cells.length === 1) aspect = Math.min(2, Math.max(1, aspect))
    rows.push({ cells, aspect })
  }
  return rows
}
