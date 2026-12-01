package ru.anidale.app

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.RegisterPushTokenMutation
import ru.anidale.app.graphql.UnregisterPushTokenMutation

/** Токен устройства для push (Firebase на Android); null — push не настроен или недоступен. */
expect suspend fun pushToken(): String?

/** android | ios — сервер так подбирает формат push. */
expect fun pushPlatform(): String

/**
 * Push-уведомления: после входа телефон сообщает серверу свой токен, при выходе — забывает его.
 * Нажатие на уведомление открывает приложение с данными (data), экран переходит куда нужно.
 */
object Push {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var signedIn = false
    private val _opened = MutableStateFlow<Map<String, String>?>(null)

    /** Данные нажатого уведомления: kind = message (peerId, login) или notification (type, postId…). */
    val opened: StateFlow<Map<String, String>?> = _opened.asStateFlow()

    fun open(data: Map<String, String>) {
        if (data["kind"] != null) _opened.value = data
    }

    fun consumed() {
        _opened.value = null
    }

    suspend fun register() {
        signedIn = true
        pushToken()?.let { send(it) }
    }

    /** Firebase выдал новый токен (переустановка, сброс): сообщаем, если вошли. */
    fun tokenChanged(token: String) {
        if (signedIn) scope.launch { send(token) }
    }

    /** Выход: этот телефон больше не получает push прежнего аккаунта. */
    fun unregister() {
        signedIn = false
        val token = prefGet("push.token") ?: return
        prefSet("push.token", null)
        scope.launch { runCatching { apollo.mutation(UnregisterPushTokenMutation(token)).execute() } }
    }

    private suspend fun send(token: String) {
        val r = runCatching { apollo.mutation(RegisterPushTokenMutation(token, pushPlatform())).execute() }.getOrNull()
        if (r?.data?.registerPushToken == true) prefSet("push.token", token)
    }
}
