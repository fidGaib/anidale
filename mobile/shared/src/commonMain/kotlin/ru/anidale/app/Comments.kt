package ru.anidale.app

import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.AddCommentMutation
import ru.anidale.app.graphql.CommentRepliesQuery
import ru.anidale.app.graphql.CommentsQuery
import ru.anidale.app.graphql.RemoveCommentMutation

private const val COMMENTS_PAGE = 20

/** Ветка: корневой комментарий и загруженные ответы. */
data class CommentThread(val root: CommentModel, val replies: List<CommentModel>)

data class CommentsState(
    val threads: List<CommentThread> = emptyList(),
    val loading: Boolean = true,
    val loadingMore: Boolean = false,
    val end: Boolean = false,
    val sending: Boolean = false,
    val error: String? = null,
    /** Сколько всего комментариев (для счётчика у поста). */
    val total: Int = 0,
)

class CommentsViewModel(private val postId: Int, initialTotal: Int) : ViewModel() {
    private val _state = MutableStateFlow(CommentsState(total = initialTotal))
    val state: StateFlow<CommentsState> = _state.asStateFlow()
    private var page = 1

    init {
        load(reset = true)
    }

    private fun load(reset: Boolean) {
        val next = if (reset) 1 else page + 1
        viewModelScope.launch {
            val r = apollo.query(CommentsQuery(postId, COMMENTS_PAGE, next)).execute()
            val list = r.data?.getComments?.map { c ->
                CommentThread(c.commentFields.toModel(), c.replies.orEmpty().map { it.commentFields.toModel() })
            }
            _state.update { s ->
                if (list == null) s.copy(loading = false, loadingMore = false, error = r.errorText())
                else {
                    page = next
                    s.copy(
                        threads = (if (reset) emptyList() else s.threads) + list,
                        loading = false,
                        loadingMore = false,
                        end = list.size < COMMENTS_PAGE,
                    )
                }
            }
        }
    }

    fun loadMore() {
        val s = _state.value
        if (s.loading || s.loadingMore || s.end) return
        _state.update { it.copy(loadingMore = true) }
        load(reset = false)
    }

    /** Остальные ответы ветки. */
    fun loadReplies(rootId: Int) {
        viewModelScope.launch {
            val list = apollo.query(CommentRepliesQuery(rootId, 100, 1)).execute().data?.getCommentReplies
                ?.map { it.commentFields.toModel() } ?: return@launch
            _state.update { s -> s.copy(threads = s.threads.map { if (it.root.id == rootId) it.copy(replies = list) else it }) }
        }
    }

    fun send(text: String, replyTo: CommentModel?, onSent: () -> Unit) {
        val clean = text.trim()
        if (clean.isEmpty() || _state.value.sending) return
        _state.update { it.copy(sending = true, error = null) }
        viewModelScope.launch {
            val r = apollo.mutation(AddCommentMutation(postId, clean, Optional.presentIfNotNull(replyTo?.id))).execute()
            val c = r.data?.addComment?.commentFields?.toModel()
            _state.update { s ->
                when {
                    c == null -> s.copy(sending = false, error = r.errorText() ?: "Не отправилось")
                    // Ответ встаёт в свою ветку, новый корневой — наверх
                    c.rootId != null -> s.copy(
                        sending = false,
                        total = s.total + 1,
                        threads = s.threads.map {
                            if (it.root.id == c.rootId) it.copy(root = it.root.copy(repliesCount = it.root.repliesCount + 1), replies = it.replies + c) else it
                        },
                    )
                    else -> s.copy(sending = false, total = s.total + 1, threads = listOf(CommentThread(c, emptyList())) + s.threads)
                }
            }
            if (c != null) onSent()
        }
    }

    /** Править свой комментарий. */
    fun edit(c: CommentModel, text: String) {
        viewModelScope.launch {
            val r = apollo.mutation(ru.anidale.app.graphql.EditCommentMutation(c.id, text.trim())).execute()
            val e = r.data?.editComment?.commentFields?.toModel()
            if (e == null) {
                _state.update { it.copy(error = r.errorText() ?: "Не сохранилось") }
                return@launch
            }
            _state.update { s ->
                s.copy(threads = s.threads.map { t ->
                    if (t.root.id == e.id) t.copy(root = e.copy(repliesCount = t.root.repliesCount))
                    else t.copy(replies = t.replies.map { if (it.id == e.id) e else it })
                })
            }
        }
    }

