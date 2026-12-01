package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.CreateStoryMutation
import ru.anidale.app.graphql.DeleteStoryMutation
import ru.anidale.app.graphql.StoriesQuery
import ru.anidale.app.graphql.StoryViewersQuery
import ru.anidale.app.graphql.ViewStoryMutation
import ru.anidale.app.graphql.fragment.StoryFields

data class StoryGroupModel(val userId: Int, val login: String, val avatar: String, val stories: List<StoryFields>, val allSeen: Boolean)

data class StoriesState(val groups: List<StoryGroupModel> = emptyList(), val uploading: Boolean = false, val error: String? = null)

/** Истории на 24 часа: свои первыми, затем непросмотренные, затем просмотренные (порядок даёт сервер). */
class StoriesViewModel : ViewModel() {
    private val _state = MutableStateFlow(StoriesState())
    val state: StateFlow<StoriesState> = _state.asStateFlow()

    init {
        load()
    }

    fun load() {
        viewModelScope.launch {
            val g = apollo.query(StoriesQuery()).execute().data?.getStories ?: return@launch
            _state.update {
                it.copy(groups = g.map { x ->
                    val u = x.user.ownerFields
                    StoryGroupModel(u.id ?: 0, u.login.orEmpty(), u.avatar.orEmpty(), x.stories.map { s -> s.storyFields }, x.allSeen)
                })
            }
        }
    }

    fun seen(story: StoryFields) {
        if (story.seen) return
        _state.update { s ->
            s.copy(groups = s.groups.map { g ->
                val stories = g.stories.map { if (it.id == story.id) it.copy(seen = true) else it }
                g.copy(stories = stories, allSeen = stories.all { it.seen })
            })
        }
        viewModelScope.launch { apollo.mutation(ViewStoryMutation(story.id)).execute() }
    }

    fun create(image: PickedMedia, text: String, communityId: Int? = null, done: () -> Unit) {
        _state.update { it.copy(uploading = true, error = null) }
        viewModelScope.launch {
            val r = apollo.mutation(CreateStoryMutation(image.upload, Optional.presentIfNotNull(text.trim().ifBlank { null }), Optional.presentIfNotNull(communityId))).execute()
            _state.update { it.copy(uploading = false, error = if (r.data == null) r.errorText() ?: "Не загрузилось" else null) }
            if (r.data != null) {
                load()
                done()
            }
        }
    }

    fun delete(story: StoryFields) {
        viewModelScope.launch {
            if (apollo.mutation(DeleteStoryMutation(story.id)).execute().data?.deleteStory == true) {
                _state.update { s ->
                    s.copy(groups = s.groups.map { g -> g.copy(stories = g.stories.filter { it.id != story.id }) }.filter { it.stories.isNotEmpty() })
                }
            }
        }
    }
}

/** Лента историй над записями: «＋ История» и кружки людей. */
fun LazyListScope.storiesRow(me: Me, vm: StoriesViewModel, onOpen: (Int) -> Unit, onAdd: () -> Unit) {
    item(key = "stories") {
        val s by vm.state.collectAsStateWithLifecycle()
        LazyRow(horizontalArrangement = Arrangement.spacedBy(12.dp), contentPadding = PaddingValues(vertical = 4.dp)) {
            if (s.groups.none { it.userId == me.id }) {
                item {
                    StoryBubble(null, "История", seen = true, add = true, onClick = onAdd)
                }
            }
            items(s.groups.size) { i ->
                val g = s.groups[i]
                StoryBubble(g.avatar, if (g.userId == me.id) "Вы" else g.login, seen = g.allSeen, add = false) { onOpen(i) }
            }
        }
    }
}

@Composable
private fun StoryBubble(avatar: String?, label: String, seen: Boolean, add: Boolean, onClick: () -> Unit) {
    Column(Modifier.width(68.dp).clickable(onClick = onClick), horizontalAlignment = Alignment.CenterHorizontally) {
        val ring = if (seen) Brush.linearGradient(listOf(MaterialTheme.colorScheme.outlineVariant, MaterialTheme.colorScheme.outlineVariant))
        else Brush.linearGradient(listOf(Color(0xFFB2452F), Color(0xFFE7925A)))
        Box(Modifier.size(64.dp).border(2.5.dp, ring, CircleShape).padding(4.dp), contentAlignment = Alignment.Center) {
            if (add) {
                Box(Modifier.fillMaxSize().clip(CircleShape).background(MaterialTheme.colorScheme.primaryContainer), contentAlignment = Alignment.Center) {
                    Text("＋", fontSize = 24.sp, color = MaterialTheme.colorScheme.onPrimaryContainer)
                }
            } else {
                Avatar(avatar.orEmpty(), 56.dp)
            }
        }
        Text(label, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 4.dp))
    }
}

private const val STORY_MS = 5000L

