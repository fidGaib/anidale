package ru.anidale.android

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import ru.anidale.app.App
import ru.anidale.app.Push
import ru.anidale.app.initPlatform

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        initPlatform(applicationContext)
        if (savedInstanceState == null) openPush(intent)
        setContent { App() }
    }

    // Приложение уже открыто, нажали уведомление
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        openPush(intent)
    }

    /** Данные нажатого уведомления (свои и от Firebase — ключи в extras) — экрану для перехода. */
    private fun openPush(intent: Intent?) {
        // Ссылка из письма: https://anidale.ru/verify-email?token=… или /reset-password?token=…
        val uri = intent?.data
        if (uri != null && uri.host == "anidale.ru") {
            val token = uri.getQueryParameter("token").orEmpty()
            if (token.isNotEmpty()) Push.open(mapOf("kind" to "link", "path" to uri.path.orEmpty(), "token" to token))
            return
        }
        val extras = intent?.extras ?: return
        val data = extras.keySet().mapNotNull { k -> extras.getString(k)?.let { k to it } }.toMap()
        Push.open(data)
    }
}
