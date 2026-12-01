package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.MarkReadMutation
import ru.anidale.app.graphql.MessagesQuery
import ru.anidale.app.graphql.PeerReadQuery
import ru.anidale.app.graphql.PresenceQuery
import ru.anidale.app.graphql.SendMessageMutation

private const val PAGE = 40

data class ChatState(
    /** Новые первыми — список рисуется снизу вверх. */
    val messages: List<ChatMessage> = emptyList(),
    val loading: Boolean = true,
    val loadingOlder: Boolean = false,
    val hasMore: Boolean = true,
    /** До какого сообщения дочитал собеседник: у своих сообщений до него — две галочки. */
    val peerRead: Int = 0,
    val presence: String = "",
    val sending: Boolean = false,
    val error: String? = null,
)

class ChatViewModel(private val myId: Int, private val peerId: Int) : ViewModel() {
    private val _state = MutableStateFlow(ChatState())
    val state: StateFlow<ChatState> = _state.asStateFlow()

    init {
        viewModelScope.launch {
            val r = apollo.query(MessagesQuery(peerId, Optional.Absent, PAGE)).execute()
            val list = r.data?.getMessages?.map { it.messageFields.toChat() }
            _state.update {
                if (list != null) it.copy(messages = list, loading = false, hasMore = list.size == PAGE)
                else it.copy(loading = false, error = r.errorText())
            }
            markRead()
        }
        viewModelScope.launch {
            val read = apollo.query(PeerReadQuery(peerId)).execute().data?.getPeerRead ?: 0
            _state.update { it.copy(peerRead = maxOf(it.peerRead, read)) }
        }
        viewModelScope.launch {
            val p = apollo.query(PresenceQuery(peerId)).execute().data?.getPresence
            val text = when {
                p == null -> ""
                p.online -> "в сети"
                p.hidden -> "был(а) недавно"
                p.lastSeenAt != null -> "был(а) ${shortTime(p.lastSeenAt)}"
                else -> ""
            }
            _state.update { it.copy(presence = text) }
        }
        viewModelScope.launch {
            Realtime.events.collect { e ->
                when (e.type) {
                    "newMessage" -> parseWsMessage(e.data)?.takeIf { it.inDialog() }?.let { m ->
                        add(m)
                        if (m.senderId == peerId) markRead()
                    }
                    "messageUpdated" -> parseWsMessage(e.data)?.takeIf { it.inDialog() }?.let { m ->
                        _state.update { s -> s.copy(messages = s.messages.map { if (it.id == m.id) m else it }) }
                    }
                    "messagesRead" -> if (e.data.intField("reader") == peerId) {
                        val upTo = e.data.intField("upTo") ?: 0
                        _state.update { it.copy(peerRead = maxOf(it.peerRead, upTo)) }
                    }
                    "presence" -> if (e.data.intField("userId") == peerId) {
                        _state.update { it.copy(presence = "в сети") }
                    }
                }
            }
        }
    }

    private fun ChatMessage.inDialog() =
        (senderId == peerId && recipientId == myId) || (senderId == myId && recipientId == peerId)

    /** Добавить новое сообщение, если его ещё нет (своё приходит и ответом, и по сокету). */
    private fun add(m: ChatMessage) = _state.update { s ->
        if (s.messages.any { it.id == m.id }) s else s.copy(messages = listOf(m) + s.messages)
    }

    private fun markRead() {
        viewModelScope.launch { apollo.mutation(MarkReadMutation(peerId)).execute() }
    }

    fun loadOlder() {
        val s = _state.value
        if (s.loading || s.loadingOlder || !s.hasMore) return
        val oldest = s.messages.lastOrNull()?.id ?: return
        _state.update { it.copy(loadingOlder = true) }
        viewModelScope.launch {
            val r = apollo.query(MessagesQuery(peerId, Optional.present(oldest), PAGE)).execute()
            val older = r.data?.getMessages?.map { it.messageFields.toChat() }.orEmpty()
            _state.update { st ->
                val known = st.messages.map { it.id }.toSet()
                st.copy(
                    messages = st.messages + older.filter { it.id !in known },
                    loadingOlder = false,
                    hasMore = r.data != null && older.size == PAGE,
                )
            }
        }
    }

