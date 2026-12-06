package ru.anidale.app

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.apollographql.apollo.api.Upload
import kotlinx.coroutines.launch
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlin.math.sin

/*
 * Редактор миниатюры аватара, как на сайте (features/avatar-editor): картинка под круглой рамкой,
 * пальцем — сдвиг, двумя — масштаб и поворот, кнопка поворота на 90° и точный наклон. Круг всегда закрыт картинкой.
 */

/** Вид: центр картинки (x, y) относительно центра рамки, поворот в градусах, масштаб (px экрана на px картинки). */
data class CropView(val x: Float, val y: Float, val scale: Float, val angle: Float)

private fun rad(deg: Float) = deg * PI.toFloat() / 180f

/** Поворот точки на angle градусов. */
fun rotatePoint(x: Float, y: Float, angle: Float): Offset {
    val a = rad(angle)
    return Offset(x * cos(a) - y * sin(a), x * sin(a) + y * cos(a))
}

/** Меньше этого масштаба картинка не закроет круг радиуса r. */
fun minCropScale(w: Int, h: Int, r: Float) = 2 * r / min(w, h)

/** Начальный вид: картинка ровно закрывает круг по короткой стороне. */
fun initialCropView(w: Int, h: Int, r: Float) = CropView(0f, 0f, minCropScale(w, h, r), 0f)

/** Не даёт показать пустоту в круге: масштаб не меньше минимального, сдвиг — пока круг внутри повёрнутой картинки. */
fun clampCropView(view: CropView, w: Int, h: Int, r: Float, maxZoom: Float = 8f): CropView {
    val minS = minCropScale(w, h, r)
    val scale = view.scale.coerceIn(minS, minS * maxZoom)
    // Центр круга относительно центра картинки, в её собственных осях
    val local = rotatePoint(-view.x, -view.y, -view.angle)
    val limitX = max(0f, w * scale / 2 - r)
    val limitY = max(0f, h * scale / 2 - r)
    val back = rotatePoint(local.x.coerceIn(-limitX, limitX), local.y.coerceIn(-limitY, limitY), view.angle)
    return CropView(-back.x + 0f, -back.y + 0f, scale, view.angle)
}

/** Увеличение в factor раз с точкой (px, py) на месте. */
fun zoomCropAt(view: CropView, factor: Float, px: Float, py: Float) =
    view.copy(scale = view.scale * factor, x = px + (view.x - px) * factor, y = py + (view.y - py) * factor)

/** Поворот на delta градусов вокруг точки (px, py). */
fun rotateCropAt(view: CropView, delta: Float, px: Float, py: Float): CropView {
    val moved = rotatePoint(view.x - px, view.y - py, delta)
    return view.copy(angle = view.angle + delta, x = px + moved.x, y = py + moved.y)
}

/** Остаток угла от ближайших 90° — то, что показывает ползунок наклона. */
fun fineAngle(angle: Float) = angle - (angle / 90f).roundToInt() * 90f

/** То, что видно в круге, — на квадратную картинку size × size. */
fun renderCrop(image: ImageBitmap, view: CropView, r: Float, size: Int): ImageBitmap {
    val out = ImageBitmap(size, size)
    val canvas = androidx.compose.ui.graphics.Canvas(out)
    val k = size / (2 * r)
    canvas.drawRect(Rect(0f, 0f, size.toFloat(), size.toFloat()), Paint().apply { color = Color.White })
    canvas.translate(size / 2f + view.x * k, size / 2f + view.y * k)
    canvas.rotate(view.angle)
    canvas.scale(view.scale * k, view.scale * k)
    canvas.drawImageRect(
        image,
        dstOffset = IntOffset(-image.width / 2, -image.height / 2),
        dstSize = IntSize(image.width, image.height),
        paint = Paint().apply { filterQuality = FilterQuality.High },
    )
    return out
}

/** Сторона итоговой миниатюры — как на сайте. */
private const val AVATAR_OUTPUT = 800

/**
 * Во весь экран: выбранное фото под круглой рамкой. onDone получает готовый JPEG и возвращает текст ошибки
 * или null (тогда окно закрывает вызывающий).
 */
