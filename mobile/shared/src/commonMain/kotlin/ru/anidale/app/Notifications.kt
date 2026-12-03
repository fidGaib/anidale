package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import ru.anidale.app.graphql.MarkNotificationsReadMutation
import ru.anidale.app.graphql.NotificationsQuery
import ru.anidale.app.graphql.UnreadNotificationsQuery
import ru.anidale.app.graphql.fragment.NotificationFields

/**
 * Показать системное уведомление (в шторке). На Android — канал «Уведомления AniDale»;
 * без разрешения POST_NOTIFICATIONS молча ничего не делает.
 */
/** data — куда вести по нажатию (как у push с сервера). */
expect fun showSystemNotification(id: Int, title: String, text: String, data: Map<String, String> = emptyMap())

/** Приложение на экране (тогда в шторку не шлём — и так видно). */
expect fun appInForeground(): Boolean

/** Попросить разрешение на уведомления (Android 13+), один раз. */
@Composable
expect fun RequestNotificationPermission()

data class AppNotification(
    val id: Int,
    val type: String,
    val text: String,
    val date: Long,
    val read: Boolean,
    val postId: Int?,
    val communityId: Int?,
    val releaseId: Int?,
    val episodeId: Int?,
    val actorId: Int,
    val actorLogin: String,
    val actorAvatar: String,
)

fun NotificationFields.toModel() = AppNotification(
    id, type, text, date, read, postId, communityId, releaseId, episodeId,
    actor.ownerFields.id ?: 0, actor.ownerFields.login.orEmpty(), actor.ownerFields.avatar.orEmpty(),
)

/** Уведомление из сокета: даты там строкой ISO. */
fun parseWsNotification(data: JsonElement): AppNotification? = runCatching {
    val n = data.jsonObject["notification"] ?: return null
    val o = n.jsonObject
    val actor = o["actor"] as? JsonObject
    fun str(e: JsonElement?, name: String) = ((e as? JsonObject)?.get(name) as? JsonPrimitive)?.content.orEmpty()
    AppNotification(
        id = n.intField("id") ?: return null,
        type = str(o, "type"),
        text = str(o, "text"),
        date = n.millisField("date") ?: 0,
        read = n.boolField("read") ?: false,
        postId = n.intField("postId"),
        communityId = n.intField("communityId"),
        releaseId = n.intField("releaseId"),
        episodeId = n.intField("episodeId"),
        actorId = actor?.let { JsonObject(it).intField("id") } ?: 0,
        actorLogin = str(actor, "login"),
        actorAvatar = str(actor, "avatar"),
    )
}.getOrNull()

/** Данные для перехода по нажатию — те же ключи, что в push сервера. */
fun notificationData(n: AppNotification): Map<String, String> = buildMap {
    put("kind", "notification")
    put("type", n.type)
    put("id", n.id.toString())
    put("actorId", n.actorId.toString())
    n.postId?.let { put("postId", it.toString()) }
    n.communityId?.let { put("communityId", it.toString()) }
    n.releaseId?.let { put("releaseId", it.toString()) }
    n.episodeId?.let { put("episodeId", it.toString()) }
}

/** Уведомление из данных нажатого push (поля, которых нет, — пустые). */
fun notificationFromData(d: Map<String, String>) = AppNotification(
    id = d["id"]?.toIntOrNull() ?: 0,
    type = d["type"].orEmpty(),
    text = "",
    date = 0,
    read = true,
    postId = d["postId"]?.toIntOrNull(),
    communityId = d["communityId"]?.toIntOrNull(),
    releaseId = d["releaseId"]?.toIntOrNull(),
    episodeId = d["episodeId"]?.toIntOrNull(),
    actorId = d["actorId"]?.toIntOrNull() ?: 0,
    actorLogin = "",
    actorAvatar = "",
)

