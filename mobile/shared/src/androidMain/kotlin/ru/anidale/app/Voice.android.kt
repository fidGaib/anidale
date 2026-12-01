package ru.anidale.app

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.media.MediaRecorder
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat
import com.apollographql.apollo.api.Upload
import okio.BufferedSink
import okio.source
import java.io.File

@Composable
actual fun rememberVoiceRecorder(): VoiceRecorder {
    val context = LocalContext.current
    val recorder = remember { AndroidVoiceRecorder(context.applicationContext) }
    // Доступ к микрофону спрашиваем при первой записи
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        recorder.onPermission(granted)
    }
    recorder.askPermission = { permission.launch(Manifest.permission.RECORD_AUDIO) }
    DisposableEffect(recorder) { onDispose { recorder.cancel() } }
    return recorder
}

/** Голосовое в AAC (.m4a, 64 кбит/с, моно) — сервер принимает его как аудио, сайт его играет. */
private class AndroidVoiceRecorder(private val context: Context) : VoiceRecorder {
    var askPermission: () -> Unit = {}
    private var pending: ((Boolean) -> Unit)? = null
    private var recorder: MediaRecorder? = null
    private var file: File? = null

    override fun start(onStarted: (Boolean) -> Unit) {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            onStarted(begin())
        } else {
            pending = onStarted
            askPermission()
        }
    }

    fun onPermission(granted: Boolean) {
        val callback = pending ?: return
        pending = null
        callback(granted && begin())
    }

    private fun begin(): Boolean = runCatching {
        val out = File(context.cacheDir, "voice-${System.currentTimeMillis()}.m4a")
        @Suppress("DEPRECATION")
        val r = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) MediaRecorder(context) else MediaRecorder()
        r.setAudioSource(MediaRecorder.AudioSource.MIC)
        r.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
        r.setAudioEncoder(MediaRecorder.AudioEncoder.AAC)
        r.setAudioChannels(1)
        r.setAudioSamplingRate(44_100)
        r.setAudioEncodingBitRate(64_000)
        r.setOutputFile(out.absolutePath)
        r.prepare()
        r.start()
        recorder = r
        file = out
        true
    }.getOrElse {
        release()
        false
    }

    override fun stop(): PickedMedia? {
        val r = recorder ?: return null
        val out = file
        // Слишком короткая запись бросает исключение — такую не отправляем
        val ok = runCatching { r.stop() }.isSuccess
        release()
        if (!ok || out == null || !out.exists() || out.length() == 0L) {
            out?.delete()
            return null
        }
        val name = "Голосовое.m4a"
        return PickedMedia(out.absolutePath, name, "audio/mp4", out.length(), out, FileUpload(out, name))
    }

    override fun cancel() {
        recorder?.let { runCatching { it.stop() } }
        release()
        file?.delete()
        file = null
    }

    private fun release() {
        recorder?.release()
        recorder = null
    }
}

/** Файл с устройства для отправки; после отправки он больше не нужен. */
private class FileUpload(private val file: File, override val fileName: String) : Upload {
    override val contentType = "audio/mp4"
    override val contentLength = file.length()
    override fun writeTo(sink: BufferedSink) {
        file.source().use { sink.writeAll(it) }
    }
}