    fun remove(c: CommentModel) {
        viewModelScope.launch {
            val r = apollo.mutation(RemoveCommentMutation(c.id)).execute()
            if (r.data?.removeComment != true) {
                _state.update { it.copy(error = r.errorText() ?: "Не удалось удалить") }
                return@launch
            }
            _state.update { s ->
                s.copy(
                    total = (s.total - 1).coerceAtLeast(0),
                    threads = s.threads.mapNotNull { t ->
                        when {
                            // Корневой с ответами остаётся «Комментарий удалён», без ответов — пропадает
                            t.root.id == c.id -> if (t.replies.isEmpty()) null else t.copy(root = t.root.copy(deleted = true, text = ""))
                            else -> t.copy(replies = t.replies.filter { it.id != c.id })
                        }
                    },
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CommentsScreen(me: Me, postId: Int, initialCount: Int, onBack: () -> Unit, onCount: (Int) -> Unit) {
    val vm: CommentsViewModel = viewModel(key = "comments-$postId") { CommentsViewModel(postId, initialCount) }
    val state by vm.state.collectAsStateWithLifecycle()
    var draft by remember { mutableStateOf("") }
    var replyTo by remember { mutableStateOf<CommentModel?>(null) }
    var menuFor by remember { mutableStateOf<CommentModel?>(null) }
    var removeFor by remember { mutableStateOf<CommentModel?>(null) }
    var editFor by remember { mutableStateOf<CommentModel?>(null) }
    editFor?.let { c ->
        var text by remember(c.id) { mutableStateOf(c.text) }
        AlertDialog(
            onDismissRequest = { editFor = null },
            title = { Text("Изменить комментарий") },
            text = { OutlinedTextField(value = text, onValueChange = { text = it }, minLines = 2, maxLines = 8) },
            confirmButton = { TextButton(onClick = { vm.edit(c, text); editFor = null }, enabled = text.isNotBlank()) { Text("Сохранить") } },
            dismissButton = { TextButton(onClick = { editFor = null }) { Text("Отмена") } },
        )
    }
    androidx.compose.runtime.LaunchedEffect(state.total) { onCount(state.total) }

    menuFor?.let { c ->
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            MenuAction("Ответить") { replyTo = c; menuFor = null }
            if (c.author?.id == me.id) {
                MenuAction("Изменить") { editFor = c; menuFor = null }
                MenuAction("Удалить", danger = true) { removeFor = c; menuFor = null }
            }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    removeFor?.let { c ->
        AlertDialog(
            onDismissRequest = { removeFor = null },
            title = { Text("Удалить комментарий?") },
            confirmButton = { TextButton(onClick = { vm.remove(c); removeFor = null }) { Text("Удалить", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removeFor = null }) { Text("Отмена") } },
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { BackArrow() } },
                title = { Text(if (state.total > 0) "Комментарии · ${state.total}" else "Комментарии", fontWeight = FontWeight.Bold) },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding()) {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                when {
                    state.loading -> CircularProgressIndicator(Modifier.align(Alignment.Center))
                    state.threads.isEmpty() -> Text(
                        "Комментариев пока нет — будьте первым",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.align(Alignment.Center).padding(24.dp),
                    )
                    else -> LazyColumn(contentPadding = PaddingValues(vertical = 8.dp)) {
                        items(state.threads, key = { it.root.id }) { t ->
                            CommentRow(t.root, indent = false) { menuFor = it }
                            t.replies.forEach { r -> CommentRow(r, indent = true) { menuFor = it } }
                            val hidden = t.root.repliesCount - t.replies.size
                            if (hidden > 0) {
                                Text(
                                    "Показать ещё ответы: $hidden",
                                    color = MaterialTheme.colorScheme.primary,
                                    fontSize = 13.sp,
                                    modifier = Modifier.padding(start = 68.dp, top = 2.dp, bottom = 6.dp).clickable { vm.loadReplies(t.root.id) },
                                )
                            }
                        }
                        if (!state.end) {
                            item {
                                androidx.compose.runtime.LaunchedEffect(state.threads.size) { vm.loadMore() }
                                if (state.loadingMore) Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
                                    CircularProgressIndicator(Modifier.size(24.dp))
                                }
                            }
                        }
                    }
                }
            }
            state.error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 16.dp)) }
            MentionSuggestions(draft, { draft = it })
            replyTo?.let { r ->
                Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp, top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text("Ответ ${r.author?.login.orEmpty()}", fontSize = 13.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.weight(1f))
                    IconButton(onClick = { replyTo = null }) { LineIcon(LineIcons.Close, 20.dp) }
                }
            }
            Row(
                Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 8.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedTextField(
                    value = draft,
                    onValueChange = { draft = it },
                    placeholder = { Text("Комментарий") },
                    shape = RoundedCornerShape(24.dp),
                    maxLines = 5,
                    modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                )
                IconButton(onClick = { vm.send(draft, replyTo) { draft = ""; replyTo = null } }, enabled = draft.isNotBlank() && !state.sending) {
                    if (state.sending) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    else Text("➤", fontSize = 22.sp, color = if (draft.isNotBlank()) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}

@Composable
private fun CommentRow(c: CommentModel, indent: Boolean, onMenu: (CommentModel) -> Unit) {
    Row(
        Modifier.fillMaxWidth().combinedClickable(enabled = !c.deleted, onClick = {}, onLongClick = { onMenu(c) })
            .padding(start = if (indent) 56.dp else 12.dp, end = 12.dp, top = 6.dp, bottom = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Avatar(c.author?.avatar.orEmpty(), if (indent) 30.dp else 38.dp)
        Column(Modifier.weight(1f)) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(c.author?.login ?: "Удалённый пользователь", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                c.replyTo?.let { Text("→ ${it.login}", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            }
            if (c.deleted) Text("Комментарий удалён", fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            else Text(c.text, fontSize = 14.sp)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(shortTime(c.date) + if (c.edited) " · изменено" else "", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (!c.deleted) Text("Ответить", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.clickable { onMenu(c) })
            }
        }
    }
}
