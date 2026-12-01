package ru.anidale.app

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.DeleteMessageMutation
import ru.anidale.app.graphql.EditMessageMutation
import ru.anidale.app.graphql.ForwardMessageMutation
import ru.anidale.app.graphql.MarkReadMutation
import ru.anidale.app.graphql.MessagesQuery
import ru.anidale.app.graphql.PeerReadQuery
import ru.anidale.app.graphql.PinMessageMutation
import ru.anidale.app.graphql.PinnedMessagesQuery
import ru.anidale.app.graphql.PresenceQuery
import ru.anidale.app.graphql.ReactMessageMutation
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
    /** Собеседник набирает сообщение. */
    val typing: Boolean = false,
    /** Закреплённые сообщения, новые последними (видны обоим). */
    val pinned: List<ChatMessage> = emptyList(),
    val sending: Boolean = false,
    val error: String? = null,
)

class ChatViewModel(private val myId: Int, private val peerId: Int) : ViewModel() {
    private val _state = MutableStateFlow(ChatState())
    val state: StateFlow<ChatState> = _state.asStateFlow()

    private var typingReset: Job? = null
    private var lastTypingSent = 0L

    init {
        // Живое «в сети» собеседника, пока открыт чат
        Realtime.watch(peerId)
        viewModelScope.launch {
            val r = apollo.query(MessagesQuery(peerId, Optional.Absent, PAGE)).execute()
            val list = r.data?.getMessages?.map { it.messageFields.toChat() }
            _state.update {
                if (list != null) it.copy(messages = list, loading = false, hasMore = list.size == PAGE)
                else it.copy(loading = false, error = r.errorText())
            }
            markRead()
        }
        loadPinned()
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
                        if (m.senderId == peerId) {
                            markRead()
                            _state.update { it.copy(typing = false) }
                        }
                    }
                    "typing" -> if (e.data.intField("from") == peerId) {
                        _state.update { it.copy(typing = true) }
                        // Сайт шлёт «печатает» раз в несколько секунд, пока человек набирает
                        typingReset?.cancel()
                        typingReset = viewModelScope.launch {
                            delay(5000)
                            _state.update { it.copy(typing = false) }
                        }
                    }
                    "messageUpdated" -> parseWsMessage(e.data)?.takeIf { it.inDialog() }?.let(::replace)
                    "messagesDeleted" -> {
                        val ids = e.data.intList("ids").toSet()
                        if (ids.isNotEmpty()) _state.update { s -> s.copy(messages = s.messages.filter { it.id !in ids }) }
                    }
                    "messageReactions" -> {
                        val id = e.data.intField("id")
                        val reactions = parseWsReactions(e.data)
                        if (id != null && reactions != null) {
                            _state.update { s -> s.copy(messages = s.messages.map { if (it.id == id) it.copy(reactions = reactions) else it }) }
                        }
                    }
                    "messagePinned" -> {
                        val a = e.data.intField("userA")
                        val b = e.data.intField("userB")
                        if ((a == myId && b == peerId) || (a == peerId && b == myId)) loadPinned()
                    }
                    "messagesRead" -> if (e.data.intField("reader") == peerId) {
                        val upTo = e.data.intField("upTo") ?: 0
                        _state.update { it.copy(peerRead = maxOf(it.peerRead, upTo)) }
                    }
                    "presence" -> if (e.data.intField("userId") == peerId) {
                        val online = e.data.boolField("online") == true
                        val seen = e.data.millisField("lastSeenAt")
                        val text = when {
                            online -> "в сети"
                            seen != null -> "был(а) ${shortTime(seen)}"
                            else -> "был(а) недавно"
                        }
                        _state.update { it.copy(presence = text) }
                    }
                }
            }
        }
    }

    override fun onCleared() {
        Realtime.watch(null)
    }

    /** Набираем текст: сообщаем собеседнику не чаще раза в 3 секунды. */
    fun onTyping() {
        val now = kotlin.time.Clock.System.now().toEpochMilliseconds()
        if (now - lastTypingSent < 3000) return
        lastTypingSent = now
        Realtime.typing(peerId)
    }

    private fun ChatMessage.inDialog() =
        (senderId == peerId && recipientId == myId) || (senderId == myId && recipientId == peerId)

    /** Добавить новое сообщение, если его ещё нет (своё приходит и ответом, и по сокету). */
    private fun add(m: ChatMessage) = _state.update { s ->
        if (s.messages.any { it.id == m.id }) s else s.copy(messages = listOf(m) + s.messages)
    }

    private fun replace(m: ChatMessage) = _state.update { s ->
        s.copy(messages = s.messages.map { if (it.id == m.id) m else it })
    }

    private fun fail(text: String?) = _state.update { it.copy(error = text) }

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

    /** Текст и/или фото и видео (до 10), можно ответом на сообщение. Файлы уходят потоком в одном запросе. */
    fun send(text: String, files: List<PickedMedia>, replyTo: Int?, onSent: () -> Unit) {
        val clean = text.trim()
        if ((clean.isEmpty() && files.isEmpty()) || _state.value.sending) return
        _state.update { it.copy(sending = true, error = null) }
        viewModelScope.launch {
            val r = apollo.mutation(
                SendMessageMutation(
                    to = peerId,
                    text = if (clean.isEmpty()) Optional.Absent else Optional.present(clean),
                    files = if (files.isEmpty()) Optional.Absent else Optional.present(files.map { it.upload }),
                    replyTo = Optional.presentIfNotNull(replyTo),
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

    /** Правка своего сообщения: меняется только текст, вложения остаются. */
    fun edit(id: Int, text: String, onDone: () -> Unit) {
        val clean = text.trim()
        if (clean.isEmpty() || _state.value.sending) return
        _state.update { it.copy(sending = true, error = null) }
        viewModelScope.launch {
            val r = apollo.mutation(EditMessageMutation(id, clean)).execute()
            val m = r.data?.editMessage?.messageFields?.toChat()
            if (m != null) {
                replace(m)
                onDone()
            }
            _state.update { it.copy(sending = false, error = if (m == null) r.errorText() ?: "Не сохранилось" else null) }
        }
    }

    /** Удалить у себя или (только своё) у обоих. */
    fun delete(id: Int, forEveryone: Boolean) {
        viewModelScope.launch {
            val r = apollo.mutation(DeleteMessageMutation(id, Optional.present(forEveryone))).execute()
            if (r.data?.deleteMessage == true) _state.update { s -> s.copy(messages = s.messages.filter { it.id != id }) }
            else fail(r.errorText() ?: "Не удалилось")
        }
    }

    private fun loadPinned() {
        viewModelScope.launch {
            val list = apollo.query(PinnedMessagesQuery(peerId)).execute().data?.getPinnedMessages
            if (list != null) _state.update { it.copy(pinned = list.map { m -> m.messageFields.toChat() }) }
        }
    }

    /** Закрепить или открепить (в диалоге до 10 закреплённых, видно обоим). */
    fun pin(id: Int, pinned: Boolean) {
        viewModelScope.launch {
            val r = apollo.mutation(PinMessageMutation(id, pinned)).execute()
            if (r.data?.pinMessage == true) loadPinned() else fail(r.errorText() ?: "Не получилось")
        }
    }

    /** Переслать сообщение до 10 людям; onDone(true) — получилось. */
    /** Удалить несколько сообщений разом. */
    fun deleteMany(ids: List<Int>, forEveryone: Boolean, onDone: () -> Unit) {
        viewModelScope.launch {
            val r = apollo.mutation(ru.anidale.app.graphql.DeleteMessagesMutation(ids, Optional.present(forEveryone))).execute()
            if (r.data?.deleteMessages == true) {
                val gone = ids.toSet()
                _state.update { s -> s.copy(messages = s.messages.filter { it.id !in gone }) }
                onDone()
            } else {
                fail(r.errorText() ?: "Не удалилось")
            }
        }
    }

    /** Переслать несколько сообщений нескольким людям. */
    fun forwardMany(ids: List<Int>, to: List<Int>, onDone: (Boolean) -> Unit) {
        viewModelScope.launch {
            val r = apollo.mutation(ru.anidale.app.graphql.ForwardMessagesMutation(ids.sorted(), to)).execute()
            val ok = r.data?.forwardMessages != null
            if (!ok) fail(r.errorText() ?: "Не переслалось")
            onDone(ok)
        }
    }

    /** Поиск по переписке с этим человеком, новые сверху. */
    suspend fun search(query: String): List<ChatMessage> =
        apollo.query(ru.anidale.app.graphql.SearchMessagesQuery(peerId, query, Optional.Absent, 50)).execute()
            .data?.searchMessages?.map { it.messageFields.toChat() }.orEmpty()

    fun forward(id: Int, to: List<Int>, onDone: (Boolean) -> Unit) {
        viewModelScope.launch {
            val r = apollo.mutation(ForwardMessageMutation(id, to)).execute()
            val ok = r.data?.forwardMessage != null
            if (!ok) fail(r.errorText() ?: "Не переслалось")
            onDone(ok)
        }
    }

    /**
     * Догрузить историю, пока не найдётся сообщение id (для перехода к закреплённому или к оригиналу ответа).
     * Возвращает его место в списке или null, если так и не нашлось.
     */
    suspend fun ensureLoaded(id: Int): Int? {
        repeat(25) {
            val index = _state.value.messages.indexOfFirst { it.id == id }
            if (index >= 0) return index
            val s = _state.value
            if (!s.hasMore || s.messages.isEmpty() || s.messages.last().id < id) return null
            val r = apollo.query(MessagesQuery(peerId, Optional.present(s.messages.last().id), PAGE)).execute()
            val older = r.data?.getMessages?.map { it.messageFields.toChat() } ?: return null
            _state.update { st ->
                val known = st.messages.map { it.id }.toSet()
                st.copy(messages = st.messages + older.filter { it.id !in known }, hasMore = older.size == PAGE)
            }
        }
        return null
    }

    /** Реакция; та же ещё раз — снимает её. */
    fun react(id: Int, emoji: String) {
        viewModelScope.launch {
            val r = apollo.mutation(ReactMessageMutation(id, Optional.present(emoji))).execute()
            r.data?.reactMessage?.messageFields?.toChat()?.let(::replace) ?: fail(r.errorText())
        }
    }
}
