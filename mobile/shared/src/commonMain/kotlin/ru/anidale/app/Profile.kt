package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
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
import ru.anidale.app.graphql.FriendsQuery
import ru.anidale.app.graphql.ProfileQuery
import ru.anidale.app.graphql.SubscribeMutation
import ru.anidale.app.graphql.SubscribersQuery
import ru.anidale.app.graphql.SubscriptionsQuery
import ru.anidale.app.graphql.UnsubscribeMutation
import ru.anidale.app.graphql.UpdateProfileMutation
import ru.anidale.app.graphql.type.UpdateUser

/** Обложка во весь размер: путь хранилища "covers/ab/abcd" → картинка без уменьшения. */
fun coverUrl(path: String?): String? = when {
    path.isNullOrBlank() -> null
    path.split('/').size == 3 && !path.startsWith("/") -> imageUrl(path)
    else -> avatarUrl(path)
}

data class ProfileInfo(
    val id: Int,
    val login: String,
    val avatar: String,
    val cover: String,
    val status: String,
    val city: String,
    val work: String,
    val education: String,
    val about: String,
    val website: String,
    val deleted: Boolean,
)

/** Отношения со мной: FRIEND, SUBSCRIBED (я подписан), SUBSCRIBER (подписан на меня), NONE. */
data class FriendInfo(val status: String, val friends: Int, val subscribers: Int, val subscriptions: Int)

data class ProfileState(
    val info: ProfileInfo? = null,
    val friend: FriendInfo? = null,
    val loading: Boolean = true,
    val busy: Boolean = false,
    val error: String? = null,
)

class ProfileViewModel(private val userId: Int) : ViewModel() {
    private val _state = MutableStateFlow(ProfileState())
    val state: StateFlow<ProfileState> = _state.asStateFlow()

    init {
        load()
    }

    fun load() {
        viewModelScope.launch {
            val r = apollo.query(ProfileQuery(userId)).execute()
            val u = r.data?.getUser
            val f = r.data?.getFriendState
            _state.update {
                it.copy(
                    loading = false,
                    error = if (u == null) r.errorText() ?: "Страница не найдена" else null,
                    info = u?.let { x ->
                        ProfileInfo(
                            x.id, x.login, x.avatar, x.backgroundImage.orEmpty(), x.status.orEmpty(), x.city.orEmpty(),
                            x.work.orEmpty(), x.education.orEmpty(), x.about.orEmpty(), x.website.orEmpty(), x.isDeleted,
                        )
                    },
                    friend = f?.let { FriendInfo(it.status, it.friendsCount, it.subscribersCount, it.subscriptionsCount) },
                )
            }
        }
    }

    /** Подписаться (если он подписан на меня — станем друзьями) или отписаться. */
    fun toggleSubscribe() {
        val f = _state.value.friend ?: return
        val subscribed = f.status == "FRIEND" || f.status == "SUBSCRIBED"
        _state.update { it.copy(busy = true) }
        viewModelScope.launch {
            val st = if (subscribed) apollo.mutation(UnsubscribeMutation(userId)).execute().data?.unsubscribe?.let {
                FriendInfo(it.status, it.friendsCount, it.subscribersCount, it.subscriptionsCount)
            } else apollo.mutation(SubscribeMutation(userId)).execute().data?.subscribe?.let {
                FriendInfo(it.status, it.friendsCount, it.subscribersCount, it.subscriptionsCount)
            }
            _state.update { it.copy(busy = false, friend = st ?: it.friend, error = if (st == null) "Не получилось" else null) }
        }
    }

    /** Новый аватар или обложка (своя страница). */
    fun upload(file: PickedMedia, cover: Boolean) {
        _state.update { it.copy(busy = true, error = null) }
        viewModelScope.launch {
            val input = if (cover) UpdateUser(backgroundImage = Optional.present(file.upload)) else UpdateUser(avatar = Optional.present(file.upload))
            val r = apollo.mutation(UpdateProfileMutation(Optional.present(input))).execute()
            val u = r.data?.updateUser
            _state.update { s ->
                if (u == null) s.copy(busy = false, error = r.errorText() ?: "Не загрузилось")
                else s.copy(
                    busy = false,
                    info = s.info?.copy(
                        avatar = u.avatar ?: s.info.avatar,
                        cover = u.backgroundImage ?: s.info.cover,
                    ),
                )
            }
        }
    }
}

