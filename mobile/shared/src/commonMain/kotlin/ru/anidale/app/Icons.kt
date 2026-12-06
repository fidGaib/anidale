package ru.anidale.app

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.ui.composed
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import coil3.compose.LocalPlatformContext
import coil3.request.ImageRequest

/**
 * Иконка сайта из client/public/icons (встроена в приложение, см. SiteIconsData.kt): коричневые SVG,
 * как на сайте. muted — серая полупрозрачная, как неактивные вкладки сайта.
 */
@Composable
fun SiteIcon(name: String, size: Dp = 24.dp, modifier: Modifier = Modifier, muted: Boolean = false, tint: Color? = null) {
    val svg = SiteSvg[name] ?: return
    val context = LocalPlatformContext.current
    val request = remember(name) {
        ImageRequest.Builder(context).data(svg.encodeToByteArray()).memoryCacheKey("site-icon:$name").build()
    }
    val filter = remember(muted, tint) {
        when {
            tint != null -> ColorFilter.tint(tint)
            muted -> ColorFilter.colorMatrix(ColorMatrix().apply { setToSaturation(0f) })
            else -> null
        }
    }
    AsyncImage(request, null, modifier.size(size), colorFilter = filter, alpha = if (muted) 0.55f else 1f)
}

/** Линейные иконки сайта (entities/post/action-icons.tsx, pages/music/icons.tsx): контуры 24×24 цветом текста. */
object LineIcons {
    private fun circle(cx: Float, cy: Float, r: Float) = "M${cx - r} ${cy}a$r $r 0 1 0 ${2 * r} 0a$r $r 0 1 0 ${-2 * r} 0Z"
    private fun rect(x: Float, y: Float, w: Float, h: Float, rx: Float) =
        "M${x + rx} ${y}h${w - 2 * rx}a$rx $rx 0 0 1 $rx ${rx}v${h - 2 * rx}a$rx $rx 0 0 1 ${-rx} ${rx}h${-(w - 2 * rx)}a$rx $rx 0 0 1 ${-rx} ${-rx}v${-(h - 2 * rx)}a$rx $rx 0 0 1 $rx ${-rx}Z"

