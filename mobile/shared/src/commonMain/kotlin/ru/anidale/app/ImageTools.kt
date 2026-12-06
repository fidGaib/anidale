package ru.anidale.app

import androidx.compose.ui.graphics.ImageBitmap
import com.apollographql.apollo.api.DefaultUpload
import com.apollographql.apollo.api.Upload

/**
 * Картинка из галереи в памяти — для редакторов аватара и историй. Длинная сторона уменьшается до maxSide,
 * поворот по EXIF учтён. null — открыть не получилось.
 */
expect suspend fun loadPickedImage(media: PickedMedia, maxSide: Int): ImageBitmap?

/** Готовая картинка в JPEG; null — не получилось. */
expect fun encodeJpeg(image: ImageBitmap, quality: Int = 92): ByteArray?

/** JPEG из редактора как файл для GraphQL-загрузки. */
fun jpegUpload(bytes: ByteArray, name: String): Upload =
    DefaultUpload.Builder().content(bytes).contentType("image/jpeg").fileName(name).build()
