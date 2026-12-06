package ru.anidale.app

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.CanvasDrawScope
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.apollographql.apollo.api.Upload
import kotlinx.coroutines.launch

/** Инструменты редактора — как на сайте. */
private enum class StoryTool(val icon: String, val title: String) {
    Text("Aa", "Текст"), Stickers("🙂", "Стикеры"), Brush("🖌", "Кисть"), Bg("🎨", "Фон"), Filters("◐", "Фильтры"), Adjust("☼", "Цветокоррекция")
}

/** Всё, что нарисовано на истории. */
private data class StoryScene(
    val photo: ImageBitmap?,
    /** Сильно уменьшенная копия фото: растянутая на весь холст, даёт размытую подложку вокруг фото. */
    val blurred: ImageBitmap?,
    val bg: Int?,
    val matrix: FloatArray?,
    val items: List<StoryItem>,
    val strokes: List<StoryStroke>,
    val selectedId: Int?,
)

/** Маленькая копия фото по «cover» на весь холст — после растяжения выглядит размытой. */
private fun blurCopy(photo: ImageBitmap): ImageBitmap {
    val w = 27
    val h = 48
    val out = ImageBitmap(w, h)
    val canvas = androidx.compose.ui.graphics.Canvas(out)
    val cover = maxOf(w.toFloat() / photo.width, h.toFloat() / photo.height)
    val dw = (photo.width * cover).toInt().coerceAtLeast(1)
    val dh = (photo.height * cover).toInt().coerceAtLeast(1)
    canvas.drawImageRect(photo, dstOffset = IntOffset((w - dw) / 2, (h - dh) / 2), dstSize = IntSize(dw, dh), paint = androidx.compose.ui.graphics.Paint().apply { filterQuality = FilterQuality.Medium })
    return out
}

private fun colorFilterOf(m: FloatArray?): ColorFilter? = m?.let {
    ColorFilter.colorMatrix(ColorMatrix(floatArrayOf(it[0], it[1], it[2], 0f, it[3], it[4], it[5], it[6], 0f, it[7], it[8], it[9], it[10], 0f, it[11], 0f, 0f, 0f, 1f, 0f)))
}

private val StoryTextStyle = TextStyle(fontWeight = FontWeight.Bold, textAlign = TextAlign.Center, shadow = Shadow(Color.Black.copy(alpha = 0.55f), blurRadius = 16f))

/** Рисует историю в системе координат 1080×1920 (вызывающий масштабирует под свой размер). */
private fun DrawScope.drawStory(scene: StoryScene, measurer: TextMeasurer) {
    val full = Size(STORY_W.toFloat(), STORY_H.toFloat())
    val filter = colorFilterOf(scene.matrix)
    val photo = scene.photo
    if (photo != null) {
        scene.blurred?.let { drawImage(it, dstSize = IntSize(STORY_W, STORY_H), filterQuality = FilterQuality.Low, colorFilter = filter) }
        val contain = minOf(STORY_W.toFloat() / photo.width, STORY_H.toFloat() / photo.height)
        val w = (photo.width * contain).toInt()
        val h = (photo.height * contain).toInt()
        drawImage(photo, dstOffset = IntOffset((STORY_W - w) / 2, (STORY_H - h) / 2), dstSize = IntSize(w, h), filterQuality = FilterQuality.High, colorFilter = filter)
    } else {
        val (from, to) = StoryBackgrounds[scene.bg ?: 0]
        drawRect(Brush.linearGradient(listOf(Color(from), Color(to)), Offset.Zero, Offset(full.width, full.height)), size = full, colorFilter = filter)
    }
    scene.strokes.forEach { s ->
        val first = s.points.firstOrNull() ?: return@forEach
        if (s.points.size == 1) {
            drawCircle(Color(s.color), s.width / 2, Offset(first.first * STORY_W, first.second * STORY_H))
            return@forEach
        }
        val path = Path().apply {
            moveTo(first.first * STORY_W, first.second * STORY_H)
            s.points.drop(1).forEach { (x, y) -> lineTo(x * STORY_W, y * STORY_H) }
        }
        drawPath(path, Color(s.color), style = Stroke(s.width, cap = StrokeCap.Round, join = StrokeJoin.Round))
    }
    // Размер шрифта задан в px холста: переводим в sp через плотность этого DrawScope
    scene.items.forEach { item ->
        val style = if (item.sticker) TextStyle(fontSize = (item.size / density / fontScale).sp, textAlign = TextAlign.Center)
        else StoryTextStyle.copy(color = Color(item.color), fontSize = (item.size / density / fontScale).sp)
        val layout = measurer.measure(item.text, style, density = this)
        val topLeft = Offset(item.x * STORY_W - layout.size.width / 2f, item.y * STORY_H - layout.size.height / 2f)
        drawText(layout, topLeft = topLeft)
        if (item.id == scene.selectedId) {
            drawRect(
                Color.White.copy(alpha = 0.9f),
                topLeft = topLeft - Offset(16f, 8f),
                size = Size(layout.size.width + 32f, layout.size.height + 16f),
                style = Stroke(4f, pathEffect = PathEffect.dashPathEffect(floatArrayOf(16f, 12f))),
            )
        }
    }
}

