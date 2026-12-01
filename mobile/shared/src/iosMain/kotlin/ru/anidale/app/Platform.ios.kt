package ru.anidale.app

import androidx.compose.ui.window.ComposeUIViewController
import com.apollographql.apollo.network.http.DefaultHttpEngine
import com.apollographql.apollo.network.http.HttpEngine
import platform.UIKit.UIViewController

// NSURLSession хранит cookie сессии сам (NSHTTPCookieStorage)
actual fun platformHttpEngine(): HttpEngine = DefaultHttpEngine()

/** Экран приложения для iOS: подключается из Swift (iosApp) — когда будет Mac. */
fun MainViewController(): UIViewController = ComposeUIViewController { App() }
