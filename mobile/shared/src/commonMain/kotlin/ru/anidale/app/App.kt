package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import coil3.compose.setSingletonImageLoaderFactory
import kotlinx.serialization.Serializable

// Цвета сайта: тёплый красно-коричневый акцент, как на обложке профиля. Палитра задана целиком —
// иначе Material достраивает недостающие цвета сам (сиреневые подложки и фон)
private val Accent = Color(0xFFB2452F)
private val LightColors = lightColorScheme(
    primary = Accent,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFF6DED8),
    onPrimaryContainer = Color(0xFF3B0D04),
    secondary = Color(0xFFE7925A),
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFF6DED8),
    onSecondaryContainer = Color(0xFF3B0D04),
    background = Color(0xFFFFFBFA),
    onBackground = Color(0xFF221A18),
    surface = Color(0xFFFFFBFA),
    onSurface = Color(0xFF221A18),
    surfaceVariant = Color(0xFFF1E9E7),
    onSurfaceVariant = Color(0xFF6B5E5B),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFFBF5F3),
    surfaceContainer = Color(0xFFF7F1EF),
    surfaceContainerHigh = Color(0xFFF1EBE9),
    surfaceContainerHighest = Color(0xFFEBE4E2),
    inverseSurface = Color(0xFF382F2D),
    inverseOnSurface = Color(0xFFFBEEEB),
    outline = Color(0xFF9C8D8A),
    outlineVariant = Color(0xFFDCCFCC),
)
private val DarkColors = darkColorScheme(
    primary = Color(0xFFFFB4A3),
    onPrimary = Color(0xFF5C1A0E),
    primaryContainer = Color(0xFF7A2E20),
    onPrimaryContainer = Color(0xFFFFDAD2),
    secondary = Color(0xFFE7925A),
    secondaryContainer = Color(0xFF5C2A20),
    onSecondaryContainer = Color(0xFFFFDAD2),
    background = Color(0xFF181212),
    onBackground = Color(0xFFEDE0DD),
    surface = Color(0xFF181212),
    onSurface = Color(0xFFEDE0DD),
    surfaceVariant = Color(0xFF2C2321),
    onSurfaceVariant = Color(0xFFC9BBB8),
    surfaceContainerLowest = Color(0xFF120D0C),
    surfaceContainerLow = Color(0xFF1E1716),
    surfaceContainer = Color(0xFF221B1A),
    surfaceContainerHigh = Color(0xFF2C2524),
    surfaceContainerHighest = Color(0xFF372F2E),
    inverseSurface = Color(0xFFEDE0DD),
    inverseOnSurface = Color(0xFF382F2D),
    outline = Color(0xFF948683),
    outlineVariant = Color(0xFF4A3F3D),
)


// ---------- Экраны поверх вкладок ----------

@Serializable private data object MainRoute

@Serializable private data class ChatRoute(val id: Int, val login: String, val avatar: String)

@Serializable private data object NewChatRoute

@Serializable private data class CommentsRoute(val postId: Int, val count: Int)

@Serializable private data object CreatePostRoute

@Serializable private data class ProfileRoute(val id: Int)

@Serializable private data class PeopleRoute(val id: Int, val tab: Int)

@Serializable private data class ReleaseRoute(val id: Int)

@Serializable private data class WatchRoute(val releaseId: Int, val episodeId: Int? = null)

@Serializable private data class AnimeCatalogRoute(val genreId: Int? = null, val genreName: String? = null, val franchise: String? = null)

@Serializable private data class AnimeListsRoute(val userId: Int)

@Serializable private data object NotificationsRoute

@Serializable private data object NotificationSettingsRoute

/** Нижние вкладки — как на сайте. */
private enum class Tab(val title: String, val icon: String) {
    Feed("Лента", "▤"),
    Anime("Аниме", "◉"),
    Messenger("Мессенджер", "✉"),
    Music("Музыка", "♪"),
    Services("Сервисы", "▦"),
}

