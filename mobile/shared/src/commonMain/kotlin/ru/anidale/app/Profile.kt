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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.Spacer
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.layout.layout
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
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
    /** День рождения, мс; null — не указан или скрыт. */
    val birthDate: Long? = null,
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
                            x.birthDate,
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

    /** Удалить фото профиля: вместо него — аватар по умолчанию. */
    fun removeAvatar() {
        _state.update { it.copy(busy = true, error = null) }
        viewModelScope.launch {
            val r = apollo.mutation(ru.anidale.app.graphql.RemoveAvatarMutation()).execute()
            val path = r.data?.removeAvatar
            _state.update { s ->
                if (path == null) s.copy(busy = false, error = r.errorText() ?: "Не удалось удалить фото")
                else s.copy(busy = false, info = s.info?.copy(avatar = path))
            }
        }
    }

    /** Миниатюра из редактора — новым аватаром. Возвращает текст ошибки или null. */
    suspend fun uploadAvatar(file: com.apollographql.apollo.api.Upload): String? {
        _state.update { it.copy(busy = true, error = null) }
        val r = apollo.mutation(UpdateProfileMutation(Optional.present(UpdateUser(avatar = Optional.present(file))))).execute()
        val path = r.data?.updateUser?.avatar
        _state.update { s -> if (path == null) s.copy(busy = false) else s.copy(busy = false, info = s.info?.copy(avatar = path)) }
        return if (path == null) r.errorText() ?: "Не удалось сохранить фото" else null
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
    var avatarFile by remember { mutableStateOf<PickedMedia?>(null) }
    val pick = rememberMediaPicker { picked ->
        val cover = picking ?: return@rememberMediaPicker
        // Обложка уходит как есть, аватар — сначала в редактор миниатюры (как на сайте)
        picked.firstOrNull { !it.isVideo }?.let { if (cover) vm.upload(it, true) else avatarFile = it }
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

    // Меню своего аватара (как на сайте): история, открыть, изменить, удалить
    var avatarMenu by remember { mutableStateOf(false) }
    var viewAvatar by remember { mutableStateOf(false) }
    var askRemoveAvatar by remember { mutableStateOf(false) }
    val storyGroups = opener.stories?.state?.collectAsStateWithLifecycle()?.value?.groups.orEmpty()
    val storyGroup = storyGroups.firstOrNull { it.userId == userId }
    val copyLink = {
        clipboard.setText(androidx.compose.ui.text.AnnotatedString("$SITE_URL/profile/$userId"))
        scope.launch { snackbar.showSnackbar("Ссылка на профиль скопирована") }
    }
    if (viewAvatar) state.info?.avatar?.let { a -> avatarUrl(a)?.let { PhotoViewer(listOf(it), 0) { viewAvatar = false } } }
    if (askRemoveAvatar) {
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { askRemoveAvatar = false },
            title = { Text("Удалить фотографию профиля?") },
            text = { Text("Вместо неё будет аватар по умолчанию.") },
            confirmButton = { androidx.compose.material3.TextButton(onClick = { askRemoveAvatar = false; vm.removeAvatar() }) { Text("Удалить", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { androidx.compose.material3.TextButton(onClick = { askRemoveAvatar = false }) { Text("Отмена") } },
        )
    }
    avatarFile?.let { file ->
        AvatarEditor(file, busy = state.busy, onCancel = { avatarFile = null }) { upload ->
            vm.uploadAvatar(upload).also { if (it == null) avatarFile = null }
        }
    }
    if (avatarMenu) {
        androidx.compose.material3.ModalBottomSheet(onDismissRequest = { avatarMenu = false }) {
            fun act(f: () -> Unit) { avatarMenu = false; f() }
            IconMenuAction(LineIcons.MenuStory, "Новая история") { act(opener.newStory) }
            if (storyGroup != null) IconMenuAction(LineIcons.MenuWatch, "Смотреть историю") { act { opener.story(userId) } }
            if (state.info?.avatar?.isNotBlank() == true) IconMenuAction(LineIcons.MenuOpen, "Открыть фото") { act { viewAvatar = true } }
            IconMenuAction(LineIcons.MenuEdit, "Изменить фото") { act { picking = false; pick() } }
            // Аватар по умолчанию (/avatars/…) удалять нечего
            val path = state.info?.avatar.orEmpty()
            if (path.isNotBlank() && !path.startsWith("/avatars/")) IconMenuAction(LineIcons.MenuRemove, "Удалить фото", danger = true) { act { askRemoveAvatar = true } }
            androidx.compose.foundation.layout.Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }

    Scaffold(
        snackbarHost = { androidx.compose.material3.SnackbarHost(snackbar) },
        topBar = {
            TopAppBar(
                navigationIcon = { if (onBack != null) IconButton(onClick = onBack) { BackArrow() } },
                title = { Text(state.info?.login ?: "Профиль", fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis) },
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
                        story = storyGroup?.let { if (it.allSeen) StoryRing.Seen else StoryRing.New } ?: StoryRing.None,
                        onSubscribe = vm::toggleSubscribe,
                        onMessage = { onMessage(Peer(info.id, info.login, info.avatar)) },
                        onPeople = { tab -> onPeople(userId, tab) },
                        // Свой аватар — меню; чужой — история, если есть, иначе фото
                        onAvatar = {
                            when {
                                mine -> avatarMenu = true
                                storyGroup != null -> opener.story(userId)
                                else -> viewAvatar = true
                            }
                        },
                        onStatus = { opener.route("edit-profile") },
                        coverActions = {
                            // На обложке, как на сайте: карандаш (своя страница) и ⋯
                            if (mine) CoverButton(LineIcons.MenuEdit) { opener.route("edit-profile") }
                            Box {
                                CoverButton(LineIcons.DotsH) { if (mine) ownMenu = true else menu = true }
                                if (mine) {
                                    OwnProfileMenu(
                                        expanded = ownMenu,
                                        onDismiss = { ownMenu = false },
                                        onRoute = { ownMenu = false; opener.route(it) },
                                        onCover = { ownMenu = false; picking = true; pick() },
                                        onShare = { ownMenu = false; copyLink() },
                                        onArchive = { ownMenu = false; showArchive = true; archived.refresh() },
                                    )
                                } else {
                                    androidx.compose.material3.DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                        if (access?.canMessage != false && access?.blockedByMe != true) {
                                            androidx.compose.material3.DropdownMenuItem(text = { Text("Написать сообщение") }, onClick = { menu = false; onMessage(Peer(info.id, info.login, info.avatar)) })
                                        }
                                        androidx.compose.material3.DropdownMenuItem(text = { Text("Скопировать ссылку") }, onClick = { menu = false; copyLink() })
                                        if (access?.blockedByMe == true) {
                                            androidx.compose.material3.DropdownMenuItem(text = { Text("Разблокировать") }, onClick = {
                                                menu = false
                                                scope.launch {
                                                    apollo.mutation(ru.anidale.app.graphql.UnblockUserMutation(userId)).execute()
                                                    access = apollo.query(ru.anidale.app.graphql.ProfileAccessQuery(userId)).execute().data?.getProfileAccess
                                                }
                                            })
                                        } else if (access != null) {
                                            androidx.compose.material3.DropdownMenuItem(
                                                text = { Text("Заблокировать", color = MaterialTheme.colorScheme.error) },
                                                onClick = { menu = false; askBlock = true },
                                            )
                                        }
                                    }
                                }
                            }
                        },
                    )
                }
            }
            if (state.info != null) {
                item(key = "media") { MediaPreview(userId, mine) }
                if (showArchive) {
                    item(key = "archive") {
                        androidx.compose.material3.FilterChip(selected = true, onClick = { showArchive = false }, label = { Text("Архив записей · закрыть") })
                    }
                }
                item(key = "communities") { ProfileCommunities(userId) }
            }
        }
        // Своя страница: плавающая «Создать» — прячется при прокрутке вниз, возвращается при прокрутке вверх
        if (mine && state.info != null) CreateFab(fab.visible, Modifier.align(Alignment.BottomCenter), onClick = opener.create)
        }
    }
}

