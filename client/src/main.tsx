import ReactDOM from 'react-dom/client'

import App from './app'
import { installErrorReporter } from './shared/lib/error-reporter'
import { detectAvif } from './shared/lib/image-source'
import { installPosterFallback } from './shared/lib/poster-fallback'
import { installKeyboardScrollFix } from './shared/lib/keyboard-scroll'
import { registerServiceWorker } from './shared/lib/web-push'

// Ошибки JavaScript у пользователей — в журнал сервера
installErrorReporter()
// Внешний постер не загрузился — показываем заглушку
installPosterFallback()
// Клавиатура телефона сдвигает страницу и не возвращает её — возвращаем сами
installKeyboardScrollFix()
// Уведомления в браузере и страница «нет сети»
registerServiceWorker()

// Формат картинок выбирается до первого рендера, чтобы не грузить одну картинку дважды
void detectAvif().finally(() => {
  ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(<App />)
})
