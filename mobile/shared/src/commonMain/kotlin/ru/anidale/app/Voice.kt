package ru.anidale.app

import androidx.compose.runtime.Composable

/**
 * Запись голосового сообщения. start() спрашивает доступ к микрофону (первый раз) и начинает запись;
 * stop() возвращает готовый файл для отправки, cancel() — выбрасывает запись.
 */
interface VoiceRecorder {
    /** onStarted(true) — запись пошла; false — нет доступа к микрофону или он занят. */
    fun start(onStarted: (Boolean) -> Unit)
    fun stop(): PickedMedia?
    fun cancel()
}

@Composable
expect fun rememberVoiceRecorder(): VoiceRecorder

/** Длительность записи для полосы: «0:07», «1:23». */
fun recordTime(seconds: Int): String = "${seconds / 60}:${(seconds % 60).toString().padStart(2, '0')}"