    private fun icon(name: String, filled: Boolean, stroke: Float, vararg paths: String): ImageVector =
        ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).apply {
            paths.forEach { d ->
                addPath(
                    pathData = PathParser().parsePathString(d).toNodes(),
                    fill = if (filled) SolidColor(Color.Black) else null,
                    stroke = if (filled) null else SolidColor(Color.Black),
                    strokeLineWidth = stroke,
                    strokeLineCap = StrokeCap.Round,
                    strokeLineJoin = StrokeJoin.Round,
                )
            }
        }.build()

    // Действия записи
    val Heart = icon("heart", false, 1.9f, "M12 20.5s-7.5-4.6-9.3-9.4C1.5 7.8 3.6 4.5 7 4.5c2 0 3.3 1.1 5 3 1.7-1.9 3-3 5-3 3.4 0 5.5 3.3 4.3 6.6-1.8 4.8-9.3 9.4-9.3 9.4z")
    val HeartFilled = icon("heart-filled", true, 1.9f, "M12 20.5s-7.5-4.6-9.3-9.4C1.5 7.8 3.6 4.5 7 4.5c2 0 3.3 1.1 5 3 1.7-1.9 3-3 5-3 3.4 0 5.5 3.3 4.3 6.6-1.8 4.8-9.3 9.4-9.3 9.4z")
    val Comment = icon("comment", false, 1.9f, "M20.5 11.5c0 4.4-3.8 8-8.5 8-1.3 0-2.6-.3-3.7-.8L3.5 20l1.4-3.9C4 14.8 3.5 13.2 3.5 11.5c0-4.4 3.8-8 8.5-8s8.5 3.6 8.5 8z")
    val Share = icon("share", false, 1.9f, "M14 5l6 6-6 6", "M20 11H11c-4.4 0-7 2.6-7 7v1")
    val Views = icon("views", false, 1.9f, "M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z", circle(12f, 12f, 3f))

    // Плеер и общие
    val Play = icon("play", true, 1.8f, "M8 5.5v13a1 1 0 0 0 1.53.85l10-6.5a1 1 0 0 0 0-1.7l-10-6.5A1 1 0 0 0 8 5.5Z")
    val Pause = icon("pause", true, 1.8f, rect(6f, 5f, 4f, 14f, 1.2f), rect(14f, 5f, 4f, 14f, 1.2f))
    val Prev = icon("prev", true, 1.8f, "M18 5.5v13a1 1 0 0 1-1.54.84L9 14.4V19a1 1 0 0 1-2 0V5a1 1 0 0 1 2 0v4.6l7.46-4.94A1 1 0 0 1 18 5.5Z")
    val Next = icon("next", true, 1.8f, "M6 5.5v13a1 1 0 0 0 1.54.84L15 14.4V19a1 1 0 0 0 2 0V5a1 1 0 0 0-2 0v4.6L7.54 4.66A1 1 0 0 0 6 5.5Z")
    val Like = icon("like", false, 1.8f, "M12 20s-7.5-4.6-7.5-9.4A4.1 4.1 0 0 1 12 7.6a4.1 4.1 0 0 1 7.5 3C19.5 15.4 12 20 12 20Z")
    val LikeFilled = icon("like-filled", true, 1.8f, "M12 20s-7.5-4.6-7.5-9.4A4.1 4.1 0 0 1 12 7.6a4.1 4.1 0 0 1 7.5 3C19.5 15.4 12 20 12 20Z")
    val Plus = icon("plus", false, 1.8f, "M12 5v14M5 12h14")
    val Dots = icon("dots", true, 1.8f, circle(12f, 5f, 1.8f), circle(12f, 12f, 1.8f), circle(12f, 19f, 1.8f))
    val Shuffle = icon("shuffle", false, 1.8f, "M17 3h4v4M21 3l-7 7M7 21H3v-4M3 21l7-7M17 21h4v-4M21 21l-7-7M7 3H3v4M3 3l7 7")
    val Repeat = icon("repeat", false, 1.8f, "M17 2l4 4-4 4", "M3 11V9a4 4 0 0 1 4-4h14", "M7 22l-4-4 4-4", "M21 13v2a4 4 0 0 1-4 4H3")
    val Search = icon("search", false, 1.8f, circle(11f, 11f, 6.5f), "m16 16 4.5 4.5")
    val Close = icon("close", false, 1.8f, "m6 6 12 12M18 6 6 18")
    val Trash = icon("trash", false, 1.8f, "M4 7h16M10 4h4M6 7l1 13h10l1-13M10 11v5M14 11v5")
    val Edit = icon("edit", false, 1.8f, "M4 20h4L20 8l-4-4L4 16Z", "m14 6 4 4")
    val Download = icon("download", false, 1.8f, "M12 4v10m0 0 4-4m-4 4-4-4M4 19h16")
    val Upload = icon("upload", false, 1.8f, "M12 20V9m0 0 4 4m-4-4-4 4M4 5h16")
    val Note = icon("note", false, 1.8f, "M9 18V6l11-2v12", circle(6f, 18f, 3f), circle(17f, 16f, 3f))
    val Wave = icon("wave", false, 1.8f, "M3 12h2.5l2-6 3 12 2.5-9 2 6H21")
    val Clock = icon("clock", false, 1.8f, circle(12f, 12f, 8.5f), "M12 7v5.5l3.5 2")
    val Disc = icon("disc", false, 1.8f, circle(12f, 12f, 9f), circle(12f, 12f, 2.5f))
    val Poll = icon("poll", false, 2f, "M5 20V11M12 20V4M19 20v-7")
    val Back = icon("back", false, 2f, "M15 5l-7 7 7 7")
    val Lock = icon("lock", false, 1.8f, rect(5f, 11f, 14f, 9f, 2f), "M8 11V8a4 4 0 0 1 8 0v3")
    val Pin = icon("pin", false, 1.8f, "M9 4h6l-1 6 3 3H7l3-3z", "M12 13v7")
    val Star = icon("star", false, 1.6f, "M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8L3.5 9.7l5.9-.9z")
    val StarFilled = icon("star-filled", true, 1.6f, "M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8L3.5 9.7l5.9-.9z")
    val DotsH = icon("dots-h", true, 1.8f, circle(5f, 12f, 1.8f), circle(12f, 12f, 1.8f), circle(19f, 12f, 1.8f))

    // Меню записи (features/post-viewer/post-menu.tsx) и меню аватара (widgets/profile/avatar-menu.tsx)
    val MenuEdit = icon("m-edit", false, 1.8f, "M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z")
    val MenuPin = icon("m-pin", false, 1.8f, "M12 17v5M9 10.8V4h6v6.8l2.5 3.2h-11Z")
    val MenuUnpin = icon("m-unpin", false, 1.8f, "M12 17v5M9 4h6v6.8l2.5 3.2h-11L9 10.8ZM3 3l18 18")
    val MenuArchive = icon("m-archive", false, 1.8f, "M3 4h18v4H3zM5 8v12h14V8M10 12h4")
    val MenuUnarchive = icon("m-unarchive", false, 1.8f, "M3 4h18v4H3zM5 8v12h14V8M12 18v-6M9.5 14.5 12 12l2.5 2.5")
    val MenuBookmark = icon("m-bookmark", false, 1.8f, "M6 3h12v18l-6-4-6 4Z")
    val MenuUnbookmark = icon("m-unbookmark", false, 1.8f, "M6 3h12v18l-6-4-6 4ZM3 3l18 18")
    val MenuCopy = icon("m-copy", false, 1.8f, "M9 9h11v11H9zM5 15H4V4h11v1")
    val MenuReport = icon("m-report", false, 1.8f, "M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20ZM12 7v6M12 16.5v.01")
    val MenuRemove = icon("m-remove", false, 1.8f, "M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3")
    val MenuStory = icon("m-story", false, 1.8f, "M12 3a9 9 0 1 0 9 9M16 3.5a9 9 0 0 1 4.5 4.5M12 8v8M8 12h8")
    val MenuWatch = icon("m-watch", false, 1.8f, "M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18ZM10 8.5v7l6-3.5Z")
    val MenuOpen = icon("m-open", false, 1.8f, "M12 12a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7ZM5.5 19a6.5 6.5 0 0 1 13 0M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18Z")
    val ChevronDown = icon("chevron-down", false, 2f, "m6 9 6 6 6-6")
    val Grid = icon("grid", false, 2f, rect(3f, 3f, 18f, 8f, 1.5f), rect(3f, 13f, 8f, 8f, 1.5f), rect(13f, 13f, 8f, 8f, 1.5f))
    val Slider = icon("slider", false, 2f, rect(5f, 4f, 14f, 13f, 1.5f), "M9 21h.01M12 21h.01M15 21h.01")
}

