package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalUriHandler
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
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.AddDiscussionMessageMutation
import ru.anidale.app.graphql.BanCommunityMemberMutation
import ru.anidale.app.graphql.CommunitiesQuery
import ru.anidale.app.graphql.CommunityMembersQuery
import ru.anidale.app.graphql.CommunityPostsQuery
import ru.anidale.app.graphql.CommunityQuery
import ru.anidale.app.graphql.CommunityRequestsQuery
import ru.anidale.app.graphql.CreateCommunityMutation
import ru.anidale.app.graphql.CreateDiscussionTopicMutation
import ru.anidale.app.graphql.DiscussionMessagesQuery
import ru.anidale.app.graphql.DiscussionTopicsQuery
import ru.anidale.app.graphql.JoinCommunityMutation
import ru.anidale.app.graphql.LeaveCommunityMutation
import ru.anidale.app.graphql.RemoveDiscussionMessageMutation
import ru.anidale.app.graphql.ResolveCommunityRequestMutation
import ru.anidale.app.graphql.ReviewSuggestedPostMutation
import ru.anidale.app.graphql.SetCommunityRoleMutation
import ru.anidale.app.graphql.SuggestedPostsQuery
import ru.anidale.app.graphql.UpdateCommunityMutation
import ru.anidale.app.graphql.fragment.CommunityCard
import ru.anidale.app.graphql.fragment.CommunityFull

/** Переходы, нужные карточке записи где угодно: сообщество и статья (без проброса через все экраны). */
class Opener(
    val community: (Int) -> Unit = {},
    val article: (Int) -> Unit = {},
    val tag: (String) -> Unit = {},
    val profile: (Int) -> Unit = {},
    val post: (Int) -> Unit = {},
    val photos: (Int) -> Unit = {},
    val videos: (Int) -> Unit = {},
    val animeLists: (Int) -> Unit = {},
)

val LocalOpener = staticCompositionLocalOf { Opener() }

val RoleLabel = mapOf("admin" to "Администратор", "editor" to "Редактор", "moderator" to "Модератор", "member" to "Участник")

fun membersWord(n: Int): String {
    val m10 = n % 10
    val m100 = n % 100
    val w = when {
        m10 == 1 && m100 != 11 -> "участник"
        m10 in 2..4 && m100 !in 12..14 -> "участника"
        else -> "участников"
    }
    return "${compactCount(n)} $w"
}

@Composable
private fun Back(onBack: () -> Unit) = IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) }

@Composable
private fun Empty(text: String) = Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) {
    Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun Loading() = Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }

// ---------- Список ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CommunitiesScreen(onBack: () -> Unit, onOpen: (Int) -> Unit, onCreate: () -> Unit) {
    var filter by rememberSaveable { mutableStateOf("all") }
    var search by rememberSaveable { mutableStateOf("") }
    var items by remember { mutableStateOf<List<CommunityCard>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(filter, search) {
        if (search.isNotBlank()) delay(350)
        val r = apollo.query(CommunitiesQuery(Optional.presentIfNotNull(search.trim().ifBlank { null }), Optional.present(filter), 100, 0)).execute()
        items = r.data?.getCommunities?.map { it.communityCard }
        error = r.errorText()
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text("Сообщества", fontWeight = FontWeight.Bold) },
                actions = { TextButton(onClick = onCreate) { Text("＋ Создать") } },
            )
        },
    ) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding)) {
            item {
                OutlinedTextField(
                    value = search,
                    onValueChange = { search = it },
                    placeholder = { Text("Поиск сообществ") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
                )
            }
            item {
                Row(Modifier.padding(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf("all" to "Все", "mine" to "Мои", "managed" to "Управляю").forEach { (v, label) ->
                        FilterChip(selected = filter == v, onClick = { filter = v }, label = { Text(label) })
                    }
                }
            }
            val list = items
            when {
                list == null -> item { Loading() }
                list.isEmpty() -> item { Empty(error ?: if (filter == "all") "Ничего не нашлось" else "Здесь пока пусто") }
                else -> items(list, key = { it.id }) { c ->
                    Row(Modifier.fillMaxWidth().clickable { onOpen(c.id) }.padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(c.avatar, 52.dp)
                        Column(Modifier.weight(1f).padding(start = 12.dp)) {
                            Text(c.name + if (c.isClosed) " 🔒" else "", fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (c.status.isNotBlank()) Text(c.status, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(
                                membersWord(c.membersCount) + when {
                                    c.isMember -> " · вы участник"
                                    c.hasRequested -> " · заявка отправлена"
                                    else -> ""
                                },
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
    }
}

// ---------- Страница сообщества ----------

class CommunityPostsViewModel(id: Int) : PostListViewModel({ page ->
    val r = apollo.query(CommunityPostsQuery(id, FEED_PAGE, page)).execute()
    r.data?.getCommunityPosts?.map { it.postFields.toModel() } to r.errorText()
})

data class CommunityState(
    val community: CommunityFull? = null,
    val loading: Boolean = true,
    val error: String? = null,
    val busy: Boolean = false,
    val notice: String? = null,
)

class CommunityViewModel(private val id: Int) : ViewModel() {
    private val _state = MutableStateFlow(CommunityState())
    val state: StateFlow<CommunityState> = _state.asStateFlow()

    init {
        load()
    }

    fun load() {
        viewModelScope.launch {
            val r = apollo.query(CommunityQuery(id)).execute()
            val c = r.data?.getCommunity?.communityFull
            _state.update { it.copy(community = c, loading = false, error = if (c == null) r.errorText() ?: "Сообщество не найдено" else null) }
        }
    }

    fun join() = change { apollo.mutation(JoinCommunityMutation(id)).execute().let { it.data?.joinCommunity?.communityFull to it.errorText() } }

    fun leave() = change { apollo.mutation(LeaveCommunityMutation(id)).execute().let { it.data?.leaveCommunity?.communityFull to it.errorText() } }

    fun update(name: String, status: String, description: String, website: String, closed: Boolean, avatar: PickedMedia?, cover: PickedMedia?) = change {
        apollo.mutation(
            UpdateCommunityMutation(
                id,
                name = Optional.present(name.trim()),
                description = Optional.present(description.trim()),
                status = Optional.present(status.trim()),
                website = Optional.present(website.trim()),
                isClosed = Optional.present(closed),
                avatar = Optional.presentIfNotNull(avatar?.upload),
                cover = Optional.presentIfNotNull(cover?.upload),
            ),
        ).execute().let { it.data?.updateCommunity?.communityFull to it.errorText() }
    }

    private fun change(call: suspend () -> Pair<CommunityFull?, String?>) {
        _state.update { it.copy(busy = true) }
        viewModelScope.launch {
            val (c, err) = call()
            _state.update { s -> if (c != null) s.copy(community = c, busy = false) else s.copy(busy = false, notice = err ?: "Не получилось") }
        }
    }

    fun noticeShown() = _state.update { it.copy(notice = null) }
}

private enum class CommunityTab(val title: String) { Posts("Записи"), Members("Участники"), Topics("Обсуждения"), About("Информация") }

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CommunityScreen(
    me: Me,
    id: Int,
    onBack: () -> Unit,
    onComments: (FeedPost) -> Unit,
    onProfile: (Int) -> Unit,
    onNewPost: (communityId: Int, publish: Boolean) -> Unit,
    onTopic: (Int) -> Unit,
    onSuggested: (Int) -> Unit,
    onRequests: (Int) -> Unit,
    onEdit: (Int) -> Unit,
) {
    val vm: CommunityViewModel = viewModel(key = "community-$id") { CommunityViewModel(id) }
    val posts: CommunityPostsViewModel = viewModel(key = "community-posts-$id") { CommunityPostsViewModel(id) }
    val s by vm.state.collectAsStateWithLifecycle()
    var tab by rememberSaveable { mutableStateOf(CommunityTab.Posts) }
    var leaveAsk by remember { mutableStateOf(false) }
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(s.notice) { s.notice?.let { snack.showSnackbar(it); vm.noticeShown() } }
    if (leaveAsk) {
        AlertDialog(
            onDismissRequest = { leaveAsk = false },
            title = { Text("Выйти из сообщества?") },
            confirmButton = { TextButton(onClick = { vm.leave(); leaveAsk = false }) { Text("Выйти", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { leaveAsk = false }) { Text("Отмена") } },
        )
    }
    val c = s.community
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text(c?.communityCard?.name ?: "", maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.Bold) },
                actions = { if (c?.isAdmin == true) TextButton(onClick = { onEdit(id) }) { Text("Изменить") } },
            )
        },
        floatingActionButton = {
            if (c != null && tab == CommunityTab.Posts && (c.canPublish || c.communityCard.isMember)) {
                ExtendedFloatingActionButton(
                    onClick = { onNewPost(id, c.canPublish) },
                    text = { Text(if (c.canPublish) "Запись" else "Предложить") },
                    icon = { Text("✎", fontSize = 18.sp) },
                    containerColor = MaterialTheme.colorScheme.primary,
                    contentColor = MaterialTheme.colorScheme.onPrimary,
                )
            }
        },
        snackbarHost = { SnackbarHost(snack) },
    ) { padding ->
        if (c == null) {
            Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) {
                if (s.loading) CircularProgressIndicator() else Text(s.error ?: "", color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            return@Scaffold
        }
        val header: LazyListScope.() -> Unit = {
            item(key = "head") {
                CommunityHeader(c, s.busy, onJoin = vm::join, onLeave = { leaveAsk = true }, onSuggested = { onSuggested(id) }, onRequests = { onRequests(id) })
            }
            item(key = "tabs") {
                Row(Modifier.padding(vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    CommunityTab.entries.forEach { t -> FilterChip(selected = tab == t, onClick = { tab = t }, label = { Text(t.title) }) }
                }
            }
        }
        if (!c.canView) {
            LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(10.dp)) {
                item { CommunityHeader(c, s.busy, onJoin = vm::join, onLeave = { leaveAsk = true }, onSuggested = {}, onRequests = {}) }
                item { Empty(if (c.isBanned) "Вы в чёрном списке сообщества" else "Это закрытое сообщество — записи видят только участники") }
            }
            return@Scaffold
        }
        when (tab) {
            CommunityTab.Posts -> PostList(
                me,
                posts,
                Modifier.padding(padding),
                onComments = onComments,
                onProfile = onProfile,
                emptyText = "Записей пока нет",
                onRefresh = vm::load,
                header = header,
            )
            CommunityTab.Members -> MembersTab(c, Modifier.padding(padding), header, onProfile)
            CommunityTab.Topics -> TopicsTab(c, Modifier.padding(padding), header, onTopic)
            CommunityTab.About -> LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(10.dp)) {
                header()
                item { AboutBlock(c, onProfile) }
            }
        }
    }
}

@Composable
private fun CommunityHeader(c: CommunityFull, busy: Boolean, onJoin: () -> Unit, onLeave: () -> Unit, onSuggested: () -> Unit, onRequests: () -> Unit) {
    val card = c.communityCard
    Column(Modifier.fillMaxWidth().clip16().background(MaterialTheme.colorScheme.surfaceContainerLowest)) {
        Box(Modifier.fillMaxWidth().height(120.dp)) {
            val cover = coverUrl(c.cover)
            if (cover != null) AsyncImage(cover, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
            else Box(Modifier.fillMaxSize().background(Brush.linearGradient(listOf(Color(0xFFB2452F), Color(0xFFE7925A)))))
        }
        Row(Modifier.padding(horizontal = 12.dp).offset(y = (-28).dp), verticalAlignment = Alignment.Bottom) {
            Box(Modifier.background(MaterialTheme.colorScheme.surfaceContainerLowest, RoundedCornerShape(50)).padding(3.dp)) { Avatar(card.avatar, 76.dp) }
        }
        Column(Modifier.padding(start = 14.dp, end = 14.dp, bottom = 14.dp).offset(y = (-20).dp)) {
            Text(card.name, fontWeight = FontWeight.Bold, fontSize = 20.sp)
            if (card.status.isNotBlank()) Text(card.status, fontSize = 14.sp)
            Text(
                (if (card.isClosed) "Закрытое сообщество · " else "Открытое сообщество · ") + membersWord(card.membersCount),
                fontSize = 13.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (c.role != "none" && c.role != "member") Text(RoleLabel[c.role] ?: c.role, fontSize = 12.sp, color = MaterialTheme.colorScheme.primary)
            Spacer(Modifier.height(10.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                when {
                    c.isBanned -> {}
                    card.isMember && !c.isOwner -> OutlinedButton(onClick = onLeave, enabled = !busy) { Text("Вы участник ✓") }
                    card.hasRequested -> OutlinedButton(onClick = onLeave, enabled = !busy) { Text("Отменить заявку") }
                    !card.isMember -> Button(onClick = onJoin, enabled = !busy) { Text(if (card.isClosed) "Подать заявку" else "Вступить") }
                }
                if (c.canModerate && c.requestsCount > 0) OutlinedButton(onClick = onRequests) { Text("Заявки · ${c.requestsCount}") }
                if (c.canModerate && c.suggestedCount > 0) OutlinedButton(onClick = onSuggested) { Text("Предложка · ${c.suggestedCount}") }
            }
            if (c.canModerate && c.requestsCount == 0 && c.suggestedCount == 0) {
                Row {
                    TextButton(onClick = onSuggested) { Text("Предложенные записи") }
                    if (card.isClosed) TextButton(onClick = onRequests) { Text("Заявки") }
                }
            }
        }
    }
}

private fun Modifier.clip16() = this.clip(RoundedCornerShape(16.dp))

@Composable
private fun AboutBlock(c: CommunityFull, onProfile: (Int) -> Unit) {
    val uri = LocalUriHandler.current
    Column(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (c.description.isNotBlank()) Text(c.description, lineHeight = 21.sp)
        if (c.website.isNotBlank()) Text("🔗 ${c.website}", color = MaterialTheme.colorScheme.primary, modifier = Modifier.clickable { uri.openUri(if (c.website.startsWith("http")) c.website else "https://${c.website}") })
        if (c.links.isNotEmpty()) {
            Text("Ссылки", fontWeight = FontWeight.Bold, modifier = Modifier.padding(top = 8.dp))
            c.links.forEach { l -> Text("↗ ${l.title}", color = MaterialTheme.colorScheme.primary, modifier = Modifier.clickable { uri.openUri(l.url) }.padding(vertical = 4.dp)) }
        }
        if (c.contacts.isNotEmpty()) {
            Text("Контакты", fontWeight = FontWeight.Bold, modifier = Modifier.padding(top = 8.dp))
            c.contacts.forEach { ct ->
                val u = ct.user.ownerFields
                Row(Modifier.fillMaxWidth().clickable { u.id?.let(onProfile) }.padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Avatar(u.avatar.orEmpty(), 40.dp)
                    Column(Modifier.padding(start = 10.dp)) {
                        Text(u.login.orEmpty(), fontWeight = FontWeight.SemiBold)
                        if (ct.position.isNotBlank()) Text(ct.position, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
        if (c.description.isBlank() && c.website.isBlank() && c.links.isEmpty() && c.contacts.isEmpty()) Empty("Информации пока нет")
    }
}

@Composable
private fun MembersTab(c: CommunityFull, modifier: Modifier, header: LazyListScope.() -> Unit, onProfile: (Int) -> Unit) {
    val id = c.communityCard.id
    var members by remember { mutableStateOf<List<CommunityMembersQuery.GetCommunityMember>?>(null) }
    var menuFor by remember { mutableStateOf<CommunityMembersQuery.GetCommunityMember?>(null) }
    val scope = rememberCoroutineScope()
    suspend fun load() { members = apollo.query(CommunityMembersQuery(id, 200, 0)).execute().data?.getCommunityMembers }
    LaunchedEffect(id) { load() }
    menuFor?.let { m ->
        val uid = m.user.ownerFields.id ?: 0
        @OptIn(ExperimentalMaterial3Api::class)
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            Text(m.user.ownerFields.login.orEmpty(), fontWeight = FontWeight.Bold, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            listOf("member", "moderator", "editor").plus(if (c.isOwner) listOf("admin") else emptyList()).forEach { role ->
                MenuAction((if (m.role == role) "✓ " else "") + RoleLabel[role]) {
                    scope.launch { apollo.mutation(SetCommunityRoleMutation(id, uid, role)).execute(); load() }
                    menuFor = null
                }
            }
            MenuAction("В чёрный список", danger = true) {
                scope.launch { apollo.mutation(BanCommunityMemberMutation(id, uid)).execute(); load() }
                menuFor = null
            }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    LazyColumn(modifier.fillMaxSize(), contentPadding = PaddingValues(10.dp)) {
        header()
        val list = members
        when {
            list == null -> item { Loading() }
            list.isEmpty() -> item { Empty("Участников пока нет") }
            else -> items(list, key = { "m" + it.user.ownerFields.id }) { m ->
                val u = m.user.ownerFields
                Row(Modifier.fillMaxWidth().clickable { u.id?.let(onProfile) }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Avatar(u.avatar.orEmpty(), 44.dp)
                    Column(Modifier.weight(1f).padding(start = 12.dp)) {
                        Text(u.login.orEmpty(), fontWeight = FontWeight.SemiBold)
                        val role = if (m.isOwner) "Создатель" else RoleLabel[m.role].takeIf { m.role != "member" }
                        if (role != null) Text(role, fontSize = 12.sp, color = MaterialTheme.colorScheme.primary)
                    }
                    if (c.isAdmin && !m.isOwner) IconButton(onClick = { menuFor = m }) { Text("⋯", fontSize = 20.sp) }
                }
            }
        }
    }
}

@Composable
private fun TopicsTab(c: CommunityFull, modifier: Modifier, header: LazyListScope.() -> Unit, onTopic: (Int) -> Unit) {
    val id = c.communityCard.id
    var topics by remember { mutableStateOf<List<DiscussionTopicsQuery.GetDiscussionTopic>?>(null) }
    var create by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(id) { topics = apollo.query(DiscussionTopicsQuery(id, 100, 0)).execute().data?.getDiscussionTopics }
    if (create) {
        var title by remember { mutableStateOf("") }
        var text by remember { mutableStateOf("") }
        var err by remember { mutableStateOf<String?>(null) }
        AlertDialog(
            onDismissRequest = { create = false },
            title = { Text("Новая тема") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(title, { title = it }, placeholder = { Text("Название") }, singleLine = true)
                    OutlinedTextField(text, { text = it }, placeholder = { Text("Первое сообщение") }, minLines = 3)
                    err?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp) }
                }
            },
            confirmButton = {
                TextButton(enabled = title.isNotBlank() && text.isNotBlank(), onClick = {
                    scope.launch {
                        val r = apollo.mutation(CreateDiscussionTopicMutation(id, title.trim(), text.trim())).execute()
                        val t = r.data?.createDiscussionTopic?.id
                        if (t != null) { create = false; onTopic(t) } else err = r.errorText() ?: "Не получилось"
                    }
                }) { Text("Создать") }
            },
            dismissButton = { TextButton(onClick = { create = false }) { Text("Отмена") } },
        )
    }
    LazyColumn(modifier.fillMaxSize(), contentPadding = PaddingValues(10.dp)) {
        header()
        if (c.communityCard.isMember) item { MenuAction("＋ Новая тема") { create = true } }
        val list = topics
        when {
            list == null -> item { Loading() }
            list.isEmpty() -> item { Empty("Обсуждений пока нет") }
            else -> items(list, key = { "t" + it.id }) { t ->
                Column(Modifier.fillMaxWidth().clickable { onTopic(t.id) }.padding(vertical = 8.dp)) {
                    Text((if (t.pinned) "📌 " else "") + (if (t.closed) "🔒 " else "") + t.title, fontWeight = FontWeight.SemiBold)
                    Text(
                        "${t.messagesCount} сообщ. · ${dayTime(t.lastMessageAt)}" + if (t.lastText.isNotBlank()) " · ${t.lastText}" else "",
                        fontSize = 13.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                HorizontalDivider()
            }
        }
    }
}

// ---------- Обсуждение ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TopicScreen(me: Me, topicId: Int, onBack: () -> Unit, onProfile: (Int) -> Unit) {
    var title by remember { mutableStateOf("") }
    var closed by remember { mutableStateOf(false) }
    var messages by remember { mutableStateOf<List<DiscussionMessagesQuery.GetDiscussionMessage>?>(null) }
    var draft by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val list = rememberLazyListState()
    LaunchedEffect(topicId) {
        apollo.query(ru.anidale.app.graphql.DiscussionTopicQuery(topicId)).execute().data?.getDiscussionTopic?.let { title = it.title; closed = it.closed }
        messages = apollo.query(DiscussionMessagesQuery(topicId, 500, 0)).execute().data?.getDiscussionMessages ?: emptyList()
    }
    LaunchedEffect(messages?.size) { messages?.let { if (it.isNotEmpty()) list.scrollToItem(it.size - 1) } }
    Scaffold(
        topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis) }) },
        bottomBar = {
            if (!closed) {
                Column(Modifier.background(MaterialTheme.colorScheme.surface).navigationBarsPadding().imePadding()) {
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 12.dp)) }
                    Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        OutlinedTextField(draft, { draft = it }, placeholder = { Text("Сообщение") }, maxLines = 4, shape = RoundedCornerShape(20.dp), modifier = Modifier.weight(1f))
                        TextButton(enabled = draft.isNotBlank() && !sending, onClick = {
                            sending = true
                            scope.launch {
                                val r = apollo.mutation(AddDiscussionMessageMutation(topicId, draft.trim())).execute()
                                val m = r.data?.addDiscussionMessage
                                if (m != null) {
                                    messages = apollo.query(DiscussionMessagesQuery(topicId, 500, 0)).execute().data?.getDiscussionMessages ?: messages
                                    draft = ""
                                    error = null
                                } else {
                                    error = r.errorText() ?: "Не отправилось"
                                }
                                sending = false
                            }
                        }) { Text("Отпр.") }
                    }
                }
            }
        },
    ) { padding ->
        val ms = messages
        LazyColumn(Modifier.fillMaxSize().padding(padding), state = list, contentPadding = PaddingValues(12.dp)) {
            if (closed) item { Text("Тема закрыта — новые сообщения писать нельзя", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 13.sp) }
            when {
                ms == null -> item { Loading() }
                ms.isEmpty() -> item { Empty("Сообщений пока нет") }
                else -> items(ms, key = { it.id }) { m ->
                    val u = m.author.ownerFields
                    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                        Box(Modifier.clickable { u.id?.let(onProfile) }) { Avatar(u.avatar.orEmpty(), 36.dp) }
                        Column(Modifier.weight(1f).padding(start = 10.dp)) {
                            Row {
                                Text(u.login.orEmpty(), fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                                Text("  " + dayTime(m.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                                if (u.id == me.id) Text("✕", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.clickable {
                                    scope.launch {
                                        if (apollo.mutation(RemoveDiscussionMessageMutation(m.id)).execute().data?.removeDiscussionMessage == true) {
                                            messages = messages.orEmpty().filter { it.id != m.id }
                                        }
                                    }
                                })
                            }
                            Text(m.text, fontSize = 14.sp)
                        }
                    }
                }
            }
        }
    }
}

// ---------- Предложка и заявки ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SuggestedScreen(id: Int, onBack: () -> Unit, onProfile: (Int) -> Unit) {
    var posts by remember { mutableStateOf<List<FeedPost>?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(id) { posts = apollo.query(SuggestedPostsQuery(id, 50, 1)).execute().data?.getSuggestedPosts?.map { it.postFields.toModel() } ?: emptyList() }
    Scaffold(topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text("Предложенные записи", fontWeight = FontWeight.Bold) }) }) { padding ->
        val list = posts
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(10.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            when {
                list == null -> item { Loading() }
                list.isEmpty() -> item { Empty("Предложенных записей нет") }
                else -> items(list, key = { it.id }) { p ->
                    Column {
                        PostCard(p, onLike = {}, onComments = {}, onRepost = {}, onMenu = {}, onPhoto = { _, _ -> }, onVideo = {}, onTrack = {}, onVote = { _, _ -> }, onRetract = {}, onProfile = onProfile)
                        Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = {
                                scope.launch { if (apollo.mutation(ReviewSuggestedPostMutation(p.id, true)).execute().data?.reviewSuggestedPost == true) posts = posts?.filter { it.id != p.id } }
                            }) { Text("Опубликовать") }
                            OutlinedButton(onClick = {
                                scope.launch { if (apollo.mutation(ReviewSuggestedPostMutation(p.id, false)).execute().data?.reviewSuggestedPost == true) posts = posts?.filter { it.id != p.id } }
                            }) { Text("Отклонить") }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RequestsScreen(id: Int, onBack: () -> Unit, onProfile: (Int) -> Unit) {
    var items by remember { mutableStateOf<List<CommunityRequestsQuery.GetCommunityRequest>?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(id) { items = apollo.query(CommunityRequestsQuery(id, 200, 0)).execute().data?.getCommunityRequests ?: emptyList() }
    Scaffold(topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text("Заявки на вступление", fontWeight = FontWeight.Bold) }) }) { padding ->
        val list = items
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(12.dp)) {
            when {
                list == null -> item { Loading() }
                list.isEmpty() -> item { Empty("Новых заявок нет") }
                else -> items(list, key = { it.user.ownerFields.id ?: 0 }) { r ->
                    val u = r.user.ownerFields
                    val uid = u.id ?: 0
                    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.clickable { onProfile(uid) }) { Avatar(u.avatar.orEmpty(), 44.dp) }
                        Column(Modifier.weight(1f).padding(start = 12.dp)) {
                            Text(u.login.orEmpty(), fontWeight = FontWeight.SemiBold)
                            Text(dayTime(r.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        TextButton(onClick = {
                            scope.launch { if (apollo.mutation(ResolveCommunityRequestMutation(id, uid, true)).execute().data?.resolveCommunityRequest == true) items = items?.filter { it.user.ownerFields.id != uid } }
                        }) { Text("Принять") }
                        TextButton(onClick = {
                            scope.launch { if (apollo.mutation(ResolveCommunityRequestMutation(id, uid, false)).execute().data?.resolveCommunityRequest == true) items = items?.filter { it.user.ownerFields.id != uid } }
                        }) { Text("Отклонить", color = MaterialTheme.colorScheme.error) }
                    }
                }
            }
        }
    }
}

// ---------- Создание и настройки ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CreateCommunityScreen(onBack: () -> Unit, onCreated: (Int) -> Unit) {
    var name by remember { mutableStateOf("") }
    var description by remember { mutableStateOf("") }
    var closed by remember { mutableStateOf(false) }
    var avatar by remember { mutableStateOf<PickedMedia?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val pick = rememberMediaPicker { avatar = it.firstOrNull { p -> !p.isVideo } }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text("Новое сообщество", fontWeight = FontWeight.Bold) },
                actions = {
                    TextButton(enabled = name.isNotBlank() && !busy, onClick = {
                        busy = true
                        scope.launch {
                            val r = apollo.mutation(
                                CreateCommunityMutation(name.trim(), Optional.presentIfNotNull(description.trim().ifBlank { null }), Optional.presentIfNotNull(avatar?.upload), Optional.present(closed)),
                            ).execute()
                            busy = false
                            r.data?.createCommunity?.id?.let(onCreated) ?: run { error = r.errorText() ?: "Не получилось" }
                        }
                    }) { Text("Создать") }
                },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).padding(16.dp).imePadding(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            CommunityForm(name, { name = it }, description, { description = it }, closed, { closed = it })
            OutlinedButton(onClick = pick) { Text(if (avatar != null) "Аватар выбран: ${avatar?.name}" else "Выбрать аватар") }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        }
    }
}

@Composable
private fun CommunityForm(name: String, onName: (String) -> Unit, description: String, onDescription: (String) -> Unit, closed: Boolean, onClosed: (Boolean) -> Unit) {
    OutlinedTextField(name, { onName(it.take(100)) }, label = { Text("Название") }, singleLine = true, modifier = Modifier.fillMaxWidth())
    OutlinedTextField(description, onDescription, label = { Text("Описание") }, minLines = 3, modifier = Modifier.fillMaxWidth())
    Row(Modifier.fillMaxWidth().clickable { onClosed(!closed) }, verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text("Закрытое сообщество")
            Text("Записи и участников видят только участники; вступление — по заявке", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Switch(checked = closed, onCheckedChange = onClosed)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EditCommunityScreen(id: Int, onBack: () -> Unit) {
    val vm: CommunityViewModel = viewModel(key = "community-$id") { CommunityViewModel(id) }
    val s by vm.state.collectAsStateWithLifecycle()
    val c = s.community ?: return Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
    var name by remember { mutableStateOf(c.communityCard.name) }
    var status by remember { mutableStateOf(c.communityCard.status) }
    var description by remember { mutableStateOf(c.description) }
    var website by remember { mutableStateOf(c.website) }
    var closed by remember { mutableStateOf(c.communityCard.isClosed) }
    var avatar by remember { mutableStateOf<PickedMedia?>(null) }
    var cover by remember { mutableStateOf<PickedMedia?>(null) }
    var saving by remember { mutableStateOf(false) }
    val pickAvatar = rememberMediaPicker { avatar = it.firstOrNull { p -> !p.isVideo } }
    val pickCover = rememberMediaPicker { cover = it.firstOrNull { p -> !p.isVideo } }
    LaunchedEffect(s.busy) { if (saving && !s.busy) { saving = false; if (s.notice == null) onBack() } }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text("Настройки сообщества", fontWeight = FontWeight.Bold) },
                actions = {
                    TextButton(enabled = name.isNotBlank() && !s.busy, onClick = {
                        saving = true
                        vm.update(name, status, description, website, closed, avatar, cover)
                    }) { Text("Сохранить") }
                },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).padding(16.dp).imePadding().verticalScroll(androidx.compose.foundation.rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            CommunityForm(name, { name = it }, description, { description = it }, closed, { closed = it })
            OutlinedTextField(status, { status = it.take(140) }, label = { Text("Статус") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(website, { website = it }, label = { Text("Сайт") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(onClick = pickAvatar) { Text(if (avatar != null) "Аватар ✓" else "Сменить аватар") }
                OutlinedButton(onClick = pickCover) { Text(if (cover != null) "Обложка ✓" else "Сменить обложку") }
            }
            s.notice?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Text("Ссылки, контакты, роли и чёрный список — в настройках на сайте", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