    /** Текст и/или фото и видео (до 10); файлы уходят потоком в одном запросе multipart. */
    fun send(text: String, files: List<PickedMedia>, onSent: () -> Unit) {
        val clean = text.trim()
        if ((clean.isEmpty() && files.isEmpty()) || _state.value.sending) return
        _state.update { it.copy(sending = true, error = null) }
        viewModelScope.launch {
            val r = apollo.mutation(
                SendMessageMutation(
                    to = peerId,
                    text = if (clean.isEmpty()) Optional.Absent else Optional.present(clean),
                    files = if (files.isEmpty()) Optional.Absent else Optional.present(files.map { it.upload }),
                    replyTo = Optional.Absent,
                ),
            ).execute()
            val m = r.data?.sendMessage?.messageFields?.toChat()
            if (m != null) {
                add(m)
                onSent()
            }
            _state.update { it.copy(sending = false, error = if (m == null) r.errorText() ?: "Не отправилось" else null) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(me: Me, peer: Peer, onBack: () -> Unit) {
    val vm: ChatViewModel = viewModel(key = "chat-${peer.id}") { ChatViewModel(me.id, peer.id) }
    val state by vm.state.collectAsStateWithLifecycle()
    val list = rememberLazyListState()
    var draft by remember { mutableStateOf("") }
    // Выбранные фото и видео, ещё не отправленные
    val pending = remember { mutableStateListOf<PickedMedia>() }
    val pick = rememberMediaPicker { picked ->
        val room = MAX_ATTACHMENTS - pending.size
        pending.addAll(picked.filter { p -> pending.none { it.key == p.key } }.take(room))
    }
    // Открытые на весь экран фото (адреса альбома и с какого начать) или видео
    var photos by remember { mutableStateOf<Pair<List<String>, Int>?>(null) }
    var video by remember { mutableStateOf<String?>(null) }
    photos?.let { (urls, start) -> PhotoViewer(urls, start) { photos = null } }
    video?.let { VideoViewer(it) { video = null } }

    // Долистали почти до самых старых — подгружаем ещё
    val nearTop by remember { derivedStateOf { list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 } }
    LaunchedEffect(nearTop, state.messages.size) {
        if (state.messages.isNotEmpty() && nearTop >= state.messages.size - 5) vm.loadOlder()
    }
    // Новое сообщение внизу — показываем его, если и так были внизу
    LaunchedEffect(state.messages.firstOrNull()?.id) {
        if (list.firstVisibleItemIndex <= 1) list.animateScrollToItem(0)
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) } },
                title = {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Avatar(peer.avatar, 38.dp)
                        Column {
                            Text(peer.login, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (state.presence.isNotEmpty()) {
                                Text(
                                    state.presence,
                                    fontSize = 12.sp,
                                    color = if (state.presence == "в сети") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding()) {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                when {
                    state.loading -> CircularProgressIndicator(Modifier.align(Alignment.Center))
                    state.messages.isEmpty() -> Text(
                        state.error ?: "Сообщений пока нет — напишите первым",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.align(Alignment.Center).padding(24.dp),
                    )
                    else -> LazyColumn(
                        state = list,
                        reverseLayout = true,
                        modifier = Modifier.fillMaxSize(),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                        contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                    ) {
                        items(state.messages, key = { it.id }) { m ->
                            MessageBubble(
                                m,
                                mine = m.senderId == me.id,
                                read = m.id <= state.peerRead,
                                onPhoto = { urls, i -> photos = urls to i },
                                onVideo = { video = it },
                            )
                        }
                        if (state.loadingOlder) {
                            item { Box(Modifier.fillMaxWidth().padding(8.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(24.dp)) } }
                        }
                    }
                }
            }
            state.error?.takeIf { state.messages.isNotEmpty() }?.let {
                Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 16.dp))
            }
            if (pending.isNotEmpty()) PendingRow(pending, enabled = !state.sending) { pending.remove(it) }
            Composer(
                text = draft,
                onText = { draft = it },
                hasFiles = pending.isNotEmpty(),
                sending = state.sending,
                onAttach = pick,
            ) {
                vm.send(draft, pending.toList()) {
                    draft = ""
                    pending.clear()
                }
            }
        }
    }
}

@Composable
private fun Composer(
    text: String,
    onText: (String) -> Unit,
    hasFiles: Boolean,
    sending: Boolean,
    onAttach: () -> Unit,
    onSend: () -> Unit,
) {
    val canSend = (text.isNotBlank() || hasFiles) && !sending
    Row(
        Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 4.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(onClick = onAttach, enabled = !sending) {
            Text("＋", fontSize = 26.sp, color = MaterialTheme.colorScheme.primary)
        }
        OutlinedTextField(
            value = text,
            onValueChange = onText,
            placeholder = { Text("Сообщение") },
            shape = RoundedCornerShape(24.dp),
            maxLines = 5,
            modifier = Modifier.weight(1f).heightIn(min = 48.dp),
        )
        IconButton(onClick = onSend, enabled = canSend) {
            if (sending) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            else Text("➤", fontSize = 22.sp, color = if (canSend) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** Выбранные, но не отправленные фото и видео: миниатюры с крестиком «убрать». */
@Composable
private fun PendingRow(files: List<PickedMedia>, enabled: Boolean, onRemove: (PickedMedia) -> Unit) {
    LazyRow(
        contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier = Modifier.fillMaxWidth().padding(top = 6.dp),
    ) {
        items(files, key = { it.key }) { f ->
            Box(Modifier.size(72.dp).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant)) {
                if (f.isVideo) {
                    Box(Modifier.fillMaxSize().background(Color(0xFF1B1B1B)), contentAlignment = Alignment.Center) {
                        Text("▶", color = Color.White, fontSize = 20.sp)
                    }
                } else {
                    AsyncImage(model = f.preview, contentDescription = f.name, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
                }
                if (enabled) {
                    Box(
                        Modifier.align(Alignment.TopEnd).padding(3.dp).size(22.dp).clip(CircleShape)
                            .background(Color.Black.copy(alpha = 0.6f)).clickable { onRemove(f) },
                        contentAlignment = Alignment.Center,
                    ) { Text("✕", color = Color.White, fontSize = 12.sp) }
                }
            }
        }
    }
}

@Composable
private fun MessageBubble(
    m: ChatMessage,
    mine: Boolean,
    read: Boolean,
    onPhoto: (List<String>, Int) -> Unit,
    onVideo: (String) -> Unit,
) {
    val images = m.attachments.filter { it.kind == "image" }
    val others = m.attachments.filter { it.kind != "image" }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = if (mine) Arrangement.End else Arrangement.Start) {
        Surface(
            shape = RoundedCornerShape(16.dp),
            color = if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
            modifier = Modifier.widthIn(max = 300.dp),
        ) {
            Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                m.forwardedFrom?.let { Text("↪ Переслано от $it", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary) }
                m.replyText?.let {
                    Text(
                        it,
                        fontSize = 13.sp,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.clip(RoundedCornerShape(6.dp))
                            .background(MaterialTheme.colorScheme.primary.copy(alpha = 0.08f))
                            .padding(horizontal = 8.dp, vertical = 4.dp),
                    )
                }
                if (images.isNotEmpty()) Album(images) { i -> onPhoto(images.map { imageUrl(it.file) }, i) }
                others.filter { it.kind == "video" }.forEach { a -> VideoTile(a) { onVideo(storageUrl(a.file)) } }
                others.filter { it.kind != "video" }.forEach { a ->
                    val icon = when (a.kind) { "video" -> "▶"; "audio" -> "♪"; else -> "📎" }
                    Text("$icon ${a.name}", maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp)
                }
                if (m.text.isNotBlank()) Text(m.text, fontSize = 15.sp)
                Row(Modifier.align(Alignment.End), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (m.edited) Text("изменено", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(clockTime(m.date), fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (mine) Text(if (read) "✓✓" else "✓", fontSize = 11.sp, color = MaterialTheme.colorScheme.primary)
                }
            }
        }
    }
}

/**
 * Фото сообщения плиткой, как на сайте: сетка из 6 долей — два фото пополам, три — одно широкое и два,
 * четыре — 2×2, дальше ряды по три. Одно фото — в своих пропорциях.
 */
@Composable
private fun Album(images: List<ChatAttachment>, onOpen: (Int) -> Unit) {
    val shape = RoundedCornerShape(10.dp)
    if (images.size == 1) {
        val a = images[0]
        val ratio = if (a.width > 0 && a.height > 0) (a.width.toFloat() / a.height).coerceIn(0.6f, 1.8f) else 1f
        AsyncImage(
            model = imageUrl(a.file),
            contentDescription = a.name,
            contentScale = ContentScale.Crop,
            modifier = Modifier.width(260.dp).aspectRatio(ratio).clip(shape).clickable { onOpen(0) },
        )
        return
    }
    val spans = images.indices.map { albumSpan(images.size, it) }
    val rows = mutableListOf<List<Int>>()
    var current = mutableListOf<Int>()
    var sum = 0
    spans.forEachIndexed { i, s ->
        current.add(i); sum += s
        if (sum >= 6) { rows.add(current); current = mutableListOf(); sum = 0 }
    }
    if (current.isNotEmpty()) rows.add(current)
    Column(Modifier.width(260.dp).clip(shape), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        rows.forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                row.forEach { i ->
                    val span = spans[i]
                    AsyncImage(
                        model = imageUrl(images[i].thumb.ifBlank { images[i].file }),
                        contentDescription = images[i].name,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.weight(span.toFloat()).aspectRatio(if (span == 6) 1.6f else 1f)
                            .clickable { onOpen(i) }
                            .background(MaterialTheme.colorScheme.surfaceVariant),
                    )
                }
            }
        }
    }
}

/** Видео в сообщении: тёмная плашка с кнопкой «играть»; по нажатию — плеер на весь экран. */
@Composable
private fun VideoTile(a: ChatAttachment, onClick: () -> Unit) {
    Box(
        Modifier.width(260.dp).aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp))
            .background(Color(0xFF1B1B1B)).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.size(52.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.55f)),
            contentAlignment = Alignment.Center,
        ) { Text("▶", color = Color.White, fontSize = 22.sp) }
        Text(
            a.name,
            color = Color.White.copy(alpha = 0.85f),
            fontSize = 12.sp,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.align(Alignment.BottomStart).padding(8.dp),
        )
    }
}

/** Сколько из 6 долей ширины занимает фото номер index из count (как albumSpan на сайте). */
fun albumSpan(count: Int, index: Int): Int = when {
    count <= 1 -> 6
    count == 2 || count == 4 -> 3
    count == 3 -> if (index == 0) 6 else 3
    count % 3 == 2 && index < 2 -> 3
    count % 3 == 1 && index == 0 -> 6
    else -> 2
}