/** Текст без имени автора — как на сайте (имя показывается отдельно). */
fun notificationText(n: AppNotification): String {
    val name = if (n.text.isNotBlank()) "«${n.text}»" else "сообщество"
    return when (n.type) {
        "episode" -> if (n.text.isNotBlank()) "Вышла новая серия: ${n.text}" else "Вышла новая серия"
        "reply" -> if (n.text.isNotBlank()) "ответил(а) на ваш комментарий: «${n.text}»" else "ответил(а) на ваш комментарий"
        "mention" -> if (n.text.isNotBlank()) "упомянул(а) вас: «${n.text}»" else "упомянул(а) вас"
        "comment" -> if (n.text.isNotBlank()) "прокомментировал(а) ваш пост: «${n.text}»" else "прокомментировал(а) ваш пост"
        "community_request" -> "хочет вступить в $name"
        "community_suggest" -> "предложил(а) запись в $name"
        "community_invite" -> "приглашает вас в сообщество $name"
        "community_accept" -> if (n.postId != null) "опубликовал(а) вашу запись в $name" else "принял(а) вашу заявку в $name"
        "repost" -> "поделился(ась) вашим постом"
        "track" -> if (n.text.isNotBlank()) "добавил(а) к себе ваш трек «${n.text}»" else "добавил(а) к себе ваш трек"
        else -> "оценил(а) ваш пост"
    }
}

private val Icons = mapOf(
    "like" to "like", "comment" to "chat", "reply" to "reply", "track" to "music", "repost" to "forward",
    "community_request" to "groups", "community_accept" to "check", "community_suggest" to "edit",
    "community_invite" to "groups", "episode" to "video", "mention" to "comm",
)

data class NotificationsState(
    val items: List<AppNotification> = emptyList(),
    val unread: Int = 0,
    val loading: Boolean = true,
    val loadingMore: Boolean = false,
    val end: Boolean = false,
    val error: String? = null,
)

private const val NOTIFY_PAGE = 30

/** Уведомления на всё время входа: счётчик на колокольчике и живые новые через сокет. */
class NotificationsViewModel : ViewModel() {
    private val _state = MutableStateFlow(NotificationsState())
    val state: StateFlow<NotificationsState> = _state.asStateFlow()

    init {
        refresh()
        viewModelScope.launch {
            Realtime.events.collect { e ->
                when (e.type) {
                    "notification" -> parseWsNotification(e.data)?.let { n ->
                        _state.update { s -> s.copy(items = listOf(n) + s.items.filter { it.id != n.id }, unread = s.unread + 1) }
                        if (!appInForeground()) {
                            val title = if (n.type == "episode") "AniDale" else n.actorLogin
                            showSystemNotification(n.id, title, notificationText(n).replaceFirstChar { it.uppercase() }, notificationData(n))
                        }
                    }
                    "notificationsRead" -> _state.update { s -> s.copy(unread = 0, items = s.items.map { it.copy(read = true) }) }
                }
            }
        }
    }

    fun refresh() {
        viewModelScope.launch {
            val r = apollo.query(NotificationsQuery(NOTIFY_PAGE, Optional.Absent)).execute()
            val unread = apollo.query(UnreadNotificationsQuery()).execute().data?.unreadNotificationsCount
            val list = r.data?.getNotifications?.map { it.notificationFields.toModel() }
            _state.update {
                if (list == null) it.copy(loading = false, error = r.errorText())
                else it.copy(items = list, loading = false, end = list.size < NOTIFY_PAGE, unread = unread ?: it.unread, error = null)
            }
        }
    }

    fun loadMore() {
        val s = _state.value
        if (s.loading || s.loadingMore || s.end) return
        val before = s.items.lastOrNull()?.id ?: return
        _state.update { it.copy(loadingMore = true) }
        viewModelScope.launch {
            val list = apollo.query(NotificationsQuery(NOTIFY_PAGE, Optional.present(before))).execute().data?.getNotifications?.map { it.notificationFields.toModel() }
            _state.update { st ->
                if (list == null) st.copy(loadingMore = false, end = true)
                else st.copy(items = st.items + list.filter { n -> st.items.none { it.id == n.id } }, loadingMore = false, end = list.size < NOTIFY_PAGE)
            }
        }
    }

