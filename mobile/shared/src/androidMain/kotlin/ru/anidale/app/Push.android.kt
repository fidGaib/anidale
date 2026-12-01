package ru.anidale.app

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlin.coroutines.resume

/** Канал уведомлений: и наши, и пришедшие через Firebase (channel_id "anidale" в запросе сервера). */
internal fun ensureChannel(context: Context) {
    val manager = context.getSystemService(NotificationManager::class.java)
    if (manager.getNotificationChannel("anidale") == null) {
        manager.createNotificationChannel(NotificationChannel("anidale", "Уведомления AniDale", NotificationManager.IMPORTANCE_DEFAULT))
    }
}

/**
 * Вызывается из Application с настройками из google-services.json (пустые — push выключен).
 * Firebase поднимаем сами, без плагина google-services.
 */
fun initPush(context: Context, apiKey: String, appId: String, projectId: String, senderId: String) {
    ensureChannel(context)
    if (appId.isBlank() || FirebaseApp.getApps(context).isNotEmpty()) return
    runCatching {
        FirebaseApp.initializeApp(
            context,
            FirebaseOptions.Builder().setApiKey(apiKey).setApplicationId(appId).setProjectId(projectId).setGcmSenderId(senderId).build(),
        )
    }
}

actual suspend fun pushToken(): String? {
    val ctx = appContext()
    if (FirebaseApp.getApps(ctx).isEmpty()) return null
    return suspendCancellableCoroutine { cont ->
        runCatching {
            FirebaseMessaging.getInstance().token
                .addOnSuccessListener { cont.resume(it) }
                .addOnFailureListener { cont.resume(null) }
        }.onFailure { cont.resume(null) }
    }
}

actual fun pushPlatform(): String = "android"

/**
 * Push от сервера. Когда приложение закрыто или свёрнуто, уведомление в шторке показывает сама система;
 * сюда приходит только то, что пришло при открытом приложении — тогда оно уже видно по сокету.
 */
class PushService : FirebaseMessagingService() {
    override fun onNewToken(token: String) {
        initPlatform(applicationContext)
        Push.tokenChanged(token)
    }

    override fun onMessageReceived(message: RemoteMessage) {
        // Открытое приложение получает то же по сокету; свёрнутое (процесс жив) — показываем сами
        if (appInForeground()) return
        val n = message.notification ?: return
        val id = message.data["tag"]?.hashCode() ?: message.messageId?.hashCode() ?: 0
        showSystemNotification(id, n.title.orEmpty(), n.body.orEmpty(), message.data)
    }
}