/** Поднять блок на by (аватар заходит на обложку) и не оставлять под ним пустоту, как оставил бы offset. */
private fun Modifier.pullUp(by: androidx.compose.ui.unit.Dp) = layout { measurable, constraints ->
    val p = measurable.measure(constraints)
    val d = by.roundToPx()
    layout(p.width, (p.height - d).coerceAtLeast(0)) { p.place(0, -d) }
}

/** Обводка аватара: есть непросмотренная история — цветная, просмотренная — серая. */
enum class StoryRing { None, New, Seen }

/** Круглая кнопка на обложке: тёмное стекло и белая иконка — читается на любой картинке. */
@Composable
private fun CoverButton(icon: androidx.compose.ui.graphics.vector.ImageVector, onClick: () -> Unit) {
    Box(
        Modifier.size(38.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.45f)).pressable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { LineIcon(icon, 22.dp, tint = Color.White) }
}

@Composable
private fun ProfileHeader(
    info: ProfileInfo,
    friend: FriendInfo?,
    mine: Boolean,
    busy: Boolean,
    error: String?,
    story: StoryRing,
    onSubscribe: () -> Unit,
    onMessage: () -> Unit,
    onPeople: (Int) -> Unit,
    onAvatar: () -> Unit,
    onStatus: () -> Unit,
    coverActions: @Composable () -> Unit,
) {
    Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest, tonalElevation = 1.dp) {
        Column {
            // Обложка: своя картинка или градиент в цветах сайта; справа сверху — кнопки
            Box(
                Modifier.fillMaxWidth().aspectRatio(2.2f)
                    .background(Brush.linearGradient(listOf(Color(0xFF6D3B1E), Color(0xFFA52A2A), Color(0xFFD98B4A)))),
            ) {
                coverUrl(info.cover)?.let {
                    AsyncImage(model = it, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
                }
                Row(Modifier.align(Alignment.TopEnd).padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) { coverActions() }
            }
            Column(Modifier.padding(horizontal = 16.dp).pullUp(48.dp)) {
                val ring = when (story) {
                    StoryRing.New -> Brush.linearGradient(listOf(Color(0xFFF58529), Color(0xFFDD2A7B), Color(0xFF8134AF)))
                    StoryRing.Seen -> androidx.compose.ui.graphics.SolidColor(Color(0xFFB0B0B0))
                    StoryRing.None -> androidx.compose.ui.graphics.SolidColor(MaterialTheme.colorScheme.surfaceContainerLowest)
                }
                Box(
                    Modifier.size(104.dp).clip(CircleShape).border(4.dp, ring, CircleShape).padding(if (story == StoryRing.None) 0.dp else 3.dp)
                        .clip(CircleShape).border(if (story == StoryRing.None) 4.dp else 0.dp, MaterialTheme.colorScheme.surfaceContainerLowest, CircleShape)
                        .clickable(enabled = !busy, onClick = onAvatar),
                    contentAlignment = Alignment.Center,
                ) {
                    Avatar(info.avatar, 104.dp)
                    if (busy) CircularProgressIndicator(Modifier.size(28.dp))
                }
                Text(info.login, fontWeight = FontWeight.Bold, fontSize = 24.sp, modifier = Modifier.padding(top = 8.dp))
                // Статус: свой пустой — ссылка «Добавить статус», чужой пустой — «Без статуса»
                when {
                    info.status.isNotBlank() -> Text(info.status, color = MaterialTheme.colorScheme.primary, fontSize = 14.sp, modifier = Modifier.padding(top = 4.dp))
                    mine -> Text("Добавить статус", color = MaterialTheme.colorScheme.primary, fontSize = 14.sp, modifier = Modifier.padding(top = 4.dp).clickable(onClick = onStatus))
                    else -> Text("Без статуса", fontSize = 14.sp, modifier = Modifier.padding(top = 4.dp).alpha(0.5f))
                }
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
                        val label = when (st) {
                            "FRIEND" -> "Удалить из друзей"
                            "SUBSCRIBED" -> "Отписаться"
                            else -> "Подписаться"
                        }
                        // Кнопки как на сайте: светлая подложка цвета сайта, текст акцентом
                        SoftButton("Написать сообщение", enabled = true, onClick = onMessage)
                        SoftButton(label, enabled = !busy, onClick = onSubscribe)
                    }
                    if (friend?.status == "SUBSCRIBER") {
                        Text("Подписан(а) на вас", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 4.dp))
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, fontSize = 13.sp, modifier = Modifier.padding(top = 6.dp)) }
            }
            // «Подробнее» — стрелка по центру карточки, по нажатию — сведения о человеке
            ProfileDetails(
                buildDetails(birthLabel(info.birthDate), info.city, info.work, info.education, info.website, info.about),
                mine,
                onEdit = onStatus,
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }
    }
}

