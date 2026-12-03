package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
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
import androidx.compose.ui.unit.Dp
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
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.ConversationsQuery
import ru.anidale.app.graphql.DeleteConversationMutation
import ru.anidale.app.graphql.SetConversationSettingsMutation

data class Peer(val id: Int, val login: String, val avatar: String)

data class ConversationRow(
    val peer: Peer,
    val last: ChatMessage?,
    val unread: Int,
    val muted: Boolean,
    val pinned: Boolean,
    val archived: Boolean,
)

data class ConversationsState(
    /** Все диалоги, вместе с архивом; что показать — решает экран. */
    val rows: List<ConversationRow> = emptyList(),
    val loading: Boolean = true,
    val refreshing: Boolean = false,
    val error: String? = null,
)

class ConversationsViewModel : ViewModel() {
    private val _state = MutableStateFlow(ConversationsState())
    val state: StateFlow<ConversationsState> = _state.asStateFlow()

    init {
        load()
        // Новое сообщение, прочтение, удаление, настройки — список меняется, перечитываем его
        viewModelScope.launch {
            Realtime.events.collect { e ->
                if (e.type in setOf("newMessage", "messagesRead", "messagesDeleted", "conversationDeleted", "messageUpdated", "conversationSettings")) load()
            }
        }
    }

    fun refresh() {
        _state.value = _state.value.copy(refreshing = true)
        load()
    }

    fun load() {
        viewModelScope.launch {
            val r = apollo.query(ConversationsQuery()).execute()
            val data = r.data
            _state.value = if (data != null) {
                ConversationsState(
                    rows = data.getConversations.map { c ->
                        ConversationRow(
                            peer = Peer(c.user.id ?: 0, c.user.login ?: "", c.user.avatar ?: ""),
                            last = c.lastMessage?.messageFields?.toChat(),
                            unread = c.unread,
                            muted = c.muted,
                            pinned = c.pinned,
                            archived = c.archived,
                        )
                    },
                    loading = false,
                )
            } else {
                _state.value.copy(loading = false, refreshing = false, error = r.errorText())
            }
        }
    }

    /** Закрепить, без звука, в архив — у себя; не переданное не меняется. */
    fun settings(peerId: Int, muted: Boolean? = null, archived: Boolean? = null, pinned: Boolean? = null) {
        viewModelScope.launch {
            val r = apollo.mutation(
                SetConversationSettingsMutation(
                    peerId,
                    Optional.presentIfNotNull(muted),
                    Optional.presentIfNotNull(archived),
                    Optional.presentIfNotNull(pinned),
                ),
            ).execute()
            if (r.data?.setConversationSettings == true) load()
            else _state.value = _state.value.copy(error = r.errorText())
        }
    }