/** Страница человека: обложка, аватар, сведения, друзья и подписчики, его записи. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProfileScreen(
    me: Me,
    userId: Int,
    onBack: (() -> Unit)?,
    onMessage: (Peer) -> Unit,
    onPeople: (userId: Int, tab: Int) -> Unit,
    onComments: (FeedPost) -> Unit,
    onProfile: (Int) -> Unit,
    onNewArticle: () -> Unit,
    /** Своя страница во вкладке «Профиль»: кнопка меню (Сервисы) в шапке. */
    onMenu: (() -> Unit)? = null,
) {
    val vm: ProfileViewModel = viewModel(key = "profile-$userId") { ProfileViewModel(userId) }
    val posts: UserPostsViewModel = viewModel(key = "posts-$userId") { UserPostsViewModel(userId) }
    val archived: UserPostsViewModel = viewModel(key = "archive-$userId") { UserPostsViewModel(userId, "archive") }
    var showArchive by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf(false) }
    val state by vm.state.collectAsStateWithLifecycle()
    val mine = userId == me.id
    var picking by remember { mutableStateOf<Boolean?>(null) } // true — обложка, false — аватар
    val pick = rememberMediaPicker { picked ->
        val cover = picking ?: return@rememberMediaPicker
        picked.firstOrNull { !it.isVideo }?.let { vm.upload(it, cover) }
        picking = null
    }

    // Чёрный список и закрытый профиль — как на сайте
    var access by remember { mutableStateOf<ru.anidale.app.graphql.ProfileAccessQuery.GetProfileAccess?>(null) }
    var menu by remember { mutableStateOf(false) }
    var ownMenu by remember { mutableStateOf(false) }
    val opener = LocalOpener.current
    val clipboard = androidx.compose.ui.platform.LocalClipboardManager.current
    val snackbar = remember { androidx.compose.material3.SnackbarHostState() }
    val fab = remember { HideOnScroll() }
    var askBlock by remember { mutableStateOf(false) }
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    androidx.compose.runtime.LaunchedEffect(userId) {
        if (!mine) access = apollo.query(ru.anidale.app.graphql.ProfileAccessQuery(userId)).execute().data?.getProfileAccess
    }
    if (askBlock) {
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { askBlock = false },
            title = { Text("Заблокировать ${state.info?.login.orEmpty()}?") },
            text = { Text("Дружба и подписки в обе стороны разорвутся; человек не сможет писать вам и видеть страницу.") },
            confirmButton = {
                androidx.compose.material3.TextButton(onClick = {
                    askBlock = false
                    scope.launch {
                        apollo.mutation(ru.anidale.app.graphql.BlockUserMutation(userId)).execute()
                        access = apollo.query(ru.anidale.app.graphql.ProfileAccessQuery(userId)).execute().data?.getProfileAccess
                        vm.load()
                    }
                }) { Text("Заблокировать", color = androidx.compose.material3.MaterialTheme.colorScheme.error) }
            },
            dismissButton = { androidx.compose.material3.TextButton(onClick = { askBlock = false }) { Text("Отмена") } },
        )
    }

    Scaffold(
        snackbarHost = { androidx.compose.material3.SnackbarHost(snackbar) },
        topBar = {
            TopAppBar(
                navigationIcon = { if (onBack != null) IconButton(onClick = onBack) { BackArrow() } },
                title = { Text(state.info?.login ?: "Профиль", fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                actions = {
                    if (mine) {
                        androidx.compose.foundation.layout.Box {
                            IconButton(onClick = { ownMenu = true }) { SiteIcon("menu_post", 26.dp) }
                            OwnProfileMenu(
                                expanded = ownMenu,
                                onDismiss = { ownMenu = false },
                                onRoute = { ownMenu = false; opener.route(it) },
                                onShare = {
                                    ownMenu = false
                                    clipboard.setText(androidx.compose.ui.text.AnnotatedString("$SITE_URL/profile/$userId"))
                                    scope.launch { snackbar.showSnackbar("Ссылка на профиль скопирована") }
                                },
                                onArchive = { ownMenu = false; showArchive = true; archived.refresh() },
                            )
                        }
                    }
                    if (!mine && access != null) {
                        androidx.compose.foundation.layout.Box {
                            IconButton(onClick = { menu = true }) { LineIcon(LineIcons.Dots) }
                            androidx.compose.material3.DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                if (access?.blockedByMe == true) {
                                    androidx.compose.material3.DropdownMenuItem(text = { Text("Разблокировать") }, onClick = {
                                        menu = false
                                        scope.launch {
                                            apollo.mutation(ru.anidale.app.graphql.UnblockUserMutation(userId)).execute()
                                            access = apollo.query(ru.anidale.app.graphql.ProfileAccessQuery(userId)).execute().data?.getProfileAccess
                                        }
                                    })
                                } else {
                                    androidx.compose.material3.DropdownMenuItem(text = { Text("Заблокировать") }, onClick = { menu = false; askBlock = true })
                                }
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        val a = access
        if (a != null && (a.blocked || !a.canView)) {
            androidx.compose.foundation.layout.Box(Modifier.fillMaxSize().padding(padding).padding(32.dp), contentAlignment = androidx.compose.ui.Alignment.Center) {
                Text(
                    when {
                        a.blocked -> "Пользователь ограничил доступ к своей странице"
                        else -> "Это закрытый профиль — записи видят только друзья"
                    },
                    color = androidx.compose.material3.MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            return@Scaffold
        }
        Box(Modifier.fillMaxSize().padding(padding).nestedScroll(fab)) {
        PostList(
            me,
            if (showArchive) archived else posts,
            Modifier,
            onComments = onComments,
            onProfile = { if (it != userId) onProfile(it) },
            emptyText = if (showArchive) "Архив пуст" else if (mine) "У вас пока нет записей" else "Записей пока нет",
            onRefresh = vm::load,
        ) {
            item(key = "header") {
                val info = state.info
                when {
                    state.loading -> Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                    info == null -> Text(state.error ?: "Страница не найдена", modifier = Modifier.padding(24.dp))
                    else -> ProfileHeader(
                        info = info,
                        friend = state.friend,
                        mine = mine,
                        busy = state.busy,
                        error = state.error,
                        onSubscribe = vm::toggleSubscribe,
                        onMessage = { onMessage(Peer(info.id, info.login, info.avatar)) },
                        onPeople = { tab -> onPeople(userId, tab) },
                        onChangeAvatar = { picking = false; pick() },
                        onChangeCover = { picking = true; pick() },
                    )
                }
            }
            if (state.info != null) {
                item(key = "extras") {
                    ProfileExtras(userId, mine, showArchive, onNewArticle) {
                        showArchive = it
                        if (it) archived.refresh()
                    }
                }
            }
        }
        // Своя страница: плавающая «Создать» — прячется при прокрутке вниз, возвращается при прокрутке вверх
        if (mine && state.info != null) CreateFab(fab.visible, Modifier.align(Alignment.BottomCenter), onClick = opener.create)
        }
    }
}

@Composable
private fun ProfileHeader(
    info: ProfileInfo,
    friend: FriendInfo?,
    mine: Boolean,
    busy: Boolean,
    error: String?,
    onSubscribe: () -> Unit,
    onMessage: () -> Unit,
    onPeople: (Int) -> Unit,
    onChangeAvatar: () -> Unit,
    onChangeCover: () -> Unit,
) {
    Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest, tonalElevation = 1.dp) {
        Column {
            // Обложка: своя картинка или градиент в цветах сайта
            Box(
                Modifier.fillMaxWidth().aspectRatio(2.6f)
                    .background(Brush.linearGradient(listOf(Color(0xFF8F3A2C), Color(0xFFB2452F), Color(0xFFE7925A)))),
            ) {
                coverUrl(info.cover)?.let {
                    AsyncImage(model = it, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
                }
                if (mine) {
                    Text(
                        "Изменить обложку",
                        color = Color.White,
                        fontSize = 12.sp,
                        modifier = Modifier.align(Alignment.TopEnd).padding(8.dp).clip(RoundedCornerShape(12.dp))
                            .background(Color.Black.copy(alpha = 0.45f)).clickable(enabled = !busy, onClick = onChangeCover)
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
            Column(Modifier.padding(horizontal = 16.dp).offset(y = (-36).dp)) {
                Box(
                    Modifier.size(88.dp).clip(CircleShape).border(3.dp, MaterialTheme.colorScheme.surface, CircleShape)
                        .clickable(enabled = mine && !busy, onClick = onChangeAvatar),
                ) {
                    Avatar(info.avatar, 88.dp)
                    if (busy) CircularProgressIndicator(Modifier.align(Alignment.Center).size(28.dp))
                }
                Text(info.login, fontWeight = FontWeight.Bold, fontSize = 22.sp, modifier = Modifier.padding(top = 8.dp))
                if (info.status.isNotBlank()) Text(info.status, color = MaterialTheme.colorScheme.onSurfaceVariant)
                val details = listOfNotNull(
                    info.city.takeIf { it.isNotBlank() }?.let { "📍 $it" },
                    info.work.takeIf { it.isNotBlank() }?.let { "💼 $it" },
                    info.education.takeIf { it.isNotBlank() }?.let { "🎓 $it" },
                    info.website.takeIf { it.isNotBlank() }?.let { "🔗 $it" },
                )
                if (details.isNotEmpty()) Text(details.joinToString("   "), fontSize = 13.sp, modifier = Modifier.padding(top = 6.dp))
                if (info.about.isNotBlank()) Text(info.about, fontSize = 14.sp, modifier = Modifier.padding(top = 6.dp))
                friend?.let { f ->
                    Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(18.dp)) {
                        CountItem(f.friends, "друзья") { onPeople(0) }
                        CountItem(f.subscribers, "подписчики") { onPeople(1) }
                        CountItem(f.subscriptions, "подписки") { onPeople(2) }
                    }
                }
                if (!mine && !info.deleted) {
                    Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        val st = friend?.status
                        val subscribed = st == "FRIEND" || st == "SUBSCRIBED"
                        val label = when (st) {
                            "FRIEND" -> "У вас в друзьях"
                            "SUBSCRIBED" -> "Вы подписаны"
                            "SUBSCRIBER" -> "Добавить в друзья"
                            else -> "Подписаться"
                        }
                        if (subscribed) OutlinedButton(onClick = onSubscribe, enabled = !busy) { Text(label) }
                        else Button(onClick = onSubscribe, enabled = !busy) { Text(label) }
                        OutlinedButton(onClick = onMessage) { Text("Написать") }
                    }
                    if (friend?.status == "SUBSCRIBER") {
                        Text("Подписан(а) на вас", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 4.dp))
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp, modifier = Modifier.padding(top = 6.dp)) }
            }
        }
    }
}

@Composable
private fun CountItem(count: Int, title: String, onClick: () -> Unit) {
    Column(Modifier.clip(RoundedCornerShape(8.dp)).clickable(onClick = onClick).padding(4.dp)) {
        Text(compactCount(count), fontWeight = FontWeight.Bold, fontSize = 16.sp)
        Text(title, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Друзья, подписчики и подписки человека — вкладками. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PeopleScreen(userId: Int, startTab: Int, onBack: () -> Unit, onProfile: (Int) -> Unit) {
    var tab by remember { mutableStateOf(startTab) }
    var people by remember(tab) { mutableStateOf<List<Pair<Peer, String>>?>(null) }
    var error by remember(tab) { mutableStateOf<String?>(null) }
    LaunchedEffect(tab) {
        val limit = Optional.present(200)
        val r = when (tab) {
            0 -> apollo.query(FriendsQuery(userId, limit, Optional.Absent)).execute().let { q -> q.data?.getFriends?.map { it.personFields } to q.errorText() }
            1 -> apollo.query(SubscribersQuery(userId, limit, Optional.Absent)).execute().let { q -> q.data?.getSubscribers?.map { it.personFields } to q.errorText() }
            else -> apollo.query(SubscriptionsQuery(userId, limit, Optional.Absent)).execute().let { q -> q.data?.getSubscriptions?.map { it.personFields } to q.errorText() }
        }
        people = r.first?.filter { !it.isDeleted }?.map { Peer(it.id, it.login, it.avatar) to it.status.orEmpty() }
        error = if (r.first == null) r.second else null
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { BackArrow() } },
                title = { Text("Люди", fontWeight = FontWeight.Bold) },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            PrimaryTabRow(selectedTabIndex = tab) {
                listOf("Друзья", "Подписчики", "Подписки").forEachIndexed { i, t ->
                    Tab(selected = tab == i, onClick = { tab = i }, text = { Text(t) })
                }
            }
            val list = people
            when {
                list == null && error == null -> Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                list == null -> Text(error.orEmpty(), color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(24.dp))
                list.isEmpty() -> Text("Пока никого", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp))
                else -> LazyColumn {
                    items(list, key = { it.first.id }) { (p, status) ->
                        Row(
                            Modifier.fillMaxWidth().clickable { onProfile(p.id) }.padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Avatar(p.avatar, 46.dp)
                            Column {
                                Text(p.login, fontWeight = FontWeight.SemiBold)
                                if (status.isNotBlank()) Text(status, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                        }
                    }
                }
            }
        }
    }
}


/** Под шапкой профиля: фото, видео, аниме, сообщества и (на своей странице) архив записей. */
@androidx.compose.runtime.Composable
private fun ProfileExtras(userId: Int, mine: Boolean, archive: Boolean, onNewArticle: () -> Unit, onArchive: (Boolean) -> Unit) {
    val open = LocalOpener.current
    var counts by remember { mutableStateOf<ru.anidale.app.graphql.MediaCountsQuery.Data?>(null) }
    androidx.compose.runtime.LaunchedEffect(userId) { counts = apollo.query(ru.anidale.app.graphql.MediaCountsQuery(userId)).execute().data }
    Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
        Row(Modifier.fillMaxWidth().horizontalScroll(androidx.compose.foundation.rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            androidx.compose.material3.AssistChip(onClick = { open.photos(userId) }, label = { Text("Фото" + (counts?.photosCount?.takeIf { it > 0 }?.let { " · $it" } ?: "")) })
            androidx.compose.material3.AssistChip(onClick = { open.videos(userId) }, label = { Text("Видео" + (counts?.videosCount?.takeIf { it > 0 }?.let { " · $it" } ?: "")) })
            androidx.compose.material3.AssistChip(onClick = { open.animeLists(userId) }, label = { Text("Аниме") })
            if (mine) androidx.compose.material3.AssistChip(onClick = onNewArticle, label = { Text("Статья") })
            if (mine) androidx.compose.material3.FilterChip(selected = archive, onClick = { onArchive(!archive) }, label = { Text("Архив") })
        }
        val c = counts?.getUserCommunities
        if (c != null && c.total > 0) {
            Text("Сообщества · ${c.total}", fontWeight = FontWeight.Bold, modifier = Modifier.padding(top = 10.dp, bottom = 4.dp))
            Row(Modifier.horizontalScroll(androidx.compose.foundation.rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                c.items.forEach { item ->
                    val card = item.communityCard
                    Column(Modifier.width(72.dp).clickable { open.community(card.id) }, horizontalAlignment = Alignment.CenterHorizontally) {
                        Avatar(card.avatar, 56.dp)
                        Text(card.name, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
    }
}

/** Меню ⋯ своей страницы, как во ВКонтакте: тёмная карточка со скруглением и иконками сайта. */
@Composable
private fun OwnProfileMenu(expanded: Boolean, onDismiss: () -> Unit, onRoute: (String) -> Unit, onShare: () -> Unit, onArchive: () -> Unit) {
    val c = MaterialTheme.colorScheme
    androidx.compose.material3.DropdownMenu(
        expanded = expanded,
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(18.dp),
        containerColor = c.surfaceContainerLowest,
        shadowElevation = 10.dp,
    ) {
        @Composable
        fun item(title: String, icon: String, onClick: () -> Unit) = androidx.compose.material3.DropdownMenuItem(
            text = { Text(title, fontSize = 17.sp) },
            leadingIcon = { SiteIcon(icon, 24.dp, tint = c.onSurface) },
            onClick = onClick,
            contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 18.dp, vertical = 4.dp),
        )
        item("Редактировать профиль", "edit") { onRoute("edit-profile") }
        item("Настройки", "settings") { onRoute("settings") }
        item("Поделиться профилем", "share", onShare)
        androidx.compose.material3.HorizontalDivider(Modifier.padding(vertical = 4.dp, horizontal = 16.dp), color = c.outlineVariant)
        item("Архив записей", "archive", onArchive)
        item("Закладки", "bookmark") { onRoute("bookmarks") }
        item("Списки аниме", "note") { onRoute("lists") }
        item("Сервисы", "menu") { onRoute("services") }
    }
}