@Composable
fun App() {
    // Картинки грузятся тем же HTTP-клиентом, что и API (с cookie сессии)
    setSingletonImageLoaderFactory { context -> platformImageLoader(context) }
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) DarkColors else LightColors) {
        Surface(Modifier.fillMaxSize()) {
            val session: SessionViewModel = viewModel { SessionViewModel() }
            val state by session.state.collectAsStateWithLifecycle()
            when (val s = state) {
                SessionState.Checking -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                is SessionState.Guest -> Box(
                    Modifier.fillMaxSize().safeDrawingPadding().imePadding(),
                    contentAlignment = Alignment.Center,
                ) { AuthScreen(s, session) }
                is SessionState.SignedIn -> SignedIn(s.me) {
                    MusicPlayer.stop()
                    session.logout()
                }
            }
        }
    }
}

/** Вошли: сокет событий включён; вкладки и экраны поверх них (чат, комментарии, новая запись). */
@Composable
private fun SignedIn(me: Me, onLogout: () -> Unit) {
    DisposableEffect(me.id) {
        Realtime.start()
        onDispose { Realtime.stop() }
    }
    // Общие для вкладок и экранов поверх: лента (новая запись встаёт сверху), диалоги (счётчик на вкладке)
    val feed: FeedViewModel = viewModel { FeedViewModel() }
    val conversations: ConversationsViewModel = viewModel { ConversationsViewModel() }
    val notifications: NotificationsViewModel = viewModel { NotificationsViewModel() }
    val notify by notifications.state.collectAsStateWithLifecycle()
    RequestNotificationPermission()
    // Новое сообщение, пока приложение свёрнуто, — в шторку (кроме своих и приглушённых диалогов)
    LaunchedEffect(me.id) {
        Realtime.events.collect { e ->
            if (e.type != "newMessage" || appInForeground()) return@collect
            val m = parseWsMessage(e.data) ?: return@collect
            if (m.senderId == me.id) return@collect
            val row = conversations.state.value.rows.firstOrNull { it.peer.id == m.senderId }
            if (row?.muted == true) return@collect
            showSystemNotification(1_000_000 + m.senderId, row?.peer?.login ?: "Новое сообщение", m.label())
        }
    }
    val nav = rememberNavController()
    val openNotification: (AppNotification) -> Unit = { n ->
        when {
            n.type == "episode" && n.releaseId != null -> nav.navigate(ReleaseRoute(n.releaseId))
            n.postId != null && !n.type.startsWith("community_") -> nav.navigate(CommentsRoute(n.postId, 0))
            else -> nav.navigate(ProfileRoute(n.actorId))
        }
    }
    NavHost(nav, startDestination = MainRoute) {
        composable<MainRoute> {
            MainTabs(
                me = me,
                feed = feed,
                conversations = conversations,
                onOpenChat = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) },
                onNewChat = { nav.navigate(NewChatRoute) },
                onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) },
                onCreatePost = { nav.navigate(CreatePostRoute) },
                onProfile = { nav.navigate(ProfileRoute(it)) },
                onPeople = { id, tab -> nav.navigate(PeopleRoute(id, tab)) },
                onMessage = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) },
                onRelease = { nav.navigate(ReleaseRoute(it)) },
                onCatalog = { nav.navigate(AnimeCatalogRoute(it.genreId, it.genreName, it.franchise)) },
                onWatch = { r, e -> nav.navigate(WatchRoute(r, e)) },
                onAnimeLists = { nav.navigate(AnimeListsRoute(me.id)) },
                unreadNotifications = notify.unread,
                onNotifications = { nav.navigate(NotificationsRoute) },
                onLogout = onLogout,
            )
        }
        composable<NotificationsRoute> {
            NotificationsScreen(
                notifications,
                onBack = { nav.popBackStack() },
                onOpen = openNotification,
                onProfile = { nav.navigate(ProfileRoute(it)) },
                onSettings = { nav.navigate(NotificationSettingsRoute) },
            )
        }
        composable<NotificationSettingsRoute> { NotificationSettingsScreen(onBack = { nav.popBackStack() }) }
        composable<ReleaseRoute> { entry ->
            val r = entry.toRoute<ReleaseRoute>()
            ReleaseScreen(
                r.id,
                onBack = { nav.popBackStack() },
                onWatch = { rel, ep -> nav.navigate(WatchRoute(rel, ep)) },
                onRelease = { nav.navigate(ReleaseRoute(it)) },
                onGenre = { nav.navigate(AnimeCatalogRoute(it.genreId, it.genreName, it.franchise)) },
            )
        }
        composable<WatchRoute> { entry ->
            val r = entry.toRoute<WatchRoute>()
            WatchScreen(me, r.releaseId, r.episodeId, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<AnimeCatalogRoute> { entry ->
            val r = entry.toRoute<AnimeCatalogRoute>()
            AnimeCatalogScreen(
                CatalogFilter(genreId = r.genreId, genreName = r.genreName, franchise = r.franchise),
                onBack = { nav.popBackStack() },
                onRelease = { nav.navigate(ReleaseRoute(it)) },
            )
        }
        composable<AnimeListsRoute> { entry ->
            val r = entry.toRoute<AnimeListsRoute>()
            AnimeListsScreen(r.userId, onBack = { nav.popBackStack() }, onRelease = { nav.navigate(ReleaseRoute(it)) })
        }
        composable<ChatRoute> { entry ->
            val r = entry.toRoute<ChatRoute>()
            ChatScreen(me, Peer(r.id, r.login, r.avatar), onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<NewChatRoute> {
            NewChatScreen(
                me,
                // Из поиска сразу в чат; «назад» из чата — к вкладкам, не к поиску
                onOpen = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) { popUpTo(MainRoute) } },
                onBack = { nav.popBackStack() },
            )
        }
        composable<CommentsRoute> { entry ->
            val r = entry.toRoute<CommentsRoute>()
            CommentsScreen(
                me,
                postId = r.postId,
                initialCount = r.count,
                onBack = { nav.popBackStack() },
                onCount = { feed.setCommentsCount(r.postId, it) },
            )
        }
        composable<ProfileRoute> { entry ->
            val r = entry.toRoute<ProfileRoute>()
            ProfileScreen(
                me,
                userId = r.id,
                onBack = { nav.popBackStack() },
                onMessage = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) },
                onPeople = { id, tab -> nav.navigate(PeopleRoute(id, tab)) },
                onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) },
                onProfile = { nav.navigate(ProfileRoute(it)) },
            )
        }
        composable<PeopleRoute> { entry ->
            val r = entry.toRoute<PeopleRoute>()
            PeopleScreen(r.id, r.tab, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<CreatePostRoute> {
            CreatePostScreen(
                me,
                onBack = { nav.popBackStack() },
                onPublished = { post ->
                    feed.prepend(post)
                    nav.popBackStack()
                },
            )
        }
    }
}

