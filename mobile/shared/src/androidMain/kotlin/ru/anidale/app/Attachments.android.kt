package ru.anidale.app

import android.app.DownloadManager
import android.content.ContentResolver
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext
import com.apollographql.apollo.api.Upload
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okio.BufferedSink
import okio.source

@Composable
actual fun rememberMediaPicker(onPicked: (List<PickedMedia>) -> Unit): () -> Unit {
    val context = LocalContext.current
    val launcher = rememberLauncherForActivityResult(
        ActivityResultContracts.PickMultipleVisualMedia(MAX_ATTACHMENTS),
    ) { uris -> if (uris.isNotEmpty()) onPicked(uris.mapNotNull { describe(context, it) }) }
    return { launcher.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)) }
}

@Composable
actual fun rememberFilePicker(mime: String, onPicked: (List<PickedMedia>) -> Unit): () -> Unit {
    val context = LocalContext.current
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        if (uris.isNotEmpty()) onPicked(uris.mapNotNull { describe(context, it) })
    }
    return { launcher.launch(arrayOf(mime)) }
}

/** Имя, тип и размер файла из системы; null — файл недоступен. */
private fun describe(context: Context, uri: Uri): PickedMedia? {
    val resolver = context.contentResolver
    var name = "file"
    var size = -1L
    resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
        if (c.moveToFirst()) {
            c.getString(0)?.let { name = it }
            if (!c.isNull(1)) size = c.getLong(1)
        }
    } ?: return null
    val mime = resolver.getType(uri) ?: "application/octet-stream"
    return PickedMedia(uri.toString(), name, mime, size, uri, UriUpload(resolver, uri, mime, size, name))
}

/** Файл для multipart-запроса GraphQL: читается из системы потоком прямо в сеть. */
private class UriUpload(
    private val resolver: ContentResolver,
    private val uri: Uri,
    override val contentType: String,
    override val contentLength: Long,
    override val fileName: String,
) : Upload {
    override fun writeTo(sink: BufferedSink) {
        val input = resolver.openInputStream(uri) ?: error("Файл недоступен")
        input.source().use { sink.writeAll(it) }
    }
}

actual fun downloadFile(url: String, name: String): Boolean = runCatching {
    val context = appContext()
    val httpUrl = url.toHttpUrlOrNull() ?: return false
    // Вложения сообщений отдаются только участникам диалога: передаём cookie сессии загрузчику
    val cookie = sharedOkHttp.cookieJar.loadForRequest(httpUrl).joinToString("; ") { "${it.name}=${it.value}" }
    val request = DownloadManager.Request(Uri.parse(url))
        .setTitle(name)
        .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
        .addRequestHeader("Cookie", cookie)
    // До Android 10 в общие «Загрузки» без разрешения не писать — тогда в папку приложения
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
        request.setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, name)
    } else {
        request.setDestinationInExternalFilesDir(context, Environment.DIRECTORY_DOWNLOADS, name)
    }
    (context.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager).enqueue(request)
    true
}.getOrDefault(false)
