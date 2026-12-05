/**
 * Экранная клавиатура телефона и прокрутка страницы.
 *
 * Когда открывается клавиатура, браузер (особенно Safari на iPhone) прокручивает страницу, чтобы поле ввода
 * было видно. Когда клавиатура скрывается, назад страницу он не возвращает: в мессенджере чат остаётся
 * уехавшим вверх, а под ним — пустое место до нижней панели.
 *
 * Один обработчик на весь документ: при фокусе на поле запоминаем прокрутку, а когда видимая область снова
 * во весь экран (клавиатура скрылась) — возвращаем страницу на место.
 *
 * Ещё он пишет в <html> переменные --vv-top и --vv-height — видимую часть экрана без клавиатуры.
 * Окна во весь экран с полями ввода (просмотр поста, фото, видео, истории, редактор статьи, Dialog) стоят
 * по ним, а не по inset: 0 — тогда поле внизу окна остаётся над клавиатурой, а не под ней.
 */

const TEXT_FIELD =
  'textarea, [contenteditable=""], [contenteditable="true"], input:not([type="checkbox"]):not([type="radio"]):not([type="range"]):not([type="file"]):not([type="button"]):not([type="submit"]):not([type="color"])'

const isTextField = (el: EventTarget | null) =>
  !!el && typeof (el as Element).matches === 'function' && (el as Element).matches(TEXT_FIELD)

export const installKeyboardScrollFix = (win: Window = window) => {
  const vv = win.visualViewport
  if (!vv) return () => {}
  // Прокрутка до открытия клавиатуры; null — клавиатура не открывалась
  let saved: number | null = null
  const keyboardOpen = () => vv.height < win.innerHeight - 1

  const root = win.document.documentElement as HTMLElement | undefined
  const syncVars = () => {
    if (!root?.style) return
    // Увеличили страницу двумя пальцами — окна по видимой области «не увеличивались» бы; оставляем весь экран
    const zoomed = Math.abs((vv.scale ?? 1) - 1) > 0.01
    root.style.setProperty('--vv-top', `${zoomed ? 0 : vv.offsetTop}px`)
    root.style.setProperty('--vv-height', `${zoomed ? win.innerHeight : vv.height}px`)
    if (keyboardOpen() && !zoomed) root.dataset.keyboard = 'open'
    else delete root.dataset.keyboard
  }

  const onFocusIn = (e: Event) => {
    // Переход между полями при открытой клавиатуре не перезаписывает исходную позицию
    if (isTextField(e.target) && saved === null && !keyboardOpen()) saved = win.scrollY
  }
  const check = () => {
    syncVars()
    if (saved === null || keyboardOpen()) return
    const y = saved
    saved = null
    if (Math.abs(win.scrollY - y) > 1) win.scrollTo(0, y)
  }
  // Safari не всегда присылает resize после скрытия клавиатуры — проверяем и после потери фокуса
  const onFocusOut = () => win.setTimeout(check, 300)

  win.document.addEventListener('focusin', onFocusIn, true)
  win.document.addEventListener('focusout', onFocusOut, true)
  syncVars()
  vv.addEventListener('resize', check)
  vv.addEventListener('scroll', syncVars)
  return () => {
    win.document.removeEventListener('focusin', onFocusIn, true)
    win.document.removeEventListener('focusout', onFocusOut, true)
    vv.removeEventListener('resize', check)
    vv.removeEventListener('scroll', syncVars)
  }
}
