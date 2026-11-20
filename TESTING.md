# Тесты

| Часть | Запуск | Что проверяется |
|---|---|---|
| Сервер на Go | `cd server-go; go vet ./...; go test ./...` | сборка и статический анализ |
| media (Rust) | `cd media; cargo test` | лестница качеств и плейлисты HLS, строки кодеков, разбор дорожек и субтитров, очистка WebVTT, аргументы ffmpeg, поиск опенинга по звуку, картинки, пути хранилища |
| search (Rust) | `cd search; cargo test` | поисковый индекс |
| Клиент | `cd client; npm test` | чистая логика (время, лимиты загрузки, ссылки, выбор плейлиста, преобразование ответов сервера, уведомления) и сторы |
| Клиент: типы и архитектура | `cd client; npx tsc --noEmit; npx eslint src --ext .ts,.tsx` | eslint запрещает импорты из вышестоящих слоёв (app → pages → widgets → features → entities → shared) |

Всё это гоняет CI (`.github/workflows/ci.yml`).

## E2E в браузере (`client/e2e`, Playwright)

Смоук-тесты проверяют, что страницы действительно рендерятся и не падают с ошибкой JS:

```bash
cd client
npx playwright install chromium   # один раз
npm run test:e2e                  # нужны запущенные сервер (:5000) и клиент (:5173)
```

Против собранного клиента: `E2E_BASE_URL=http://localhost npm run test:e2e`.
В CI эти тесты идут после сборки против `vite preview` на :4173.

## Нагрузочные тесты

`loadtest/README.md`: k6, тестовые данные — `go run ./cmd/loadtest-seed` в `server-go`.

## Скорость загрузки

Замер в браузере с отключённым кэшем и ограничением сети (как в DevTools). Сравнивайте только собранный клиент:
dev-сервер отдаёт сотни несжатых модулей, и его цифры ничего не говорят о продакшене.

```bash
cd client
npm run perf:feed                                  # http://localhost, fast4g, /feed
node scripts/perf-feed.mjs http://localhost slow4g
node scripts/perf-feed.mjs http://localhost fast4g /anime
```

Профили: `fast4g` (9 Мбит/с, 170 мс), `slow4g` (1.6 Мбит/с, 150 мс), `none`.

## Как писать новые тесты

- Нашли баг: сначала тест, который его воспроизводит, потом исправление.
- Проверка «тест не пустой»: временно сломайте проверяемый код и убедитесь, что тест падает.
