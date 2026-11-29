1. открой «1.bat»: создаст `server-go/.env` со случайными секретами и соберёт Go-сервер и сервисы media и search на Rust
2. запусти сервер: `server-go\bin\anidale.exe` (миграции базы применятся сами), при желании — `media` и `search` (см. `server-go/README.md`)
3. открой «2.bat»: поставит зависимости клиента и сгенерирует типы GraphQL (нужен запущенный сервер)
4. запусти клиент: `cd client; npm run dev`
