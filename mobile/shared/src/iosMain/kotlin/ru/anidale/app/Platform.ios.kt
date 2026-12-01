package ru.anidale.app

import androidx.compose.ui.window.ComposeUIViewController
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.svg.SvgDecoder
import com.apollographql.apollo.network.http.DefaultHttpEngine
import com.apollographql.apollo.network.http.HttpEngine
import platform.UIKit.UIViewController

// NSURLSession хранит cookie сессии сам (NSHTTPCookieStorage)
actual fun platformHttpEngine(): HttpEngine = DefaultHttpEngine()

// Загрузка картинок по сети на iOS (coil-network-ktor) подключится вместе с проектом Xcode
actual fun platformImageLoader(context: PlatformContext): ImageLoader =
    ImageLoader.Builder(context).components { add(SvgDecoder.Factory()) }.build()

// Сокет на iOS (NSURLSessionWebSocketTask) — вместе с проектом Xcode; пока новые сообщения видны после обновления
actual class PlatformSocket actual constructor(url: String, onText: (String) -> Unit) {
    actual fun start() = Unit
    actual fun stop() = Unit
}

/** Экран приложения для iOS: подключается из Swift (iosApp) — когда будет Mac. */
fun MainViewController(): UIViewController = ComposeUIViewController { App() }