    /** Удалить переписку у себя или у обоих сразу. */
    fun delete(peerId: Int, forEveryone: Boolean) {
        viewModelScope.launch {
            val r = apollo.mutation(DeleteConversationMutation(peerId, Optional.present(forEveryone))).execute()
            if (r.data?.deleteConversation == true) {
                _state.value = _state.value.copy(rows = _state.value.rows.filter { it.peer.id != peerId })
            } else {
                _state.value = _state.value.copy(error = r.errorText())
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ConversationsScreen(me: Me, vm: ConversationsViewModel, onOpen: (Peer) -> Unit, onNewChat: () -> Unit, onLogout: () -> Unit) {
    val state by vm.state.collectAsStateWithLifecycle()
    var menu by remember { mutableStateOf(false) }
    var showArchive by remember { mutableStateOf(false) }
    var actionsFor by remember { mutableStateOf<ConversationRow?>(null) }
    // Закреплённые сверху, дальше — по свежести (порядок сервера)
    val visible = state.rows.filter { it.archived == showArchive }.sortedByDescending { it.pinned }
    val archivedCount = state.rows.count { it.archived }

    actionsFor?.let { row ->
        ConversationMenu(
            row,
            onDismiss = { actionsFor = null },
            onPin = { vm.settings(row.peer.id, pinned = !row.pinned) },
            onMute = { vm.settings(row.peer.id, muted = !row.muted) },
            onArchive = { vm.settings(row.peer.id, archived = !row.archived) },
            onDelete = { forEveryone -> vm.delete(row.peer.id, forEveryone) },
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = {
                    if (showArchive) IconButton(onClick = { showArchive = false }) { BackArrow() }
                },
                title = { Text(if (showArchive) "Архив" else "Сообщения", fontWeight = FontWeight.Bold) },
                actions = {
                    Box {
                        TextButton(onClick = { menu = true }) { Text(me.login) }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text("Выйти") }, onClick = { menu = false; onLogout() })
                        }
                    }
                },
            )
        },
        floatingActionButton = {
            if (!showArchive) {
                ExtendedFloatingActionButton(
                    onClick = onNewChat,
                    text = { Text("Написать") },
                    icon = { SiteIcon("plus", 20.dp, tint = androidx.compose.ui.graphics.Color.White) },
                    containerColor = MaterialTheme.colorScheme.primary,
                    contentColor = MaterialTheme.colorScheme.onPrimary,
                )
            }
        },
    ) { padding ->
        PullToRefreshBox(
            isRefreshing = state.refreshing,
            onRefresh = vm::refresh,
            modifier = Modifier.fillMaxSize().padding(padding),
        ) {
            if (state.loading) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            } else {
                LazyColumn(Modifier.fillMaxSize()) {
                    if (!showArchive) item(key = "online") { FriendsOnline(me.id, onOpen) }
                    if (!showArchive && archivedCount > 0) {
                        item(key = "archive") {
                            Row(
                                Modifier.fillMaxWidth().clickable { showArchive = true }.padding(horizontal = 16.dp, vertical = 14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Box(
                                    Modifier.size(52.dp).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceVariant),
                                    contentAlignment = Alignment.Center,
                                ) { SiteIcon("archive", 26.dp) }
                                Text("Архив", fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                                Text(archivedCount.toString(), color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Divider()
                        }
                    }
                    if (visible.isEmpty()) {
                        item(key = "empty") {
                            Box(Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) {
                                Text(
                                    state.error ?: if (showArchive) "В архиве пусто" else "Диалогов пока нет — нажмите «Написать»",
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                    items(visible, key = { it.peer.id }) { row ->
                        ConversationItem(row, me.id, onLongClick = { actionsFor = row }) { onOpen(row.peer) }
                        Divider()
                    }
                }
            }
        }
    }
}

@Composable
private fun Divider() =
    HorizontalDivider(Modifier.padding(start = 80.dp), color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f))

/** Меню диалога (долгое нажатие в списке): закрепить, без звука, архив, удаление с подтверждением. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConversationMenu(
    row: ConversationRow,
    onDismiss: () -> Unit,
    onPin: () -> Unit,
    onMute: () -> Unit,
    onArchive: () -> Unit,
    onDelete: (forEveryone: Boolean) -> Unit,
) {
    var confirm by remember { mutableStateOf<Boolean?>(null) }
    confirm?.let { forEveryone ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(if (forEveryone) "Удалить у обоих?" else "Удалить переписку?") },
            text = {
                Text(
                    if (forEveryone) "Переписка и файлы с ${row.peer.login} сотрутся у вас и у собеседника. Вернуть нельзя."
                    else "Переписка с ${row.peer.login} пропадёт у вас. У собеседника она останется.",
                )
            },
            confirmButton = {
                TextButton(onClick = { onDelete(forEveryone); confirm = null; onDismiss() }) {
                    Text("Удалить", color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { confirm = null }) { Text("Отмена") } },
        )
    }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Text(row.peer.login, fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
        MenuAction(if (row.pinned) "Открепить" else "Закрепить") { onPin(); onDismiss() }
        MenuAction(if (row.muted) "Включить звук" else "Без звука") { onMute(); onDismiss() }
        MenuAction(if (row.archived) "Вернуть из архива" else "В архив") { onArchive(); onDismiss() }
        MenuAction("Удалить у себя", danger = true) { confirm = false }
        MenuAction("Удалить у обоих", danger = true) { confirm = true }
        Spacer(Modifier.navigationBarsPadding().height(12.dp))
    }
}

/** Пункт меню снизу. */
@Composable
fun MenuAction(title: String, danger: Boolean = false, action: () -> Unit) = Text(
    title,
    fontSize = 16.sp,
    color = if (danger) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
    modifier = Modifier.fillMaxWidth().clickable(onClick = action).padding(horizontal = 24.dp, vertical = 14.dp),
)

@Composable
private fun ConversationItem(row: ConversationRow, myId: Int, onLongClick: () -> Unit, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().combinedClickable(onClick = onClick, onLongClick = onLongClick)
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Avatar(row.peer.avatar, 52.dp)
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (row.pinned) SiteIcon("pin", 14.dp, modifier = Modifier.padding(end = 4.dp))
                Text(
                    row.peer.login,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (row.muted) Text("🔕 ", fontSize = 12.sp)
                row.last?.let {
                    Text(shortTime(it.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                val last = row.last
                val prefix = if (last != null && last.senderId == myId) "Вы: " else ""
                Text(
                    prefix + (last?.label() ?: ""),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.weight(1f),
                )
                if (row.unread > 0) {
                    Box(
                        Modifier.padding(start = 8.dp).widthIn(min = 22.dp).clip(CircleShape)
                            .background(if (row.muted) Color.Gray else MaterialTheme.colorScheme.primary)
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(row.unread.toString(), color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.Bold)
                    }
                }
            }
        }
    }
}

/** Круглый аватар; пока грузится или его нет — мягкий круг. */
@Composable
fun Avatar(avatar: String, size: Dp) {
    val url = avatarUrl(avatar)
    Box(Modifier.size(size).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceVariant)) {
        if (url != null) {
            AsyncImage(model = url, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
        }
    }
}


/** Друзья в сети — кружками над диалогами; нажатие открывает чат. */
@Composable
private fun FriendsOnline(myId: Int, onOpen: (Peer) -> Unit) {
    var friends by remember { mutableStateOf<List<Peer>>(emptyList()) }
    androidx.compose.runtime.LaunchedEffect(myId) {
        friends = apollo.query(ru.anidale.app.graphql.FriendsOnlineQuery(myId, Optional.present(30))).execute()
            .data?.getFriendsOnline?.map { Peer(it.id, it.login, it.avatar) }.orEmpty()
    }
    if (friends.isEmpty()) return
    Column(Modifier.fillMaxWidth().padding(top = 6.dp)) {
        Text("В сети", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp))
        androidx.compose.foundation.lazy.LazyRow(contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp, vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            items(friends, key = { it.id }) { p ->
                Column(Modifier.requiredWidth(64.dp).clickable { onOpen(p) }, horizontalAlignment = Alignment.CenterHorizontally) {
                    Box {
                        Avatar(p.avatar, 52.dp)
                        Box(
                            Modifier.align(Alignment.BottomEnd).size(14.dp).clip(CircleShape)
                                .background(MaterialTheme.colorScheme.surface).padding(2.dp).clip(CircleShape).background(androidx.compose.ui.graphics.Color(0xFF3BB273)),
                        )
                    }
                    Text(p.login, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
        Divider()
    }
}
