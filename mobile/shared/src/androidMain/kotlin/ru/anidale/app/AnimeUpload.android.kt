package ru.anidale.app

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody
import okio.Buffer
import okio.BufferedSink
import okio.ForwardingSink
import okio.buffer
import java.net.URLEncoder
import java.util.concurrent.TimeUnit

private const val UPLOAD_URL = "$SITE_URL/uploads/anime/video"

/** Тело запроса из выбранного файла с отсчётом процентов. */
private class ProgressBody(private val file: PickedMedia, private val onProgress: (Int) -> Unit) : RequestBody() {
    override fun contentType() = "application/octet-stream".toMediaType()
    override fun contentLength() = file.size
    override fun writeTo(sink: BufferedSink) {
        var sent = 0L
        var last = -1
        val counting = object : ForwardingSink(sink) {
            override fun write(source: Buffer, byteCount: Long) {
                super.write(source, byteCount)
                sent += byteCount
                if (file.size > 0) {
                    val p = (sent * 100 / file.size).toInt()
                    if (p != last) { last = p; onProgress(p) }
                }
            }
        }.buffer()
        file.upload.writeTo(counting)
        counting.flush()
    }
}

actual suspend fun uploadAnimeVideo(file: PickedMedia, onProgress: (Int) -> Unit): Result<String> = withContext(Dispatchers.IO) {
    runCatching {
        // Большой файл на медленном канале идёт долго: без таймаута записи и чтения
        val client = sharedOkHttp.newBuilder().writeTimeout(0, TimeUnit.MILLISECONDS).readTimeout(30, TimeUnit.MINUTES).build()
        val request = Request.Builder()
            .url(UPLOAD_URL)
            .header("X-File-Name", URLEncoder.encode(file.name, "UTF-8").replace("+", "%20"))
            .post(ProgressBody(file, onProgress))
            .build()
        client.newCall(request).execute().use { resp ->
            val text = resp.body.string()
            if (!resp.isSuccessful) {
                val msg = runCatching { Json.parseToJsonElement(text).jsonObject["message"]?.jsonPrimitive?.content }.getOrNull()
                error(msg ?: when (resp.code) {
                    413 -> "Файл слишком большой"
                    403 -> "Нет доступа: нужен администратор"
                    else -> "Не удалось загрузить видео (${resp.code})"
                })
            }
            Json.parseToJsonElement(text).jsonObject["file"]?.jsonPrimitive?.content ?: error("Сервер вернул неожиданный ответ")
        }
    }
}

actual suspend fun deleteUploadedAnimeVideo(path: String) {
    withContext(Dispatchers.IO) {
        runCatching {
            sharedOkHttp.newCall(Request.Builder().url("$UPLOAD_URL?file=" + URLEncoder.encode(path, "UTF-8")).delete().build()).execute().close()
        }
    }
}