/** История без рамки выделения — картинкой 1080×1920. */
private fun exportBitmap(scene: StoryScene, measurer: TextMeasurer): ImageBitmap {
    val bitmap = ImageBitmap(STORY_W, STORY_H)
    val canvas = androidx.compose.ui.graphics.Canvas(bitmap)
    CanvasDrawScope().draw(Density(1f), LayoutDirection.Ltr, canvas, Size(STORY_W.toFloat(), STORY_H.toFloat())) { drawStory(scene.copy(selectedId = null), measurer) }
    return bitmap
}
/** Итоговая картинка 1080×1920 в JPEG. */
private fun exportStory(scene: StoryScene, measurer: TextMeasurer): ByteArray? = encodeJpeg(exportBitmap(scene, measurer))

/**
 * Редактор истории во весь экран, как во ВКонтакте (и как на сайте на телефоне): фото или цветной фон,
 * надписи, стикеры, рисунок, фильтры и цветокоррекция; инструменты столбиком справа, «Опубликовать» внизу.
 * onPublish получает JPEG и возвращает текст ошибки или null.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun StoryEditor(me: Me, publishing: Boolean, onClose: () -> Unit, onPublish: suspend (Upload) -> String?) {
    var photo by remember { mutableStateOf<ImageBitmap?>(null) }
    var blurred by remember { mutableStateOf<ImageBitmap?>(null) }
    var bg by remember { mutableStateOf<Int?>(null) }
    var preset by remember { mutableStateOf("none") }
    var adjust by remember { mutableStateOf(StoryAdjust()) }
    var items by remember { mutableStateOf(listOf<StoryItem>()) }
    var strokes by remember { mutableStateOf(listOf<StoryStroke>()) }
    var selectedId by remember { mutableStateOf<Int?>(null) }
    var tool by remember { mutableStateOf<StoryTool?>(null) }
    var brushColor by remember { mutableStateOf(0xFFFFFFFF) }
    var brushWidth by remember { mutableStateOf(16f) }
    var error by remember { mutableStateOf<String?>(null) }
    var loading by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val measurer = rememberTextMeasurer()
    val pick = rememberMediaPicker { picked ->
        val media = picked.firstOrNull { !it.isVideo } ?: return@rememberMediaPicker
        loading = true
        scope.launch {
            val img = loadPickedImage(media, 2048)
            loading = false
            if (img == null) error = "Не удалось открыть изображение"
            else { photo = img; blurred = blurCopy(img); bg = null; error = null }
        }
    }
    val hasBase = photo != null || bg != null
    val selected = items.firstOrNull { it.id == selectedId }
    val matrix = remember(preset, adjust) { storyMatrix(preset, adjust) }
    val scene = StoryScene(photo, blurred, bg, matrix, items, strokes, selectedId)
    val ready = canPublishStory(photo != null, bg != null, items, strokes)
    val currentTool by rememberUpdatedState(tool)
    val currentItems by rememberUpdatedState(items)

    fun patchSelected(f: (StoryItem) -> StoryItem) { items = items.map { if (it.id == selectedId) f(it) else it } }

    Dialog(onDismissRequest = { if (!publishing) onClose() }, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding().imePadding()) {
            Column(Modifier.fillMaxSize()) {
                // Сцена 9:16 — по центру, сколько помещается
                Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                    if (hasBase) Box(Modifier.aspectRatio(9f / 16f)) {
                        Canvas(
                            Modifier.fillMaxSize().clip(RoundedCornerShape(12.dp))
                                .pointerInput(Unit) {
                                    awaitEachGesture {
                                        val down = awaitFirstDown()
                                        fun norm(p: Offset) = p.x / size.width to p.y / size.height
                                        val (x0, y0) = norm(down.position)
                                        if (currentTool == StoryTool.Brush) {
                                            selectedId = null
                                            strokes = strokes + StoryStroke(brushColor, brushWidth, listOf(x0 to y0))
                                            drag(down.id) { change ->
                                                val pt = norm(change.position)
                                                strokes = strokes.dropLast(1) + strokes.last().let { it.copy(points = it.points + pt) }
                                                change.consume()
                                            }
                                            return@awaitEachGesture
                                        }
                                        val hit = hitItem(currentItems, x0, y0)
                                        selectedId = hit?.id
                                        if (hit == null) return@awaitEachGesture
                                        tool = if (hit.sticker) StoryTool.Stickers else StoryTool.Text
                                        val dx = hit.x - x0
                                        val dy = hit.y - y0
                                        drag(down.id) { change ->
                                            val (x, y) = norm(change.position)
                                            items = moveItem(items, hit.id, x + dx, y + dy)
                                            change.consume()
                                        }
                                    }
                                },
                        ) {
                            scale(size.width / STORY_W, size.height / STORY_H, pivot = Offset.Zero) { drawStory(scene, measurer) }
                        }
                        // Закрыть — слева сверху; инструменты — столбиком справа
                        CloseButton(!publishing, onClose)
                        Column(Modifier.align(Alignment.TopEnd).padding(10.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            StoryTool.entries.forEach { t ->
                                Box(
                                    Modifier.size(44.dp).clip(CircleShape).background(if (tool == t) Color.White else Color.Black.copy(alpha = 0.4f))
                                        .pressable { tool = if (tool == t) null else t },
                                    contentAlignment = Alignment.Center,
                                ) { Text(t.icon, color = if (tool == t) Color.Black else Color.White, fontSize = 18.sp, fontWeight = FontWeight.Bold) }
                            }
                        }
                    } else {
                        // Пока нет основы — выбрать фото или фон
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
                            if (loading) CircularProgressIndicator(color = Color.White)
                            else {
                                PillButton("Выбрать фото", filled = true, onClick = pick)
                                PillButton("Выбрать фон", filled = false) { bg = 0; tool = StoryTool.Bg }
                            }
                            error?.let { Text(it, color = Color(0xFFFF6B6B)) }
                        }
                    }
                }
                val panelTool = tool
                if (hasBase && panelTool != null) {
                    // Шторка инструмента: заголовок и «Готово», под ним — настройки
                    Column(
                        Modifier.fillMaxWidth().clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp)).background(Color(0xFF1C1C1E))
                            .heightIn(max = 320.dp).verticalScroll(rememberScrollState()).padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(panelTool.title, color = Color.White, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f))
                            Text("Готово", color = Color(0xFF4DA3FF), fontWeight = FontWeight.SemiBold, modifier = Modifier.clip(RoundedCornerShape(8.dp)).pressable { tool = null; selectedId = null }.padding(6.dp))
                        }
                        when (panelTool) {
                            StoryTool.Text -> {
                                val text = selected?.takeIf { !it.sticker }
                                PillButton("Добавить текст", filled = true) { val t = newText(items); items = items + t; selectedId = t.id }
                                if (text != null) {
                                    TextField(
                                        value = text.text,
                                        onValueChange = { v -> patchSelected { it.copy(text = v.take(200)) } },
                                        modifier = Modifier.fillMaxWidth(),
                                        colors = TextFieldDefaults.colors(focusedTextColor = Color.White, unfocusedTextColor = Color.White, focusedContainerColor = Color(0xFF2C2C2E), unfocusedContainerColor = Color(0xFF2C2C2E)),
                                    )
                                    Swatches(text.color) { c -> patchSelected { it.copy(color = c) } }
                                    LabeledSlider("Размер", text.size, 40f..220f) { v -> patchSelected { it.copy(size = v) } }
                                    PillButton("Удалить надпись", filled = false) { items = items.filter { it.id != text.id }; selectedId = null }
                                } else Hint("Нажмите на надпись на истории, чтобы изменить её")
                            }
                            StoryTool.Stickers -> {
                                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    StoryStickers.forEach { emoji ->
                                        Text(emoji, fontSize = 28.sp, modifier = Modifier.clip(RoundedCornerShape(8.dp)).pressable { val s = newSticker(items, emoji); items = items + s; selectedId = s.id }.padding(4.dp))
                                    }
                                }
                                selected?.takeIf { it.sticker }?.let { s ->
                                    LabeledSlider("Размер", s.size, 80f..500f) { v -> patchSelected { it.copy(size = v) } }
                                    PillButton("Удалить стикер", filled = false) { items = items.filter { it.id != s.id }; selectedId = null }
                                }
                            }
                            StoryTool.Brush -> {
                                Swatches(brushColor) { brushColor = it }
                                LabeledSlider("Толщина", brushWidth, 4f..60f) { brushWidth = it }
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    PillButton("Отменить", filled = false, enabled = strokes.isNotEmpty()) { strokes = strokes.dropLast(1) }
                                    PillButton("Очистить", filled = false, enabled = strokes.isNotEmpty()) { strokes = emptyList() }
                                }
                                Hint("Рисуйте пальцем по истории")
                            }
                            StoryTool.Bg -> {
                                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    StoryBackgrounds.forEachIndexed { i, (from, to) ->
                                        Box(
                                            Modifier.size(width = 44.dp, height = 72.dp).clip(RoundedCornerShape(8.dp))
                                                .background(Brush.linearGradient(listOf(Color(from), Color(to))))
                                                .border(if (bg == i && photo == null) 2.dp else 0.dp, Color.White, RoundedCornerShape(8.dp))
                                                .pressable { bg = i; photo = null; blurred = null },
                                        )
                                    }
                                }
                                PillButton(if (photo != null) "Другое фото" else "Выбрать фото", filled = false, onClick = pick)
                            }
                            StoryTool.Filters -> {
                                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    StoryFilters.forEach { f -> Chip(f.name, preset == f.id) { preset = f.id } }
                                }
                            }
                            StoryTool.Adjust -> {
                                LabeledSlider("Яркость", adjust.brightness.toFloat(), 50f..150f) { adjust = adjust.copy(brightness = it.toInt()) }
                                LabeledSlider("Контраст", adjust.contrast.toFloat(), 50f..150f) { adjust = adjust.copy(contrast = it.toInt()) }
                                LabeledSlider("Насыщенность", adjust.saturate.toFloat(), 0f..200f) { adjust = adjust.copy(saturate = it.toInt()) }
                                PillButton("Сбросить", filled = false, enabled = adjust != StoryAdjust()) { adjust = StoryAdjust() }
                            }
                        }
                    }
                } else {
                    // Нижняя строка: автор и срок, «Опубликовать»
                    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(me.avatar, 36.dp)
                        Column(Modifier.weight(1f).padding(start = 10.dp)) {
                            Text("Для всех", color = Color.White, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                            Text("исчезнет через 24 ч", color = Color.White.copy(alpha = 0.6f), fontSize = 12.sp)
                        }
                        Box(
                            Modifier.clip(RoundedCornerShape(20.dp)).background(if (ready && !publishing) Color(0xFF4DA3FF) else Color.White.copy(alpha = 0.2f))
                                .pressable(enabled = ready && !publishing) {
                                    error = null
                                    scope.launch {
                                        val bytes = exportStory(scene, measurer)
                                        error = if (bytes == null) "Не удалось собрать картинку" else onPublish(jpegUpload(bytes, "story.jpg"))
                                        if (error == null) onClose()
                                    }
                                }.padding(horizontal = 18.dp, vertical = 10.dp),
                        ) {
                            if (publishing) CircularProgressIndicator(Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp)
                            else Text("Опубликовать", color = Color.White, fontWeight = FontWeight.SemiBold)
                        }
                    }
                    if (hasBase) error?.let { Text(it, color = Color(0xFFFF6B6B), fontSize = 13.sp, modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp)) }
                }
            }
            // Без основы «Закрыть» — в углу экрана; с основой — поверх сцены
            if (!hasBase) CloseButton(!publishing, onClose)
        }
    }
}

@Composable
private fun CloseButton(enabled: Boolean, onClose: () -> Unit) {
    Box(
        Modifier.padding(10.dp).size(40.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.4f)).pressable(enabled = enabled, onClick = onClose),
        contentAlignment = Alignment.Center,
    ) { LineIcon(LineIcons.Close, 22.dp, tint = Color.White) }
}

@Composable
private fun PillButton(text: String, filled: Boolean, enabled: Boolean = true, onClick: () -> Unit) {
    Text(
        text,
        color = if (filled) Color.Black else Color.White.copy(alpha = if (enabled) 1f else 0.4f),
        fontWeight = FontWeight.SemiBold,
        modifier = Modifier.clip(RoundedCornerShape(20.dp)).background(if (filled) Color.White else Color.White.copy(alpha = 0.12f))
            .pressable(enabled = enabled, onClick = onClick).padding(horizontal = 18.dp, vertical = 10.dp),
    )
}

@Composable
private fun Chip(text: String, active: Boolean, onClick: () -> Unit) {
    Text(
        text,
        color = if (active) Color.Black else Color.White,
        fontSize = 14.sp,
        modifier = Modifier.clip(RoundedCornerShape(16.dp)).background(if (active) Color.White else Color.White.copy(alpha = 0.12f))
            .pressable(onClick = onClick).padding(horizontal = 14.dp, vertical = 8.dp),
    )
}

@Composable
private fun Swatches(value: Long, onPick: (Long) -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        StoryColors.forEach { c ->
            Box(
                Modifier.size(30.dp).clip(CircleShape).background(Color(c))
                    .border(if (c == value) 3.dp else 1.dp, if (c == value) Color(0xFF4DA3FF) else Color.White.copy(alpha = 0.4f), CircleShape)
                    .pressable { onPick(c) },
            )
        }
    }
}

@Composable
private fun LabeledSlider(label: String, value: Float, range: ClosedFloatingPointRange<Float>, onChange: (Float) -> Unit) {
    Column {
        Row {
            Text(label, color = Color.White.copy(alpha = 0.8f), fontSize = 13.sp, modifier = Modifier.weight(1f))
            Text(value.toInt().toString(), color = Color.White.copy(alpha = 0.6f), fontSize = 13.sp)
        }
        Slider(
            value = value,
            onValueChange = onChange,
            valueRange = range,
            colors = SliderDefaults.colors(thumbColor = Color.White, activeTrackColor = Color(0xFF4DA3FF), inactiveTrackColor = Color.White.copy(alpha = 0.2f)),
        )
    }
}

@Composable
private fun Hint(text: String) = Text(text, color = Color.White.copy(alpha = 0.55f), fontSize = 13.sp)