/** Пункт меню с контурной иконкой, как на сайте; danger — красный (пожаловаться, удалить). */
@Composable
fun IconMenuAction(icon: ImageVector, title: String, danger: Boolean = false, enabled: Boolean = true, action: () -> Unit) {
    val color = if (danger) androidx.compose.material3.MaterialTheme.colorScheme.error else androidx.compose.material3.MaterialTheme.colorScheme.onSurface
    androidx.compose.foundation.layout.Row(
        Modifier.fillMaxWidth().clickable(enabled = enabled, onClick = action).padding(horizontal = 22.dp, vertical = 13.dp),
        verticalAlignment = androidx.compose.ui.Alignment.CenterVertically,
        horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(14.dp),
    ) {
        LineIcon(icon, 22.dp, tint = color)
        androidx.compose.material3.Text(title, fontSize = 16.sp, color = color)
    }
}

/** Линейная иконка цветом текста (или tint). */
@Composable
fun LineIcon(icon: ImageVector, size: Dp = 22.dp, tint: Color = LocalContentColor.current, modifier: Modifier = Modifier) =
    Icon(icon, null, modifier.size(size), tint = tint)

/** Стрелка «назад» в шапке экранов. */
@Composable
fun BackArrow() = LineIcon(LineIcons.Back, 24.dp)


/**
 * Нажатие с «пружинкой»: при удержании элемент чуть сжимается (как hover/active-эффект иконок сайта).
 * ripple = false — без волны, только масштаб (вкладки, плитки).
 */
fun Modifier.pressable(enabled: Boolean = true, ripple: Boolean = true, onClick: () -> Unit): Modifier = composed {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed && enabled) 0.88f else 1f, spring(dampingRatio = 0.55f, stiffness = 700f))
    this
        .graphicsLayer { scaleX = scale; scaleY = scale }
        .clickable(interactionSource = source, indication = if (ripple) LocalIndication.current else null, enabled = enabled, onClick = onClick)
}

/** IconButton приложения: та же кнопка Material, но иконка «пружинит» при нажатии. */
@Composable
fun IconButton(onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, content: @Composable () -> Unit) {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed && enabled) 0.85f else 1f, spring(dampingRatio = 0.55f, stiffness = 700f))
    androidx.compose.material3.IconButton(onClick = onClick, modifier = modifier, enabled = enabled, interactionSource = source) {
        androidx.compose.foundation.layout.Box(Modifier.graphicsLayer { scaleX = scale; scaleY = scale }) { content() }
    }
}
