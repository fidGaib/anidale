package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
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
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import coil3.compose.AsyncImage
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Быстрые реакции в меню сообщения — те же, что на сайте чаще всего ставят. */
private val QuickReactions = listOf("👍", "❤️", "😂", "😮", "😢", "🔥")

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(me: Me, peer: Peer, onBack: () -> Unit, onProfile: (Int) -> Unit = {}) {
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
    // Ответ на сообщение или правка своего — показываются над полем ввода
    var replyTo by remember { mutableStateOf<ChatMessage?>(null) }
    var editing by remember { mutableStateOf<ChatMessage?>(null) }
    // Меню сообщения (долгое нажатие)
    var menuFor by remember { mutableStateOf<ChatMessage?>(null) }
    // Короткая подсказка внизу: «Скопировано», «Скачивается…»
    var notice by remember { mutableStateOf<String?>(null) }
    // Голосовое: идёт ли запись и сколько секунд
    val voice = rememberVoiceRecorder()
    var recording by remember { mutableStateOf(false) }
    var recSeconds by remember { mutableStateOf(0) }
    LaunchedEffect(recording) {
        while (recording) {
            delay(1000)
            recSeconds++
        }
    }
    LaunchedEffect(notice) {
        if (notice != null) {
            delay(2500)
            notice = null
        }
    }
    // Открытые на весь экран фото (адреса альбома и с какого начать), видео или аудио
    var photos by remember { mutableStateOf<Pair<List<String>, Int>?>(null) }
    var video by remember { mutableStateOf<String?>(null) }
    var audio by remember { mutableStateOf<ChatAttachment?>(null) }
    photos?.let { (urls, start) -> PhotoViewer(urls, start) { photos = null } }
    video?.let { VideoViewer(it) { video = null } }
    audio?.let { a -> AudioViewer(a.name, storageUrl(a.file)) { audio = null } }

    // Пересылаемое сообщение (выбор получателей) и подсвеченное после перехода
    var forwarding by remember { mutableStateOf<ChatMessage?>(null) }
    // Выбор нескольких сообщений: удалить или переслать разом
    val selected = remember { mutableStateListOf<Int>() }
    var forwardSelected by remember { mutableStateOf(false) }
    var deleteSelected by remember { mutableStateOf(false) }
    // Поиск по переписке
    var searching by remember { mutableStateOf(false) }
    var searchQuery by remember { mutableStateOf("") }
    var searchResults by remember { mutableStateOf<List<ChatMessage>?>(null) }
    LaunchedEffect(searchQuery, searching) {
        if (!searching || searchQuery.trim().length < 2) {
            searchResults = null
            return@LaunchedEffect
        }
        kotlinx.coroutines.delay(350)
        searchResults = vm.search(searchQuery.trim())
    }
    var forwardBusy by remember { mutableStateOf(false) }
    var highlight by remember { mutableStateOf<Int?>(null) }
    LaunchedEffect(highlight) {
        if (highlight != null) {
            delay(1600)
            highlight = null
        }
    }
    val scope = rememberCoroutineScope()

    // Перейти к сообщению: догрузить историю до него, прокрутить и мигнуть подсветкой
    fun jumpTo(id: Int) {
        scope.launch {
            val index = vm.ensureLoaded(id)
            if (index == null) {
                notice = "Сообщение не найдено"
            } else {
                list.animateScrollToItem(index)
                highlight = id
            }
        }
    }
    // Какой закреп показан в полосе: с самого нового, по нажатию — следующий, более старый
    var pinIndex by remember { mutableStateOf(0) }
    LaunchedEffect(state.pinned.size) { pinIndex = 0 }

    forwarding?.let { m ->
        ForwardSheet(
            myId = me.id,
            sending = forwardBusy,
            onDismiss = { forwarding = null },
        ) { to ->
            forwardBusy = true
            vm.forward(m.id, to) { ok ->
                forwardBusy = false
                if (ok) {
                    forwarding = null
                    notice = if (to.size == 1) "Переслано" else "Переслано ${to.size} получателям"
                }
            }
        }
    }

    if (forwardSelected) {
        ForwardSheet(myId = me.id, sending = forwardBusy, onDismiss = { forwardSelected = false }) { to ->
            forwardBusy = true
            vm.forwardMany(selected.toList(), to) { ok ->
                forwardBusy = false
                if (ok) {
                    forwardSelected = false
                    notice = "Переслано: ${selected.size}"
                    selected.clear()
                }
            }
        }
    }
    if (deleteSelected) {
        val allMine = state.messages.filter { it.id in selected }.all { it.senderId == me.id }
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { deleteSelected = false },
            title = { Text("Удалить ${selected.size} сообщ.?") },
            text = { Text(if (allMine) "Можно удалить только у себя или у обоих." else "Чужие сообщения удаляются только у вас.") },
            confirmButton = {
                Column(horizontalAlignment = Alignment.End) {
                    if (allMine) androidx.compose.material3.TextButton(onClick = {
                        deleteSelected = false
                        vm.deleteMany(selected.toList(), true) { selected.clear() }
                    }) { Text("Удалить у всех", color = MaterialTheme.colorScheme.error) }
                    androidx.compose.material3.TextButton(onClick = {
                        deleteSelected = false
                        vm.deleteMany(selected.toList(), false) { selected.clear() }
                    }) { Text("Удалить у себя", color = MaterialTheme.colorScheme.error) }
                }
            },
            dismissButton = { androidx.compose.material3.TextButton(onClick = { deleteSelected = false }) { Text("Отмена") } },
        )
    }

    @Suppress("DEPRECATION")
    val clipboard = LocalClipboardManager.current
    menuFor?.let { m ->
        MessageMenu(
            m = m,
            mine = m.senderId == me.id,
            onDismiss = { menuFor = null },
            onReact = { vm.react(m.id, it) },
            onReply = { replyTo = m; editing = null },
            onCopy = { clipboard.setText(AnnotatedString(m.text)); notice = "Скопировано" },
            onEdit = { editing = m; replyTo = null; draft = m.text },
            onDelete = { forEveryone -> vm.delete(m.id, forEveryone) },
            pinned = state.pinned.any { it.id == m.id },
            onPin = { vm.pin(m.id, state.pinned.none { it.id == m.id }) },
            onForward = { forwarding = m },
            onSelect = { selected.clear(); selected.add(m.id) },
        )
    }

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
            if (selected.isNotEmpty()) TopAppBar(
                navigationIcon = { IconButton(onClick = { selected.clear() }) { Text("✕", fontSize = 20.sp) } },
                title = { Text("Выбрано: ${selected.size}", fontWeight = FontWeight.SemiBold) },
                actions = {
                    androidx.compose.material3.TextButton(onClick = { forwardSelected = true }) { Text("Переслать") }
                    androidx.compose.material3.TextButton(onClick = { deleteSelected = true }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
                },
            ) else if (searching) TopAppBar(
                navigationIcon = { IconButton(onClick = { searching = false; searchQuery = "" }) { Text("←", fontSize = 22.sp) } },
                title = {
                    androidx.compose.material3.OutlinedTextField(
                        value = searchQuery,
                        onValueChange = { searchQuery = it },
                        placeholder = { Text("Поиск по переписке") },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth().padding(end = 12.dp),
                    )
                },
            ) else TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) } },
                actions = { IconButton(onClick = { searching = true }) { Text("⌕", fontSize = 22.sp) } },
                title = {
                    Row(
                        Modifier.clickable { onProfile(peer.id) },
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Avatar(peer.avatar, 38.dp)
                        Column {
                            Text(peer.login, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            val status = if (state.typing) "печатает…" else state.presence
                            if (status.isNotEmpty()) {
                                Text(
                                    status,
                                    fontSize = 12.sp,
                                    color = if (state.typing || status == "в сети") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding()) {
            if (state.pinned.isNotEmpty()) {
                val pins = state.pinned.reversed() // новые первыми
                val at = pinIndex.coerceIn(0, pins.lastIndex)
                PinnedBar(message = pins[at], position = at + 1, total = pins.size) {
                    jumpTo(pins[at].id)
                    pinIndex = (at + 1) % pins.size
                }
            }
            Box(Modifier.weight(1f).fillMaxWidth()) {
                val found = searchResults
                when {
                    searching -> LazyColumn(Modifier.fillMaxSize()) {
                        when {
                            searchQuery.trim().length < 2 -> item { Text("Введите хотя бы два символа", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp)) }
                            found == null -> item { Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                            found.isEmpty() -> item { Text("Ничего не нашлось", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp)) }
                            else -> items(found, key = { "s" + it.id }) { m ->
                                Column(
                                    Modifier.fillMaxWidth().clickable {
                                        searching = false
                                        searchQuery = ""
                                        jumpTo(m.id)
                                    }.padding(horizontal = 16.dp, vertical = 10.dp),
                                ) {
                                    Text((if (m.senderId == me.id) "Вы" else peer.login) + " · " + shortTime(m.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    Text(m.label(), maxLines = 3, overflow = TextOverflow.Ellipsis)
                                }
                            }
                        }
                    }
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
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                    ) {
                        items(state.messages, key = { it.id }) { m ->
                            val picked = m.id in selected
                            Box(Modifier.fillMaxWidth().background(if (picked) MaterialTheme.colorScheme.primary.copy(alpha = 0.15f) else Color.Transparent)) {
                            MessageBubble(
                                m,
                                myId = me.id,
                                read = m.id <= state.peerRead,
                                onPhoto = { urls, i -> photos = urls to i },
                                onVideo = { video = it },
                                onAudio = { audio = it },
                                onFile = { a ->
                                    notice = if (downloadFile(storageUrl(a.file), a.name)) "Скачивается в «Загрузки»" else "Не удалось скачать"
                                },
                                onReact = { vm.react(m.id, it) },
                                onMenu = { menuFor = m },
                                highlighted = highlight == m.id,
                                onReplyClick = { m.replyToId?.let { jumpTo(it) } },
                            )
                            // В режиме выбора нажатие отмечает сообщение, а не открывает вложение
                            if (selected.isNotEmpty()) {
                                Box(Modifier.matchParentSize().clickable { if (picked) selected.remove(m.id) else selected.add(m.id) })
                            }
                            }
                        }
                        if (state.loadingOlder) {
                            item { Box(Modifier.fillMaxWidth().padding(8.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(24.dp)) } }
                        }
                    }
                }
                notice?.let {
                    Surface(
                        shape = RoundedCornerShape(20.dp),
                        color = MaterialTheme.colorScheme.inverseSurface,
                        modifier = Modifier.align(Alignment.BottomCenter).padding(12.dp),
                    ) { Text(it, color = MaterialTheme.colorScheme.inverseOnSurface, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }
                }
            }
            state.error?.takeIf { state.messages.isNotEmpty() }?.let {
                Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 16.dp))
            }
            replyTo?.let { r ->
                ContextBar(if (r.senderId == me.id) "Ответ на ваше сообщение" else "Ответ ${peer.login}", r.label()) { replyTo = null }
            }
            editing?.let { e ->
                ContextBar("Изменение", e.label()) { editing = null; draft = "" }
            }
            if (pending.isNotEmpty() && editing == null) PendingRow(pending, enabled = !state.sending) { pending.remove(it) }
            if (recording) {
                RecordingBar(
                    seconds = recSeconds,
                    onCancel = { voice.cancel(); recording = false },
                    onSend = {
                        val file = voice.stop()
                        recording = false
                        if (file == null) notice = "Запись слишком короткая"
                        else vm.send("", listOf(file), replyTo?.id) { replyTo = null }
                    },
                )
            } else Composer(
                text = draft,
                onText = {
                    if (it.length > draft.length && editing == null) vm.onTyping()
                    draft = it
                },
                hasFiles = pending.isNotEmpty() && editing == null,
                sending = state.sending,
                canAttach = editing == null,
                onAttach = pick,
                // Поле пустое — вместо «отправить» микрофон
                onMic = if (editing == null) {
                    {
                        voice.start { ok ->
                            if (ok) { recSeconds = 0; recording = true } else notice = "Нет доступа к микрофону"
                        }
                    }
                } else null,
            ) {
                val e = editing
                if (e != null) {
                    vm.edit(e.id, draft) { editing = null; draft = "" }
                } else {
                    vm.send(draft, pending.toList(), replyTo?.id) {
                        draft = ""
                        pending.clear()
                        replyTo = null
                    }
                }
            }
        }
    }
}

/** Закреплённое сообщение над перепиской: «Закреплённое 1 из 3» и текст; нажатие — перейти к нему. */
@Composable
private fun PinnedBar(message: ChatMessage, position: Int, total: Int, onClick: () -> Unit) {
    Column {
        Row(
            Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.width(3.dp).height(34.dp).background(MaterialTheme.colorScheme.primary))
            Column(Modifier.weight(1f).padding(start = 8.dp)) {
                Text(
                    if (total > 1) "Закреплённое $position из $total" else "Закреплённое сообщение",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.primary,
                )
                Text(message.label(), fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Text("📌", fontSize = 16.sp)
        }
        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
    }
}

/** Полоса над полем ввода: на что отвечаем или что правим, с крестиком «отменить». */
@Composable
private fun ContextBar(title: String, text: String, onCancel: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp, top = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(3.dp).height(36.dp).background(MaterialTheme.colorScheme.primary))
        Column(Modifier.weight(1f).padding(start = 8.dp)) {
            Text(title, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary)
            Text(text, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        IconButton(onClick = onCancel) { Text("✕", fontSize = 16.sp) }
    }
}

@Composable
private fun Composer(
    text: String,
    onText: (String) -> Unit,
    hasFiles: Boolean,
    sending: Boolean,
    canAttach: Boolean,
    onAttach: () -> Unit,
    onMic: (() -> Unit)?,
    onSend: () -> Unit,
) {
    val canSend = (text.isNotBlank() || hasFiles) && !sending
    val showMic = onMic != null && text.isBlank() && !hasFiles && !sending
    Row(
        Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 4.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(onClick = onAttach, enabled = canAttach && !sending) {
            Text("＋", fontSize = 26.sp, color = if (canAttach) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        OutlinedTextField(
            value = text,
            onValueChange = onText,
            placeholder = { Text("Сообщение") },
            shape = RoundedCornerShape(24.dp),
            maxLines = 5,
            modifier = Modifier.weight(1f).heightIn(min = 48.dp),
        )
        if (showMic) {
            IconButton(onClick = onMic) { Text("🎤", fontSize = 22.sp) }
        } else {
            IconButton(onClick = onSend, enabled = canSend) {
                if (sending) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                else Text("➤", fontSize = 22.sp, color = if (canSend) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** Идёт запись голосового: мигающая точка, время, «Отмена» и «Отправить». */
@Composable
private fun RecordingBar(seconds: Int, onCancel: () -> Unit, onSend: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            Modifier.size(12.dp).clip(CircleShape)
                .background(MaterialTheme.colorScheme.error.copy(alpha = if (seconds % 2 == 0) 1f else 0.4f)),
        )
        Text("Запись  ${recordTime(seconds)}", fontSize = 16.sp, modifier = Modifier.weight(1f))
        androidx.compose.material3.TextButton(onClick = onCancel) { Text("Отмена") }
        IconButton(onClick = onSend) { Text("➤", fontSize = 22.sp, color = MaterialTheme.colorScheme.primary) }
    }
}

/** Выбранные, но не отправленные фото и видео: миниатюры с крестиком «убрать». */
@Composable
private fun PendingRow(files: List<PickedMedia>, enabled: Boolean, onRemove: (PickedMedia) -> Unit) {
    LazyRow(
        contentPadding = PaddingValues(horizontal = 12.dp),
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

/** Меню сообщения снизу: быстрые реакции и действия. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MessageMenu(
    m: ChatMessage,
    mine: Boolean,
    onDismiss: () -> Unit,
    onReact: (String) -> Unit,
    onReply: () -> Unit,
    onCopy: () -> Unit,
    onEdit: () -> Unit,
    onDelete: (forEveryone: Boolean) -> Unit,
    pinned: Boolean,
    onPin: () -> Unit,
    onForward: () -> Unit,
    onSelect: () -> Unit,
) {
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
            horizontalArrangement = Arrangement.SpaceEvenly,
        ) {
            QuickReactions.forEach { e ->
                Text(
                    e,
                    fontSize = 28.sp,
                    modifier = Modifier.clip(CircleShape).clickable { onReact(e); onDismiss() }.padding(8.dp),
                )
            }
        }
        HorizontalDivider(Modifier.padding(vertical = 6.dp))
        @Composable
        fun Action(title: String, danger: Boolean = false, action: () -> Unit) = Text(
            title,
            fontSize = 16.sp,
            color = if (danger) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.fillMaxWidth().clickable { action(); onDismiss() }.padding(horizontal = 24.dp, vertical = 14.dp),
        )
        Action("Ответить", action = onReply)
        Action("Переслать", action = onForward)
        Action("Выбрать несколько", action = onSelect)
        Action(if (pinned) "Открепить" else "Закрепить", action = onPin)
        if (m.text.isNotBlank()) Action("Копировать текст", action = onCopy)
        if (mine && m.text.isNotBlank()) Action("Изменить", action = onEdit)
        Action("Удалить у себя", danger = true) { onDelete(false) }
        if (mine) Action("Удалить у всех", danger = true) { onDelete(true) }
        Spacer(Modifier.navigationBarsPadding().height(12.dp))
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MessageBubble(
    m: ChatMessage,
    myId: Int,
    read: Boolean,
    onPhoto: (List<String>, Int) -> Unit,
    onVideo: (String) -> Unit,
    onAudio: (ChatAttachment) -> Unit,
    onFile: (ChatAttachment) -> Unit,
    onReact: (String) -> Unit,
    onMenu: () -> Unit,
    highlighted: Boolean,
    onReplyClick: () -> Unit,
) {
    val mine = m.senderId == myId
    val images = m.attachments.filter { it.kind == "image" }
    val videos = m.attachments.filter { it.kind == "video" }
    val audios = m.attachments.filter { it.kind == "audio" }
    val files = m.attachments.filter { it.kind != "image" && it.kind != "video" && it.kind != "audio" }
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
            .background(if (highlighted) MaterialTheme.colorScheme.primary.copy(alpha = 0.12f) else Color.Transparent),
        horizontalArrangement = if (mine) Arrangement.End else Arrangement.Start,
    ) {
        Surface(
            shape = RoundedCornerShape(16.dp),
            color = if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
            modifier = Modifier.widthIn(max = 300.dp).pointerInput(m.id) { detectTapGestures(onLongPress = { onMenu() }) },
        ) {
            Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                m.forwardedFrom?.let { Text("↪ Переслано от $it", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary) }
                m.replyText?.let {
                    Row(
                        Modifier.clip(RoundedCornerShape(6.dp)).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.08f))
                            .clickable(onClick = onReplyClick),
                    ) {
                        Box(Modifier.width(3.dp).height(34.dp).background(MaterialTheme.colorScheme.primary))
                        Text(
                            it,
                            fontSize = 13.sp,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                        )
                    }
                }
                if (images.isNotEmpty()) Album(images, onMenu) { i -> onPhoto(images.map { imageUrl(it.file) }, i) }
                videos.forEach { a -> VideoTile(a, onMenu) { onVideo(storageUrl(a.file)) } }
                audios.forEach { a -> FileRow("♪", a, onMenu, onClick = { onAudio(a) }) }
                files.forEach { a -> FileRow("📎", a, onMenu, onClick = { onFile(a) }) }
                if (m.text.isNotBlank()) Text(m.text, fontSize = 15.sp)
                if (m.reactions.isNotEmpty()) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        m.reactions.grouped(myId).forEach { g ->
                            Text(
                                if (g.count > 1) "${g.emoji} ${g.count}" else g.emoji,
                                fontSize = 13.sp,
                                modifier = Modifier.clip(RoundedCornerShape(12.dp))
                                    .background(
                                        if (g.mine) MaterialTheme.colorScheme.primary.copy(alpha = 0.18f)
                                        else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.06f),
                                    )
                                    .clickable { onReact(g.emoji) }
                                    .padding(horizontal = 8.dp, vertical = 3.dp),
                            )
                        }
                    }
                }
                Row(Modifier.align(Alignment.End), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (m.edited) Text("изменено", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(clockTime(m.date), fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (mine) Text(if (read) "✓✓" else "✓", fontSize = 11.sp, color = MaterialTheme.colorScheme.primary)
                }
            }
        }
    }
}

/** Аудио или файл: значок, имя и размер; по нажатию — плеер или скачивание. */
@Composable
private fun FileRow(icon: String, a: ChatAttachment, onMenu: () -> Unit, onClick: () -> Unit) {
    Row(
        Modifier.widthIn(min = 200.dp).clip(RoundedCornerShape(12.dp))
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.06f))
            .combinedClickable(onClick = onClick, onLongClick = onMenu).padding(6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            Modifier.size(38.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.15f)),
            contentAlignment = Alignment.Center,
        ) { Text(icon, fontSize = 18.sp, color = MaterialTheme.colorScheme.primary) }
        Column(Modifier.widthIn(max = 200.dp)) {
            Text(a.name, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(formatSize(a.size.toLong()), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** Размер файла для людей: «840 КБ», «12,4 МБ». */
fun formatSize(bytes: Long): String = when {
    bytes < 1024 -> "$bytes Б"
    bytes < 1024 * 1024 -> "${bytes / 1024} КБ"
    bytes < 1024L * 1024 * 1024 -> oneDecimal(bytes / (1024.0 * 1024)) + " МБ"
    else -> oneDecimal(bytes / (1024.0 * 1024 * 1024)) + " ГБ"
}

private fun oneDecimal(v: Double): String {
    val tenths = kotlin.math.round(v * 10).toLong()
    return if (tenths % 10 == 0L) "${tenths / 10}" else "${tenths / 10},${tenths % 10}"
}

/**
 * Фото сообщения плиткой, как на сайте: сетка из 6 долей — два фото пополам, три — одно широкое и два,
 * четыре — 2×2, дальше ряды по три. Одно фото — в своих пропорциях.
 */
@Composable
private fun Album(images: List<ChatAttachment>, onMenu: () -> Unit, onOpen: (Int) -> Unit) {
    val shape = RoundedCornerShape(10.dp)
    if (images.size == 1) {
        val a = images[0]
        val ratio = if (a.width > 0 && a.height > 0) (a.width.toFloat() / a.height).coerceIn(0.6f, 1.8f) else 1f
        AsyncImage(
            model = imageUrl(a.file),
            contentDescription = a.name,
            contentScale = ContentScale.Crop,
            modifier = Modifier.width(260.dp).aspectRatio(ratio).clip(shape).combinedClickable(onClick = { onOpen(0) }, onLongClick = onMenu),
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
                            .combinedClickable(onClick = { onOpen(i) }, onLongClick = onMenu)
                            .background(MaterialTheme.colorScheme.surfaceVariant),
                    )
                }
            }
        }
    }
}

/** Видео в сообщении: тёмная плашка с кнопкой «играть»; по нажатию — плеер на весь экран. */
@Composable
private fun VideoTile(a: ChatAttachment, onMenu: () -> Unit, onClick: () -> Unit) {
    Box(
        Modifier.width(260.dp).aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp))
            .background(Color(0xFF1B1B1B)).combinedClickable(onClick = onClick, onLongClick = onMenu),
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
