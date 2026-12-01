# AniDale — приложение для Android и iOS

Kotlin Multiplatform + Compose Multiplatform. Интерфейс и логика общие (модуль `shared`),
`androidApp` — только точка входа для Android. GraphQL-типы генерирует Apollo Kotlin
из схемы сервера (`../server-go/graph/schema/*.graphqls`), так что приложение и сервер не разъезжаются.

## Сборка под Android (Windows, macOS, Linux)

Нужны Android Studio (в ней Java и Android SDK) или JDK 17+ и Android SDK с платформой API 37.

```
./gradlew :androidApp:assembleDebug        # APK: androidApp/build/outputs/apk/debug/
./gradlew :androidApp:installDebug         # поставить на подключённый телефон или эмулятор
```

Путь к SDK — в `local.properties` (`sdk.dir=...`), Android Studio создаёт его сама.

## iOS

Цели `iosArm64` и `iosSimulatorArm64` собираются только на Mac с Xcode; на Windows они пропускаются.
Экран для iOS — `MainViewController()` в `shared/src/iosMain`, проект Xcode (`iosApp`) добавится позже.

## Сессия

Вход тот же, что у сайта: сервер ставит cookie `refreshToken`/`accessToken`. На Android их хранит
`PersistentCookieJar` (приватные настройки приложения), на iOS — системный NSURLSession.