/** Просмотр историй на весь экран: тап справа — дальше, слева — назад, удержание — пауза. */
@Composable
fun StoryViewer(me: Me, vm: StoriesViewModel, startGroup: Int, onAdd: () -> Unit, onProfile: (Int) -> Unit, onClose: () -> Unit) {
    val s by vm.state.collectAsStateWithLifecycle()
    var gi by remember { mutableStateOf(startGroup) }
    val group = s.groups.getOrNull(gi)
    var si by remember(gi) { mutableStateOf(group?.stories?.indexOfFirst { !it.seen }?.takeIf { it >= 0 } ?: 0) }
    var progress by remember { mutableStateOf(0f) }
    var paused by remember { mutableStateOf(false) }
    var viewers by remember { mutableStateOf<List<StoryViewersQuery.StoryViewer>?>(null) }
    var askDelete by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val story = group?.stories?.getOrNull(si)

    fun next() {
        val g = group ?: return onClose()
        if (si < g.stories.size - 1) si++ else if (gi < s.groups.size - 1) gi++ else onClose()
    }
    fun prev() {
        if (si > 0) si-- else if (gi > 0) gi-- else si = 0
    }
    LaunchedEffect(story?.id) {
        progress = 0f
        story?.let(vm::seen)
    }
    LaunchedEffect(story?.id, paused, viewers, askDelete) {
        if (story == null || paused || viewers != null || askDelete) return@LaunchedEffect
        while (progress < 1f) {
            delay(50)
            progress += 50f / STORY_MS
        }
        next()
    }
    if (story == null) {
        LaunchedEffect(Unit) { onClose() }
        return
    }
    val mine = group.userId == me.id

    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            AsyncImage(
                imageUrl(story.high.ifBlank { story.medium }),
                null,
                Modifier.fillMaxSize().pointerInput(story.id) {
                    detectTapGestures(
                        onPress = {
                            paused = true
                            tryAwaitRelease()
                            paused = false
                        },
                        onTap = { o -> if (o.x > size.width / 3f) next() else prev() },
                    )
                },
                contentScale = ContentScale.Fit,
            )
            Column(Modifier.fillMaxWidth().safeDrawingPadding().padding(8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                    group.stories.forEachIndexed { i, _ ->
                        LinearProgressIndicator(
                            progress = { if (i < si) 1f else if (i == si) progress.coerceIn(0f, 1f) else 0f },
                            modifier = Modifier.weight(1f).height(3.dp),
                            color = Color.White,
                            trackColor = Color.White.copy(alpha = 0.3f),
                            drawStopIndicator = {},
                        )
                    }
                }
                Row(Modifier.padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.clickable { onClose(); onProfile(group.userId) }) { Avatar(group.avatar, 36.dp) }
                    Column(Modifier.weight(1f).padding(start = 8.dp)) {
                        Text(group.login, color = Color.White, fontWeight = FontWeight.SemiBold)
                        Text(shortTime(story.date), color = Color.White.copy(alpha = 0.7f), fontSize = 12.sp)
                    }
                    if (mine) TextButton(onClick = onAdd) { Text("＋", color = Color.White, fontSize = 20.sp) }
                    TextButton(onClick = onClose) { Text("✕", color = Color.White, fontSize = 20.sp) }
                }
            }
            Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().navigationBarsPadding().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (story.text.isNotBlank()) {
                    Text(
                        story.text,
                        color = Color.White,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.clip(RoundedCornerShape(12.dp)).background(Color.Black.copy(alpha = 0.5f)).padding(horizontal = 12.dp, vertical = 8.dp),
                    )
                }
                if (mine) {
                    Row(Modifier.padding(top = 12.dp)) {
                        TextButton(onClick = {
                            scope.launch { viewers = apollo.query(StoryViewersQuery(story.id)).execute().data?.storyViewers ?: emptyList() }
                        }) { Text("👁 ${story.viewsCount ?: 0}", color = Color.White) }
                        TextButton(onClick = { askDelete = true }) { Text("Удалить", color = Color.White) }
                    }
                }
            }
        }
        viewers?.let { list ->
            AlertDialog(
                onDismissRequest = { viewers = null },
                title = { Text("Просмотры") },
                text = {
                    if (list.isEmpty()) Text("Пока никто не посмотрел")
                    else LazyColumn(Modifier.heightIn(max = 400.dp)) {
                        items(list) { v ->
                            val u = v.user.ownerFields
                            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                Avatar(u.avatar.orEmpty(), 32.dp)
                                Text(u.login.orEmpty(), modifier = Modifier.weight(1f).padding(start = 8.dp))
                                Text(shortTime(v.date), fontSize = 12.sp)
                            }
                        }
                    }
                },
                confirmButton = { TextButton(onClick = { viewers = null }) { Text("Закрыть") } },
            )
        }
        if (askDelete) {
            AlertDialog(
                onDismissRequest = { askDelete = false },
                title = { Text("Удалить историю?") },
                confirmButton = {
                    TextButton(onClick = {
                        askDelete = false
                        vm.delete(story)
                        if (group.stories.size <= 1) onClose()
                    }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
                },
                dismissButton = { TextButton(onClick = { askDelete = false }) { Text("Отмена") } },
            )
        }
    }
}

/** Новая история: картинка из галереи и подпись. */
@Composable
fun AddStoryDialog(vm: StoriesViewModel, communityId: Int? = null, onClose: () -> Unit) {
    val s by vm.state.collectAsStateWithLifecycle()
    var image by remember { mutableStateOf<PickedMedia?>(null) }
    var text by remember { mutableStateOf("") }
    val pick = rememberMediaPicker { image = it.firstOrNull { p -> !p.isVideo } }
    LaunchedEffect(Unit) { pick() }
    AlertDialog(
        onDismissRequest = { if (!s.uploading) onClose() },
        title = { Text("Новая история") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val img = image
                if (img != null) {
                    AsyncImage(img.preview, null, Modifier.fillMaxWidth().height(260.dp).clip(RoundedCornerShape(12.dp)), contentScale = ContentScale.Crop)
                } else {
                    OutlinedButton(onClick = pick) { Text("Выбрать фото") }
                }
                OutlinedTextField(text, { text = it.take(200) }, placeholder = { Text("Подпись (необязательно)") }, maxLines = 3)
                Text("История видна 24 часа", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                s.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = {
            TextButton(enabled = image != null && !s.uploading, onClick = { image?.let { vm.create(it, text, communityId, onClose) } }) {
                if (s.uploading) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text("Опубликовать")
            }
        },
        dismissButton = { TextButton(enabled = !s.uploading, onClick = onClose) { Text("Отмена") } },
    )
}