@Composable
fun AvatarEditor(media: PickedMedia, busy: Boolean, onCancel: () -> Unit, onDone: suspend (Upload) -> String?) {
    var image by remember(media.key) { mutableStateOf<ImageBitmap?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var stage by remember { mutableStateOf(IntSize.Zero) }
    var view by remember { mutableStateOf<CropView?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(media.key) {
        image = loadPickedImage(media, 2048)
        if (image == null) error = "Не удалось открыть картинку"
    }
    val r = max(60f, min(stage.width, stage.height) * 0.42f)
    val img = image
    LaunchedEffect(img, stage) { if (img != null && stage.width > 0) view = view?.let { clampCropView(it, img.width, img.height, r) } ?: initialCropView(img.width, img.height, r) }
    val apply: (CropView) -> Unit = { next -> img?.let { view = clampCropView(next, it.width, it.height, r) } }
    val currentView by rememberUpdatedState(view)

    Dialog(onDismissRequest = { if (!busy) onCancel() }, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding()) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                IconButton(onClick = onCancel, enabled = !busy) { LineIcon(LineIcons.Close, 24.dp, tint = Color.White) }
                Text("Миниатюра", color = Color.White, fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
            }
            Box(
                Modifier.weight(1f).fillMaxWidth().clipToBounds().onSizeChanged { stage = it }
                    .pointerInput(img, r) {
                        detectTransformGestures { centroid, pan, zoom, rotation ->
                            val v = currentView ?: return@detectTransformGestures
                            val c = Offset(centroid.x - size.width / 2f, centroid.y - size.height / 2f)
                            var next = v.copy(x = v.x + pan.x, y = v.y + pan.y)
                            next = zoomCropAt(next, zoom, c.x, c.y)
                            next = rotateCropAt(next, rotation, c.x, c.y)
                            apply(next)
                        }
                    },
                contentAlignment = Alignment.Center,
            ) {
                val v = view
                if (img != null && v != null) {
                    Canvas(Modifier.fillMaxSize()) {
                        val cx = size.width / 2
                        val cy = size.height / 2
                        translate(cx + v.x, cy + v.y) {
                            rotate(v.angle, pivot = Offset.Zero) {
                                scale(v.scale, pivot = Offset.Zero) {
                                    drawImage(img, dstOffset = IntOffset(-img.width / 2, -img.height / 2), dstSize = IntSize(img.width, img.height), filterQuality = FilterQuality.High)
                                }
                            }
                        }
                        // Затемнение вокруг круга и сама рамка
                        val hole = Path().apply {
                            fillType = PathFillType.EvenOdd
                            addRect(Rect(Offset.Zero, size))
                            addOval(Rect(Offset(cx - r, cy - r), Size(2 * r, 2 * r)))
                        }
                        drawPath(hole, Color.Black.copy(alpha = 0.6f))
                        drawCircle(Color.White, r, Offset(cx, cy), style = Stroke(2.dp.toPx()))
                    }
                } else if (error == null) CircularProgressIndicator(color = Color.White)
            }
            Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val fine = view?.let { fineAngle(it.angle) } ?: 0f
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    // Поворот на 90° — против часовой, как на сайте
                    ToolCircle(onClick = { view?.let { apply(rotateCropAt(it, -90f, 0f, 0f)) } }) { Text("⟲", color = Color.White, fontSize = 20.sp) }
                    Column(Modifier.width(200.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("${fine.roundToInt()}°", color = Color.White, fontSize = 13.sp)
                        Slider(
                            value = fine,
                            onValueChange = { value -> view?.let { apply(rotateCropAt(it, value - fineAngle(it.angle), 0f, 0f)) } },
                            valueRange = -45f..45f,
                            colors = SliderDefaults.colors(thumbColor = Color.White, activeTrackColor = Color.White, inactiveTrackColor = Color.White.copy(alpha = 0.3f)),
                        )
                    }
                    ToolCircle(onClick = { img?.let { view = initialCropView(it.width, it.height, r) } }) { Text("↺", color = Color.White, fontSize = 20.sp) }
                }
                Text("Двигайте пальцем · двумя пальцами — масштаб и поворот", color = Color.White.copy(alpha = 0.6f), fontSize = 13.sp)
                error?.let { Text(it, color = Color(0xFFFF6B6B), fontSize = 14.sp) }
                Box(
                    Modifier.fillMaxWidth().height(48.dp).clip(RoundedCornerShape(12.dp)).background(Color.White)
                        .pressable(enabled = !busy && view != null) {
                            val source = img ?: return@pressable
                            val v = view ?: return@pressable
                            error = null
                            scope.launch {
                                val bytes = encodeJpeg(renderCrop(source, v, r, AVATAR_OUTPUT))
                                error = if (bytes == null) "Не удалось подготовить картинку" else onDone(jpegUpload(bytes, "avatar.jpg"))
                            }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    if (busy) CircularProgressIndicator(Modifier.size(22.dp), color = Color.Black, strokeWidth = 2.dp)
                    else Text("Продолжить", color = Color.Black, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                }
            }
        }
    }
}

@Composable
private fun ToolCircle(onClick: () -> Unit, content: @Composable () -> Unit) {
    Box(Modifier.size(44.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.15f)).pressable(onClick = onClick), contentAlignment = Alignment.Center) { content() }
}
