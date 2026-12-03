package ru.anidale.app

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** Что можно создать — пункты меню «Создать» (плюсик в шапке ленты и кнопка в профиле). */
enum class CreateKind(val title: String, val icon: String) {
    Story("История", "story"),
    Post("Пост", "edit"),
    Article("Статья", "note"),
    Poll("Опрос", "poll"),
    Photo("Фото", "photo"),
    Clip("Клип", "clip"),
    Video("Видео", "video"),
}

/** Нижний лист «Создать», как во ВКонтакте: заголовок и список с иконками. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CreateSheet(onDismiss: () -> Unit, onPick: (CreateKind) -> Unit) {
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = state, containerColor = MaterialTheme.colorScheme.surfaceContainerLowest) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(bottom = 12.dp)) {
            Text("Создать", fontSize = 28.sp, fontWeight = FontWeight.Bold, modifier = Modifier.padding(start = 20.dp, bottom = 8.dp))
            CreateKind.entries.forEach { k ->
                Row(
                    Modifier.fillMaxWidth().pressable(ripple = true) { onDismiss(); onPick(k) }.padding(horizontal = 20.dp, vertical = 13.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SiteIcon(k.icon, 26.dp, tint = MaterialTheme.colorScheme.onSurface)
                    Spacer(Modifier.width(18.dp))
                    Text(k.title, fontSize = 19.sp, fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

/** Прячется при прокрутке вниз и появляется при прокрутке вверх — для плавающей кнопки «Создать». */
class HideOnScroll : NestedScrollConnection {
    var visible by mutableStateOf(true)
        private set

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (available.y < -4f) visible = false else if (available.y > 4f) visible = true
        return Offset.Zero
    }
}

/** Плавающая кнопка «+ Создать» во всю ширину, как в профиле ВКонтакте. */
@Composable
fun CreateFab(visible: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    AnimatedVisibility(
        visible,
        modifier = modifier,
        enter = slideInVertically { it * 2 } + fadeIn(),
        exit = slideOutVertically { it * 2 } + fadeOut(),
    ) {
        val c = MaterialTheme.colorScheme
        Surface(
            shape = RoundedCornerShape(50),
            color = c.surfaceContainerLowest.copy(alpha = 0.96f),
            shadowElevation = 8.dp,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp)
                .border(1.dp, c.outlineVariant, RoundedCornerShape(50)),
        ) {
            Row(
                Modifier.fillMaxWidth().pressable(onClick = onClick).height(52.dp),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SiteIcon("plus", 24.dp, tint = c.onSurface)
                Spacer(Modifier.width(8.dp))
                Text("Создать", fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
            }
        }
    }
}