@Composable
private fun MainTabs(
    me: Me,
    feed: FeedViewModel,
    conversations: ConversationsViewModel,
    onOpenChat: (Peer) -> Unit,
    onNewChat: () -> Unit,
    onComments: (FeedPost) -> Unit,
    onCreatePost: () -> Unit,
    onProfile: (Int) -> Unit,
    onPeople: (Int, Int) -> Unit,
    onMessage: (Peer) -> Unit,
    onRelease: (Int) -> Unit,
    onCatalog: (CatalogFilter) -> Unit,
    onWatch: (Int, Int?) -> Unit,
    onAnimeLists: () -> Unit,
    unreadNotifications: Int,
    onNotifications: () -> Unit,
    onLogout: () -> Unit,
) {
    var tab by rememberSaveable { mutableStateOf(Tab.Feed) }
    val chats by conversations.state.collectAsStateWithLifecycle()
    // Непрочитанные во всех диалогах, кроме приглушённых, — как счётчик на сайте
    val unread = chats.rows.filter { !it.muted }.sumOf { it.unread }
    Column(Modifier.fillMaxSize()) {
        // Нижняя панель сама отступает от системной полосы навигации — экраны над ней её не учитывают
        Box(Modifier.weight(1f).fillMaxWidth().consumeWindowInsets(WindowInsets.navigationBars)) {
            when (tab) {
                Tab.Feed -> FeedScreen(me, feed, onComments = onComments, onCreate = onCreatePost, onProfile = onProfile, unread = unreadNotifications, onNotifications = onNotifications)
                Tab.Anime -> AnimeScreen(me, onRelease = onRelease, onCatalog = onCatalog, onWatch = onWatch, onLists = onAnimeLists)
                Tab.Messenger -> ConversationsScreen(me, conversations, onOpen = onOpenChat, onNewChat = onNewChat, onLogout = onLogout)
                Tab.Music -> MusicScreen(me)
                Tab.Services -> ServicesScreen(me, onProfile = { onProfile(me.id) }, onFriends = { onPeople(me.id, 0) }, onLogout = onLogout)
            }
        }
        // Что играет — над вкладками, как плеер внизу сайта
        MiniPlayer()
        NavigationBar {
            Tab.entries.forEach { t ->
                NavigationBarItem(
                    selected = tab == t,
                    onClick = { tab = t },
                    icon = {
                        if (t == Tab.Messenger && unread > 0) {
                            BadgedBox(badge = { Badge { Text(if (unread > 99) "99+" else unread.toString()) } }) { Text(t.icon, fontSize = 20.sp) }
                        } else {
                            Text(t.icon, fontSize = 20.sp)
                        }
                    },
                    label = { Text(t.title, fontSize = 11.sp, maxLines = 1) },
                )
            }
        }
    }
}

