import ReactDOM from 'react-dom/client'

import App from './app'
import { detectAvif } from './shared/lib/image-source'
import { installPosterFallback } from './shared/lib/poster-fallback'

// Внешний постер не загрузился — показываем заглушку
installPosterFallback()

// Формат картинок выбирается до первого рендера, чтобы не грузить одну картинку дважды
void detectAvif().finally(() => {
  ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(<App />)
})
