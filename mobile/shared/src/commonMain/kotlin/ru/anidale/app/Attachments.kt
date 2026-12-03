package ru.anidale.app

import androidx.compose.runtime.Composable
import com.apollographql.apollo.api.Upload

/** Сколько файлов сервер принимает в одном сообщении (maxAttachN). */
const val MAX_ATTACHMENTS = 10

/**
 * Выбранное из галереи фото или видео, готовое к отправке. upload читает файл потоком при отправке —
 * большое видео не грузится в память целиком. preview — что показать в Coil (адрес файла на устройстве).
 */
class PickedMedia(
    val key: String,
    val name: String,
    val mime: String,
    val size: Long,
    val preview: Any,
    val upload: Upload,
) {
    val isVideo: Boolean get() = mime.startsWith("video/")
}

/**
 * Системный выбор фото и видео. Возвращает функцию, которая открывает выбор; выбранное приходит в onPicked.
 * На Android — фото-пикер системы (без разрешений на память), на iOS — пока недоступно.
 */
@Composable
expect fun rememberMediaPicker(onPicked: (List<PickedMedia>) -> Unit): () -> Unit

/**
 * Скачать вложение в «Загрузки» системным загрузчиком (с уведомлением и cookie сессии — файл закрытый).
 * false — скачать не получилось.
 */
expect fun downloadFile(url: String, name: String): Boolean

/** Выбор файлов из системы по типу (например, аудио для музыки). */
@Composable
expect fun rememberFilePicker(mime: String, onPicked: (List<PickedMedia>) -> Unit): () -> Unit

/**
 * Серия аниме для админки: файл уходит потоком на /uploads/anime/video (как на сайте — гигабайтный
 * файл GraphQL не принимает). Возвращает путь загруженного файла или текст ошибки.
 */
expect suspend fun uploadAnimeVideo(file: PickedMedia, onProgress: (Int) -> Unit): Result<String>

/** Убрать загруженный файл, если серию не удалось сохранить. */
expect suspend fun deleteUploadedAnimeVideo(path: String)