@Composable
private fun SoftButton(text: String, enabled: Boolean, onClick: () -> Unit) {
    val accent = MaterialTheme.colorScheme.primary
    Text(
        text,
        color = accent,
        fontSize = 14.sp,
        fontWeight = FontWeight.SemiBold,
        maxLines = 1,
        modifier = Modifier.clip(RoundedCornerShape(10.dp)).background(accent.copy(alpha = 0.12f))
            .pressable(enabled = enabled, onClick = onClick).padding(horizontal = 14.dp, vertical = 9.dp),
    )
}

/** Раскрывающийся блок подробной информации: стрелка по центру, строки «подпись — значение». */
@Composable
private fun ProfileDetails(rows: List<DetailRow>, mine: Boolean, onEdit: () -> Unit, modifier: Modifier = Modifier) {
    if (rows.isEmpty() && !mine) return
    var open by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf(false) }
    val uri = androidx.compose.ui.platform.LocalUriHandler.current
    Column(modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
            Box(Modifier.size(36.dp).clip(CircleShape).pressable { open = !open }, contentAlignment = Alignment.Center) {
                LineIcon(LineIcons.ChevronDown, 24.dp, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.rotate(if (open) 180f else 0f))
            }
        }
        if (open) {
            rows.forEach { row ->
                Row(Modifier.padding(vertical = 4.dp)) {
                    Text(row.label, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.width(130.dp))
                    Text(
                        row.value,
                        fontSize = 14.sp,
                        color = if (row.link != null) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.weight(1f).clickable(enabled = row.link != null) { row.link?.let(uri::openUri) },
                    )
                }
            }
            if (rows.isEmpty()) Text("Вы ещё ничего не рассказали о себе.", fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (mine) {
                Text(
                    if (rows.isEmpty()) "Заполнить профиль" else "Изменить",
                    color = MaterialTheme.colorScheme.primary,
                    fontSize = 14.sp,
                    modifier = Modifier.padding(top = 6.dp).clickable(onClick = onEdit),
                )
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


/** Что лежит в блоке над стеной (как media-preview на сайте). */
private data class MediaPreviewData(
    val photos: List<ru.anidale.app.graphql.fragment.PhotoFields> = emptyList(),
    val videos: List<ru.anidale.app.graphql.fragment.UserVideoFields> = emptyList(),
    val anime: List<ru.anidale.app.graphql.fragment.AnimeCard> = emptyList(),
    val tracks: List<Track> = emptyList(),
    val photosCount: Int = 0,
    val videosCount: Int = 0,
    val animeCount: Int = 0,
)

/**
 * Блок над стеной, как на сайте (и во ВКонтакте): вкладки «Музыка», «Фото N», «Видео N», «Аниме N».
 * В каждой — несколько последних элементов (или «пока нет») и «Показать всё».
 */
@Composable
private fun MediaPreview(userId: Int, mine: Boolean) {
    val open = LocalOpener.current
    var data by remember(userId) { mutableStateOf<MediaPreviewData?>(null) }
    var chosen by androidx.compose.runtime.saveable.rememberSaveable(userId) { mutableStateOf<String?>(null) }
    var photo by remember { mutableStateOf<Int?>(null) }
    var video by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(userId) {
        val counts = apollo.query(ru.anidale.app.graphql.MediaCountsQuery(userId)).execute().data
        val photos = apollo.query(ru.anidale.app.graphql.PhotosQuery(userId, Optional.present(6), Optional.present(0))).execute().data?.getPhotos?.map { it.photoFields }.orEmpty()
        val videos = apollo.query(ru.anidale.app.graphql.VideosQuery(userId, Optional.present(4), Optional.present(0))).execute().data?.getVideos?.map { it.userVideoFields }.orEmpty()
        val anime = apollo.query(ru.anidale.app.graphql.AnimeListQuery(userId, Optional.Absent, Optional.present(6), Optional.present(0))).execute().data?.animeList?.map { it.release.animeCard }.orEmpty()
        val tracks = apollo.query(ru.anidale.app.graphql.MyMusicQuery(userId, 4, 1)).execute().data?.getMusic
            ?.map { m -> m.trackFields.let { Track(it.id ?: 0, it.title.orEmpty(), it.artist.orEmpty(), it.file.orEmpty()) } }.orEmpty()
        val a = counts?.animeListCounts
        data = MediaPreviewData(
            photos, videos, anime, tracks,
            photosCount = counts?.photosCount ?: photos.size,
            videosCount = counts?.videosCount ?: videos.size,
            animeCount = a?.let { it.watching + it.planned + it.completed + it.dropped } ?: anime.size,
        )
    }
    val d = data ?: MediaPreviewData()
    photo?.let { start -> PhotoViewer(d.photos.map { imageUrl(it.high.ifBlank { it.medium }) }, start) { photo = null } }
    video?.let { VideoViewer(it) { video = null } }
    // Открыта выбранная вкладка; по умолчанию — первая, где что-то есть (как pickPreviewTab на сайте)
    val tab = chosen?.takeIf { it != "music" || d.tracks.isNotEmpty() } ?: when {
        d.tracks.isNotEmpty() -> "music"
        d.photos.isNotEmpty() -> "photos"
        d.videos.isNotEmpty() -> "videos"
        d.anime.isNotEmpty() -> "anime"
        else -> "photos"
    }
    val tabs = listOfNotNull(
        if (d.tracks.isNotEmpty()) Triple("music", "Музыка", 0) else null,
        Triple("photos", "Фото", d.photosCount),
        Triple("videos", "Видео", d.videosCount),
        Triple("anime", "Аниме", d.animeCount),
    )
    Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest) {
        Column(Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(Modifier.horizontalScroll(androidx.compose.foundation.rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                tabs.forEach { (id, title, count) ->
                    val active = id == tab
                    Column(Modifier.clickable { chosen = id }, horizontalAlignment = Alignment.CenterHorizontally) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                            Text(title, fontWeight = if (active) FontWeight.Bold else FontWeight.Normal, color = if (active) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant)
                            if (count > 0) Text(compactCount(count), fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Box(Modifier.padding(top = 4.dp).height(2.dp).width(28.dp).background(if (active) MaterialTheme.colorScheme.primary else Color.Transparent))
                    }
                }
            }
            val empty = when (tab) {
                "music" -> d.tracks.isEmpty()
                "photos" -> d.photos.isEmpty()
                "videos" -> d.videos.isEmpty()
                else -> d.anime.isEmpty()
            }
            when {
                data == null -> Box(Modifier.fillMaxWidth().height(80.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(24.dp)) }
                empty -> Text(
                    when (tab) { "music" -> "Пока нет музыки"; "photos" -> "Пока нет фото"; "videos" -> "Пока нет видео"; else -> "Списки аниме пока пусты" },
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    fontSize = 14.sp,
                    modifier = Modifier.fillMaxWidth().padding(vertical = 16.dp),
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                )
                tab == "music" -> Column {
                    d.tracks.forEachIndexed { i, t ->
                        Row(
                            Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { MusicPlayer.play(d.tracks, i) }.padding(vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            TrackCover(t, 40.dp)
                            Column(Modifier.weight(1f)) {
                                Text(t.title.ifBlank { "Без названия" }, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp)
                                if (t.artist.isNotBlank()) Text(t.artist, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
                tab == "photos" -> MediaGrid(d.photos.size, 3, 1f) { i, m ->
                    val p = d.photos[i]
                    AsyncImage(imageUrl(p.small.ifBlank { p.medium }), null, m.clickable { photo = i }, contentScale = ContentScale.Crop)
                }
                tab == "videos" -> MediaGrid(d.videos.size, 2, 16f / 9f) { i, m ->
                    val v = d.videos[i]
                    Box(m.background(Brush.linearGradient(listOf(Color(0xFF2A1414), Color(0xFF111111)))).clickable { video = storageUrl(v.file) }) {
                        LineIcon(LineIcons.Play, 22.dp, tint = Color.White, modifier = Modifier.align(Alignment.Center))
                        Text(v.title.ifBlank { "Видео" }, color = Color.White, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.align(Alignment.BottomStart).padding(6.dp))
                    }
                }
                else -> MediaGrid(d.anime.size, 3, 2f / 3f) { i, m ->
                    val c = d.anime[i]
                    Box(m.clickable { open.route("release:${c.id}") }) { Poster(c.poster, c.title, Modifier.fillMaxSize()) }
                }
            }
            Text(
                "Показать всё",
                color = MaterialTheme.colorScheme.primary,
                fontWeight = FontWeight.SemiBold,
                fontSize = 14.sp,
                textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp))
                    .background(MaterialTheme.colorScheme.primary.copy(alpha = 0.08f))
                    .clickable {
                        when (tab) {
                            "music" -> open.route(if (mine) "music" else "music:$userId")
                            "photos" -> open.photos(userId)
                            "videos" -> open.videos(userId)
                            else -> open.animeLists(userId)
                        }
                    }.padding(vertical = 10.dp),
            )
        }
    }
}

/** Плитки по columns в ряд с соотношением сторон aspect. */
@Composable
private fun MediaGrid(count: Int, columns: Int, aspect: Float, cell: @Composable (Int, Modifier) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        (0 until count).chunked(columns).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                row.forEach { i -> Box(Modifier.weight(1f)) { cell(i, Modifier.fillMaxWidth().aspectRatio(aspect).clip(RoundedCornerShape(8.dp))) } }
                repeat(columns - row.size) { Spacer(Modifier.weight(1f)) }
            }
        }
    }
}

/** Сообщества человека — строкой под блоком медиа. */
@Composable
private fun ProfileCommunities(userId: Int) {
    val open = LocalOpener.current
    var counts by remember { mutableStateOf<ru.anidale.app.graphql.MediaCountsQuery.Data?>(null) }
    LaunchedEffect(userId) { counts = apollo.query(ru.anidale.app.graphql.MediaCountsQuery(userId)).execute().data }
    val c = counts?.getUserCommunities ?: return
    if (c.total == 0) return
    Column(Modifier.fillMaxWidth()) {
        Text("Сообщества · ${c.total}", fontWeight = FontWeight.Bold, modifier = Modifier.padding(top = 2.dp, bottom = 4.dp))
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

/** Меню ⋯ своей страницы, как во ВКонтакте: тёмная карточка со скруглением и иконками сайта. */
@Composable
private fun OwnProfileMenu(expanded: Boolean, onDismiss: () -> Unit, onRoute: (String) -> Unit, onCover: () -> Unit, onShare: () -> Unit, onArchive: () -> Unit) {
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
        item("Изменить обложку", "add_photo", onCover)
        item("Настройки", "settings") { onRoute("settings") }
        item("Поделиться профилем", "share", onShare)
        androidx.compose.material3.HorizontalDivider(Modifier.padding(vertical = 4.dp, horizontal = 16.dp), color = c.outlineVariant)
        item("Архив записей", "archive", onArchive)
        item("Закладки", "bookmark") { onRoute("bookmarks") }
        item("Списки аниме", "note") { onRoute("lists") }
        item("Сервисы", "menu") { onRoute("services") }
    }
}