    /** Открыли список — всё прочитано (как на сайте). */
    fun markRead() {
        if (_state.value.unread == 0 && _state.value.items.none { !it.read }) return
        _state.update { it.copy(unread = 0) }
        viewModelScope.launch { apollo.mutation(MarkNotificationsReadMutation()).execute() }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NotificationsScreen(vm: NotificationsViewModel, onBack: () -> Unit, onOpen: (AppNotification) -> Unit, onProfile: (Int) -> Unit, onSettings: () -> Unit) {
    val s by vm.state.collectAsStateWithLifecycle()
    // Непрочитанные подсвечены, пока экран открыт; на сервере отмечаем сразу
    val unreadIds = remember { s.items.filter { !it.read }.map { it.id }.toSet() }
    LaunchedEffect(Unit) { vm.markRead() }
    val list = rememberLazyListState()
    val nearEnd by remember { derivedStateOf { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 4 } }
    LaunchedEffect(nearEnd, s.items.size) { if (nearEnd && s.items.isNotEmpty()) vm.loadMore() }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { BackArrow() } },
                title = { Text("Уведомления", fontWeight = FontWeight.Bold) },
                actions = { TextButton(onClick = onSettings) { Text("Настроить") } },
            )
        },
    ) { padding ->
        when {
            s.loading -> Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            s.items.isEmpty() -> Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) {
                Text(s.error ?: "Уведомлений пока нет", color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            else -> LazyColumn(Modifier.fillMaxSize().padding(padding).padding(horizontal = 8.dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceContainerLowest), state = list) {
                items(s.items, key = { it.id }) { n ->
                    val fresh = n.id in unreadIds || !n.read
                    Row(
                        Modifier.fillMaxWidth()
                            .background(if (fresh) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.4f) else Color.Transparent)
                            .clickable { onOpen(n) }
                            .padding(horizontal = 16.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(Modifier.clickable { onProfile(n.actorId) }) {
                            Avatar(n.actorAvatar, 44.dp)
                            SiteIcon(
                                Icons[n.type] ?: "notification",
                                16.dp,
                                modifier = Modifier.align(Alignment.BottomEnd).background(MaterialTheme.colorScheme.surfaceContainerLowest, androidx.compose.foundation.shape.CircleShape).padding(2.dp),
                            )
                        }
                        Column(Modifier.weight(1f).padding(start = 12.dp)) {
                            Text(
                                buildAnnotatedString {
                                    if (n.type != "episode") {
                                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(n.actorLogin) }
                                        append(" ")
                                    }
                                    append(notificationText(n))
                                },
                                fontSize = 14.sp,
                                maxLines = 3,
                            )
                            Text(dayTime(n.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
                if (s.loadingMore) item { Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(24.dp)) } }
            }
        }
    }
}

// ---------- Настройка видов уведомлений ----------

/** Подписи видов и группы — как в настройках сайта. */
private val Kinds = listOf(
    Triple("like", "Отметки «Нравится»", "Записи"),
    Triple("comment", "Комментарии", "Записи"),
    Triple("reply", "Ответы", "Записи"),
    Triple("mention", "Упоминания", "Записи"),
    Triple("repost", "Репосты", "Записи"),
    Triple("episode", "Новые серии", "Аниме"),
    Triple("track", "Ваши треки", "Музыка"),
    Triple("community_request", "Заявки на вступление", "Сообщества"),
    Triple("community_suggest", "Предложенные записи", "Сообщества"),
    Triple("community_accept", "Ответы сообществ", "Сообщества"),
    Triple("community_invite", "Приглашения", "Сообщества"),
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NotificationSettingsScreen(onBack: () -> Unit) {
    var settings by remember { mutableStateOf<Map<String, Boolean>?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        settings = apollo.query(ru.anidale.app.graphql.NotificationSettingsQuery()).execute().data?.notificationSettings
            ?.associate { it.type to it.enabled } ?: emptyMap()
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { BackArrow() } },
                title = { Text("Уведомления", fontWeight = FontWeight.Bold) },
            )
        },
    ) { padding ->
        val map = settings
        if (map == null) {
            Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            return@Scaffold
        }
        val known = Kinds.map { it.first }.toSet()
        val rows = Kinds + map.keys.filter { it !in known }.map { Triple(it, it, "Другое") }
        LazyColumn(Modifier.fillMaxSize().padding(padding)) {
            rows.groupBy { it.third }.forEach { (group, kinds) ->
                item { Text(group, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(start = 16.dp, top = 18.dp, bottom = 4.dp)) }
                items(kinds, key = { it.first }) { (type, label, _) ->
                    val on = map[type] ?: true
                    Row(
                        Modifier.fillMaxWidth().clickable {
                            settings = map + (type to !on)
                            scope.launch { apollo.mutation(ru.anidale.app.graphql.SetNotificationSettingMutation(type, !on)).execute() }
                        }.padding(horizontal = 16.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(label, modifier = Modifier.weight(1f))
                        Switch(checked = on, onCheckedChange = null)
                    }
                }
            }
        }
    }
}