/** Раздел, которого в приложении ещё нет: пояснение и ссылка на сайт. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SoonScreen(title: String, text: String, url: String) {
    val uri = LocalUriHandler.current
    Scaffold(topBar = { TopAppBar(title = { Text(title, fontWeight = FontWeight.Bold) }) }) { padding ->
        Column(
            Modifier.fillMaxSize().padding(padding).padding(32.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text("Скоро в приложении", fontWeight = FontWeight.Bold, fontSize = 20.sp)
            Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Button(onClick = { uri.openUri(url) }) { Text("Открыть на сайте") }
        }
    }
}

/** «Сервисы» — как шторка на сайте: остальные разделы и выход. Пока они открываются на сайте. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ServicesScreen(me: Me, onProfile: () -> Unit, onFriends: () -> Unit, onLogout: () -> Unit) {
    val uri = LocalUriHandler.current
    val items = buildList {
        add("Сообщества" to "$SITE_URL/communities")
        add("Закладки" to "$SITE_URL/bookmarks")
        if (me.isAdmin) add("Админка" to "$SITE_URL/admin/anime")
        add("Настройки" to "$SITE_URL/settings")
    }
    Scaffold(topBar = { TopAppBar(title = { Text("Сервисы", fontWeight = FontWeight.Bold) }) }) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(48.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primaryContainer),
                    contentAlignment = Alignment.Center,
                ) { Text(me.login.take(1).uppercase(), fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onPrimaryContainer) }
                Column(Modifier.padding(start = 12.dp)) {
                    Text(me.login, fontWeight = FontWeight.SemiBold)
                    Text(me.email, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (!me.isActivated) {
                Text(
                    "Почта не подтверждена: читать можно, а писать посты и комментарии — после подтверждения по ссылке из письма.",
                    fontSize = 13.sp,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(horizontal = 16.dp),
                )
            }
            HorizontalDivider(Modifier.padding(vertical = 8.dp))
            // Уже в приложении
            MenuAction("Мой профиль", action = onProfile)
            MenuAction("Друзья и подписчики", action = onFriends)
            items.forEach { (title, url) ->
                Row(
                    Modifier.fillMaxWidth().clickable { uri.openUri(url) }.padding(horizontal = 24.dp, vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(title, fontSize = 16.sp, modifier = Modifier.weight(1f))
                    Text("на сайте ↗", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            HorizontalDivider(Modifier.padding(vertical = 8.dp))
            MenuAction("Выйти", danger = true, action = onLogout)
        }
    }
}
