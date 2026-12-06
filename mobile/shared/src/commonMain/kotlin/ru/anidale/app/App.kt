package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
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
import androidx.compose.foundation.layout.Spacer
import androidx.compose.runtime.remember
import androidx.compose.runtime.CompositionLocalProvider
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
import ru.anidale.app.resources.Res
import ru.anidale.app.resources.carlito_bold
import ru.anidale.app.resources.carlito_regular
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import coil3.compose.setSingletonImageLoaderFactory
import kotlinx.serialization.Serializable

// Цвета сайта (client/src/app/themes.ts): серый фон, белые карточки, акцент #a52a2a. Палитра задана
// целиком — иначе Material достраивает недостающие цвета сам (сиреневые подложки и фон)
private val Accent = Color(0xFFA52A2A)
private val LightColors = lightColorScheme(
    primary = Accent,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFF4E5E5),
    onPrimaryContainer = Color(0xFF5C1414),
    secondary = Accent,
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFF4E5E5),
    onSecondaryContainer = Color(0xFF5C1414),
    tertiary = Accent,
    background = Color(0xFFEBEBEB),
    onBackground = Color.Black,
    surface = Color(0xFFEBEBEB),
    onSurface = Color.Black,
    surfaceVariant = Color(0xFFEBEBEB),
    onSurfaceVariant = Color(0xFF6B7280),
    surfaceTint = Color.Transparent,
    surfaceContainerLowest = Color.White,
    surfaceContainerLow = Color.White,
    surfaceContainer = Color.White,
    surfaceContainerHigh = Color.White,
    surfaceContainerHighest = Color(0xFFEBEBEB),
    inverseSurface = Color(0xFF18181B),
    inverseOnSurface = Color.White,
    outline = Color(0x33000000),
    outlineVariant = Color(0x1F000000),
    error = Color(0xFFDC2626),
)
private val DarkColors = darkColorScheme(
    primary = Color(0xFFC0443E),
    onPrimary = Color.White,
    primaryContainer = Color(0xFF3A1A1A),
    onPrimaryContainer = Color(0xFFF0C8C6),
    secondary = Color(0xFFC0443E),
    onSecondary = Color.White,
    secondaryContainer = Color(0xFF3A1A1A),
    onSecondaryContainer = Color(0xFFF0C8C6),
    tertiary = Color(0xFFC0443E),
    background = Color(0xFF0A0A0A),
    onBackground = Color(0xFFAAAAAA),
    surface = Color(0xFF0A0A0A),
    onSurface = Color(0xFFAAAAAA),
    surfaceVariant = Color(0xFF0A0A0A),
    onSurfaceVariant = Color(0xFF8A8A8A),
    surfaceTint = Color.Transparent,
    surfaceContainerLowest = Color(0xFF1E1E1E),
    surfaceContainerLow = Color(0xFF1E1E1E),
    surfaceContainer = Color(0xFF1E1E1E),
    surfaceContainerHigh = Color(0xFF1E1E1E),
    surfaceContainerHighest = Color(0xFF0A0A0A),
    inverseSurface = Color(0xFFE4E4E7),
    inverseOnSurface = Color(0xFF18181B),
    outline = Color(0x33FFFFFF),
    outlineVariant = Color(0x1AFFFFFF),
    error = Color(0xFFFF6B6B),
)


/** Шрифт сайта: Calibri, а где его нет — Carlito с теми же размерами букв (как на сайте, fonts.css). */
@Composable
private fun siteTypography(): androidx.compose.material3.Typography {
    val regular = org.jetbrains.compose.resources.Font(Res.font.carlito_regular, androidx.compose.ui.text.font.FontWeight.Normal)
    val bold = org.jetbrains.compose.resources.Font(Res.font.carlito_bold, androidx.compose.ui.text.font.FontWeight.Bold)
    val semi = org.jetbrains.compose.resources.Font(Res.font.carlito_bold, androidx.compose.ui.text.font.FontWeight.SemiBold)
    val medium = org.jetbrains.compose.resources.Font(Res.font.carlito_bold, androidx.compose.ui.text.font.FontWeight.Medium)
    val family = androidx.compose.ui.text.font.FontFamily(regular, medium, semi, bold)
    val t = androidx.compose.material3.Typography()
    fun androidx.compose.ui.text.TextStyle.site() = copy(fontFamily = family)
    return t.copy(
        displayLarge = t.displayLarge.site(), displayMedium = t.displayMedium.site(), displaySmall = t.displaySmall.site(),
        headlineLarge = t.headlineLarge.site(), headlineMedium = t.headlineMedium.site(), headlineSmall = t.headlineSmall.site(),
        titleLarge = t.titleLarge.site(), titleMedium = t.titleMedium.site(), titleSmall = t.titleSmall.site(),
        bodyLarge = t.bodyLarge.site(), bodyMedium = t.bodyMedium.site(), bodySmall = t.bodySmall.site(),
        labelLarge = t.labelLarge.site(), labelMedium = t.labelMedium.site(), labelSmall = t.labelSmall.site(),
    )
}

// ---------- Экраны поверх вкладок ----------

@Serializable private data object MainRoute

@Serializable private data class ChatRoute(val id: Int, val login: String, val avatar: String)

@Serializable private data object NewChatRoute

@Serializable private data class CommentsRoute(val postId: Int, val count: Int)

@Serializable private data class CreatePostRoute(val start: String = "")

@Serializable private data class ProfileRoute(val id: Int)

@Serializable private data class PeopleRoute(val id: Int, val tab: Int)

@Serializable private data class ReleaseRoute(val id: Int)

@Serializable private data class WatchRoute(val releaseId: Int, val episodeId: Int? = null, val party: String? = null)

@Serializable private data class AnimeCatalogRoute(val genreId: Int? = null, val genreName: String? = null, val franchise: String? = null)

@Serializable private data class AnimeListsRoute(val userId: Int)

@Serializable private data object NotificationsRoute

@Serializable private data object NotificationSettingsRoute

@Serializable private data object CommunitiesRoute

@Serializable private data class CommunityRoute(val id: Int)

@Serializable private data object CreateCommunityRoute

@Serializable private data class EditCommunityRoute(val id: Int)

@Serializable private data class TopicRoute(val id: Int)

@Serializable private data class SuggestedRoute(val id: Int)

@Serializable private data class RequestsRoute(val id: Int)

@Serializable private data class CommunityPostRoute(val communityId: Int, val publish: Boolean)

@Serializable private data class ArticleRoute(val id: Int)

@Serializable private data class ArticleEditorRoute(val id: Int? = null, val communityId: Int? = null)

@Serializable private data object BookmarksRoute

@Serializable private data object SettingsRoute

@Serializable private data class SettingsPageRoute(val page: String)

@Serializable private data object SearchRoute

@Serializable private data object ReportsRoute

@Serializable private data object AnimeAdminRoute

@Serializable private data class AnimeAdminReleaseRoute(val id: Int? = null)

@Serializable private data object AnimeScheduleRoute

@Serializable private data object ServicesRoute

@Serializable private data object MusicRoute

@Serializable private data class UserMusicRoute(val userId: Int)

@Serializable private data object AnimeHomeRoute

@Serializable private data class VideoFeedRoute(val clips: Boolean)

@Serializable private data class TagRoute(val tag: String)

@Serializable private data class PostRoute(val id: Int)

@Serializable private data class PhotosRoute(val userId: Int)

@Serializable private data class VideosRoute(val userId: Int? = null)

/** Нижние вкладки — как на сайте. */
/** Иконки — те же файлы, что в нижней панели сайта (client/public/icons). */
private enum class Tab(val title: String, val icon: String) {
    Home("Главная", "feed"),
    Video("Видео", "video"),
    Messenger("Сообщения", "chat"),
    Search("Поиск", "search"),
    Services("Сервисы", "menu"),
    Profile("Профиль", "profile"),
}

@Composable
fun App() {
    // Картинки грузятся тем же HTTP-клиентом, что и API (с cookie сессии)
    setSingletonImageLoaderFactory { context -> platformImageLoader(context) }
    val dark = isDarkTheme()
    SystemBarsTheme(dark)
    MaterialTheme(colorScheme = if (dark) DarkColors else LightColors, typography = siteTypography()) {
        Surface(Modifier.fillMaxSize()) {
            val session: SessionViewModel = viewModel { SessionViewModel() }
            val state by session.state.collectAsStateWithLifecycle()
            // Ссылка из письма (подтверждение почты, новый пароль) — и до входа, и после
            val link by Push.opened.collectAsStateWithLifecycle()
            link?.takeIf { it["kind"] == "link" }?.let { d ->
                EmailLinkDialog(d["path"].orEmpty(), d["token"].orEmpty()) { verified ->
                    Push.consumed()
                    if (verified) session.reload()
                }
            }
            when (val s = state) {
                SessionState.Checking -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                is SessionState.Guest -> Box(
                    Modifier.fillMaxSize().safeDrawingPadding().imePadding(),
                    contentAlignment = Alignment.Center,
                ) { AuthScreen(s, session) }
                is SessionState.SignedIn -> SignedIn(s.me) {
                    MusicPlayer.stop()
                    Push.unregister()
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
            showSystemNotification(
                1_000_000 + m.senderId,
                row?.peer?.login ?: "Новое сообщение",
                m.label(),
                mapOf("kind" to "message", "peerId" to m.senderId.toString(), "login" to row?.peer?.login.orEmpty(), "avatar" to row?.peer?.avatar.orEmpty()),
            )
        }
    }
    val stories: StoriesViewModel = viewModel { StoriesViewModel() }
    var storyGroup by remember { mutableStateOf<Int?>(null) }
    var addStory by remember { mutableStateOf(false) }
    val nav = rememberNavController()
    storyGroup?.let { g ->
        StoryViewer(me, stories, g, onAdd = { storyGroup = null; addStory = true }, onProfile = { nav.navigate(ProfileRoute(it)) }, onClose = { storyGroup = null })
    }
    if (addStory) AddStoryDialog(me, stories) { addStory = false }
    val openNotification: (AppNotification) -> Unit = { n ->
        when {
            n.type == "episode" && n.releaseId != null -> nav.navigate(ReleaseRoute(n.releaseId))
            n.type == "community_request" && n.communityId != null -> nav.navigate(RequestsRoute(n.communityId))
            n.type == "community_suggest" && n.communityId != null -> nav.navigate(SuggestedRoute(n.communityId))
            n.type.startsWith("community_") && n.communityId != null -> nav.navigate(CommunityRoute(n.communityId))
            n.postId != null && n.type in setOf("comment", "reply") -> nav.navigate(CommentsRoute(n.postId, 0))
            n.postId != null -> nav.navigate(PostRoute(n.postId))
            else -> nav.navigate(ProfileRoute(n.actorId))
        }
    }
    val openRoute: (String) -> Unit = { route ->
        when (route) {
            "communities" -> nav.navigate(CommunitiesRoute)
            "bookmarks" -> nav.navigate(BookmarksRoute)
            "settings" -> nav.navigate(SettingsRoute)
            "edit-profile" -> nav.navigate(SettingsPageRoute(SettingsPage.Profile.name))
            "lists" -> nav.navigate(AnimeListsRoute(me.id))
            "videos" -> nav.navigate(VideosRoute(null))
            "search" -> nav.navigate(SearchRoute)
            "reports" -> nav.navigate(ReportsRoute)
            "admin" -> nav.navigate(AnimeAdminRoute)
            "article" -> nav.navigate(ArticleEditorRoute())
            "schedule" -> nav.navigate(AnimeScheduleRoute)
            "services" -> nav.navigate(ServicesRoute)
            "music" -> nav.navigate(MusicRoute)
            "anime" -> nav.navigate(AnimeHomeRoute)
            "clips" -> nav.navigate(VideoFeedRoute(true))
            "videos-feed" -> nav.navigate(VideoFeedRoute(false))
            // С id: «release:123» — релиз аниме, «music:5» — музыка человека (блок медиа в профиле)
            else -> {
                val id = route.substringAfter(':').toIntOrNull()
                when {
                    id == null -> Unit
                    route.startsWith("release:") -> nav.navigate(ReleaseRoute(id))
                    route.startsWith("music:") -> nav.navigate(UserMusicRoute(id))
                }
            }
        }
    }
    var createSheet by remember { mutableStateOf(false) }
    val opener = remember(nav) {
        Opener(
            community = { nav.navigate(CommunityRoute(it)) },
            article = { nav.navigate(ArticleRoute(it)) },
            tag = { nav.navigate(TagRoute(it)) },
            profile = { nav.navigate(ProfileRoute(it)) },
            post = { nav.navigate(PostRoute(it)) },
            photos = { nav.navigate(PhotosRoute(it)) },
            videos = { nav.navigate(VideosRoute(it)) },
            animeLists = { nav.navigate(AnimeListsRoute(it)) },
            newPost = { nav.navigate(CreatePostRoute()) },
            create = { createSheet = true },
            route = { openRoute(it) },
            stories = stories,
            story = { uid -> stories.state.value.groups.indexOfFirst { it.userId == uid }.takeIf { it >= 0 }?.let { storyGroup = it } },
            newStory = { addStory = true },
        )
    }
    if (createSheet) {
        CreateSheet(onDismiss = { createSheet = false }) { k ->
            when (k) {
                CreateKind.Story -> addStory = true
                CreateKind.Post -> nav.navigate(CreatePostRoute())
                CreateKind.Article -> nav.navigate(ArticleEditorRoute())
                CreateKind.Poll -> nav.navigate(CreatePostRoute("poll"))
                CreateKind.Photo -> nav.navigate(CreatePostRoute("photo"))
                CreateKind.Clip -> nav.navigate(CreatePostRoute("clip"))
                CreateKind.Video -> nav.navigate(VideosRoute(me.id))
            }
        }
    }
    // Push: токен телефона — серверу; нажатое уведомление — на нужный экран
    LaunchedEffect(me.id) { Push.register() }
    val pushed by Push.opened.collectAsStateWithLifecycle()
    LaunchedEffect(pushed) {
        val d = pushed ?: return@LaunchedEffect
        if (d["kind"] == "link") return@LaunchedEffect
        Push.consumed()
        when (d["kind"]) {
            "message" -> d["peerId"]?.toIntOrNull()?.let { nav.navigate(ChatRoute(it, d["login"].orEmpty(), d["avatar"].orEmpty())) }
            "notification" -> openNotification(notificationFromData(d))
            // Ссылка на сайт: серия (в том числе приглашение в комнату) или релиз
            "watch" -> d["releaseId"]?.toIntOrNull()?.let { nav.navigate(WatchRoute(it, d["episodeId"]?.toIntOrNull(), d["party"])) }
            "release" -> d["releaseId"]?.toIntOrNull()?.let { nav.navigate(ReleaseRoute(it)) }
        }
    }
    CompositionLocalProvider(LocalOpener provides opener, LocalMeId provides me.id) {
    NavHost(nav, startDestination = MainRoute) {
        composable<MainRoute> {
            MainTabs(
                me = me,
                feed = feed,
                conversations = conversations,
                onOpenChat = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) },
                onNewChat = { nav.navigate(NewChatRoute) },
                onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) },
                onCreatePost = { nav.navigate(CreatePostRoute()) },
                onProfile = { nav.navigate(ProfileRoute(it)) },
                onPeople = { id, tab -> nav.navigate(PeopleRoute(id, tab)) },
                onMessage = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) },
                onRelease = { nav.navigate(ReleaseRoute(it)) },
                onCatalog = { nav.navigate(AnimeCatalogRoute(it.genreId, it.genreName, it.franchise)) },
                onWatch = { r, e -> nav.navigate(WatchRoute(r, e)) },
                onAnimeLists = { nav.navigate(AnimeListsRoute(me.id)) },
                unreadNotifications = notify.unread,
                onNotifications = { nav.navigate(NotificationsRoute) },
                feedHeader = { storiesRow(me, stories, onOpen = { storyGroup = it }, onAdd = { addStory = true }) },
                onServices = openRoute,
                onLogout = onLogout,
            )
        }
        composable<AnimeAdminRoute> {
            AnimeAdminScreen(onBack = { nav.popBackStack() }, onRelease = { nav.navigate(AnimeAdminReleaseRoute(it)) }, onReports = { nav.navigate(ReportsRoute) })
        }
        composable<AnimeAdminReleaseRoute> { entry ->
            AnimeAdminReleaseScreen(
                entry.toRoute<AnimeAdminReleaseRoute>().id,
                onBack = { nav.popBackStack() },
                onSaved = { nav.navigate(AnimeAdminReleaseRoute(it)) { popUpTo<AnimeAdminReleaseRoute> { inclusive = true } } },
            )
        }
        composable<ServicesRoute> {
            ServicesScreen(
                me,
                onProfile = { nav.navigate(ProfileRoute(me.id)) },
                onFriends = { nav.navigate(PeopleRoute(me.id, 0)) },
                onOpen = { route ->
                    when (route) {
                        "communities" -> nav.navigate(CommunitiesRoute)
                        "bookmarks" -> nav.navigate(BookmarksRoute)
                        "settings" -> nav.navigate(SettingsRoute)
                        "lists" -> nav.navigate(AnimeListsRoute(me.id))
                        "videos" -> nav.navigate(VideosRoute(null))
                        "search" -> nav.navigate(SearchRoute)
                        "reports" -> nav.navigate(ReportsRoute)
                        "admin" -> nav.navigate(AnimeAdminRoute)
                        "article" -> nav.navigate(ArticleEditorRoute())
                        "music" -> nav.navigate(MusicRoute)
                        "anime" -> nav.navigate(AnimeHomeRoute)
                    }
                },
                onLogout = onLogout,
                onBack = { nav.popBackStack() },
            )
        }
        composable<MusicRoute> { MusicScreen(me, onBack = { nav.popBackStack() }) }
        composable<UserMusicRoute> { entry -> UserMusicScreen(entry.toRoute<UserMusicRoute>().userId, onBack = { nav.popBackStack() }) }
        composable<AnimeHomeRoute> {
            AnimeScreen(
                me,
                onRelease = { nav.navigate(ReleaseRoute(it)) },
                onCatalog = { nav.navigate(AnimeCatalogRoute(it.genreId, it.genreName, it.franchise)) },
                onWatch = { r, e -> nav.navigate(WatchRoute(r, e)) },
                onLists = { nav.navigate(AnimeListsRoute(me.id)) },
                onSchedule = { nav.navigate(AnimeScheduleRoute) },
                onBack = { nav.popBackStack() },
            )
        }
        composable<VideoFeedRoute> { entry ->
            VideoFeedScreen(entry.toRoute<VideoFeedRoute>().clips, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }, onPost = { nav.navigate(PostRoute(it)) })
        }
        composable<AnimeScheduleRoute> { AnimeScheduleScreen(onBack = { nav.popBackStack() }, onRelease = { nav.navigate(ReleaseRoute(it)) }) }
        composable<ReportsRoute> { ReportsScreen(onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }) }
        composable<SearchRoute> {
            SearchScreen(
                me,
                onBack = { nav.popBackStack() },
                onProfile = { nav.navigate(ProfileRoute(it)) },
                onCommunity = { nav.navigate(CommunityRoute(it)) },
                onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) },
            )
        }
        composable<TagRoute> { entry ->
            TagScreen(me, entry.toRoute<TagRoute>().tag, onBack = { nav.popBackStack() }, onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<PostRoute> { entry ->
            PostScreen(me, entry.toRoute<PostRoute>().id, onBack = { nav.popBackStack() }, onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<PhotosRoute> { entry ->
            PhotosScreen(me, entry.toRoute<PhotosRoute>().userId, onBack = { nav.popBackStack() }, onPost = { nav.navigate(PostRoute(it)) })
        }
        composable<VideosRoute> { entry ->
            VideosScreen(me, entry.toRoute<VideosRoute>().userId, onBack = { nav.popBackStack() }, onPost = { nav.navigate(PostRoute(it)) }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<CommunitiesRoute> {
            CommunitiesScreen(onBack = { nav.popBackStack() }, onOpen = { nav.navigate(CommunityRoute(it)) }, onCreate = { nav.navigate(CreateCommunityRoute) })
        }
        composable<CommunityRoute> { entry ->
            val r = entry.toRoute<CommunityRoute>()
            CommunityScreen(
                me,
                r.id,
                onBack = { nav.popBackStack() },
                onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) },
                onProfile = { nav.navigate(ProfileRoute(it)) },
                onNewPost = { id, publish -> nav.navigate(CommunityPostRoute(id, publish)) },
                onNewArticle = { nav.navigate(ArticleEditorRoute(communityId = it)) },
                onTopic = { nav.navigate(TopicRoute(it)) },
                onSuggested = { nav.navigate(SuggestedRoute(it)) },
                onRequests = { nav.navigate(RequestsRoute(it)) },
                onEdit = { nav.navigate(EditCommunityRoute(it)) },
            )
        }
        composable<CreateCommunityRoute> {
            CreateCommunityScreen(onBack = { nav.popBackStack() }, onCreated = { nav.navigate(CommunityRoute(it)) { popUpTo(CommunitiesRoute) } })
        }
        composable<EditCommunityRoute> { entry ->
            EditCommunityScreen(entry.toRoute<EditCommunityRoute>().id, onBack = { nav.popBackStack() }, onRemoved = { nav.popBackStack(CommunitiesRoute, inclusive = false) || nav.popBackStack(MainRoute, inclusive = false) })
        }
        composable<TopicRoute> { entry -> TopicScreen(me, entry.toRoute<TopicRoute>().id, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }) }
        composable<SuggestedRoute> { entry -> SuggestedScreen(entry.toRoute<SuggestedRoute>().id, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }) }
        composable<RequestsRoute> { entry -> RequestsScreen(entry.toRoute<RequestsRoute>().id, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }) }
        composable<CommunityPostRoute> { entry ->
            val r = entry.toRoute<CommunityPostRoute>()
            CreatePostScreen(
                me,
                onBack = { nav.popBackStack() },
                onPublished = { nav.popBackStack() },
                communityId = r.communityId,
                title = if (r.publish) "Запись в сообщество" else "Предложить запись",
                action = if (r.publish) "Опубликовать" else "Предложить",
            )
        }
        composable<ArticleRoute> { entry ->
            ArticleScreen(
                me,
                entry.toRoute<ArticleRoute>().id,
                onBack = { nav.popBackStack() },
                onProfile = { nav.navigate(ProfileRoute(it)) },
                onComments = { nav.navigate(CommentsRoute(it, 0)) },
                onEdit = { nav.navigate(ArticleEditorRoute(it)) },
            )
        }
        composable<ArticleEditorRoute> { entry ->
            val r = entry.toRoute<ArticleEditorRoute>()
            ArticleEditorScreen(
                me,
                articleId = r.id,
                communityId = r.communityId,
                onBack = { nav.popBackStack() },
                onSaved = { id ->
                    // Из редактора сразу в статью; экран редактора из стека убираем
                    nav.navigate(ArticleRoute(id)) { popUpTo<ArticleEditorRoute> { inclusive = true } }
                },
            )
        }
        composable<BookmarksRoute> {
            val vm: BookmarksViewModel = viewModel { BookmarksViewModel() }
            BookmarksScreen(me, vm, onBack = { nav.popBackStack() }, onComments = { nav.navigate(CommentsRoute(it.id, it.comments)) }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<SettingsRoute> { SettingsScreen(me, onBack = { nav.popBackStack() }, onPage = { nav.navigate(SettingsPageRoute(it.name)) }) }
        composable<SettingsPageRoute> { entry ->
            val page = SettingsPage.valueOf(entry.toRoute<SettingsPageRoute>().page)
            SettingsPageScreen(me, page, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }, onLoggedOut = onLogout)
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
            WatchScreen(me, r.releaseId, r.episodeId, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) }, partyCode = r.party)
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
                onNewArticle = { nav.navigate(ArticleEditorRoute()) },
            )
        }
        composable<PeopleRoute> { entry ->
            val r = entry.toRoute<PeopleRoute>()
            PeopleScreen(r.id, r.tab, onBack = { nav.popBackStack() }, onProfile = { nav.navigate(ProfileRoute(it)) })
        }
        composable<CreatePostRoute> { entry ->
            CreatePostScreen(
                me,
                start = entry.toRoute<CreatePostRoute>().start,
                onBack = { nav.popBackStack() },
                onPublished = { post ->
                    feed.prepend(post)
                    PostEvents.published.tryEmit(me.id)
                    nav.popBackStack()
                },
            )
        }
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
    feedHeader: androidx.compose.foundation.lazy.LazyListScope.() -> Unit,
    onServices: (String) -> Unit,
    onLogout: () -> Unit,
) {
    var tab by rememberSaveable { mutableStateOf(Tab.Home) }
    val chats by conversations.state.collectAsStateWithLifecycle()
    // Непрочитанные во всех диалогах, кроме приглушённых, — как счётчик на сайте
    val unread = chats.rows.filter { !it.muted }.sumOf { it.unread }
    Column(Modifier.fillMaxSize()) {
        // Нижняя панель сама отступает от системной полосы навигации — экраны над ней её не учитывают
        Box(Modifier.weight(1f).fillMaxWidth().consumeWindowInsets(WindowInsets.navigationBars)) {
            when (tab) {
                Tab.Home -> FeedScreen(me, feed, onComments = onComments, onCreate = onCreatePost, onProfile = onProfile, unread = unreadNotifications, onNotifications = onNotifications, header = feedHeader, onSearch = { tab = Tab.Search })
                Tab.Video -> VideoHubScreen(
                    onClips = { onServices("clips") },
                    onAnime = { onServices("anime") },
                    onVideos = { onServices("videos-feed") },
                    onRelease = onRelease,
                )
                Tab.Messenger -> ConversationsScreen(me, conversations, onOpen = onOpenChat, onNewChat = onNewChat, onLogout = onLogout)
                Tab.Search -> ExploreScreen(onSearch = { onServices("search") }, onPost = LocalOpener.current.post, onRelease = onRelease)
                Tab.Profile -> ProfileScreen(
                    me,
                    userId = me.id,
                    onBack = null,
                    onMessage = onMessage,
                    onPeople = onPeople,
                    onComments = onComments,
                    onProfile = onProfile,
                    onNewArticle = { onServices("article") },
                )
                Tab.Services -> ServicesScreen(me, onProfile = { tab = Tab.Profile }, onFriends = { onPeople(me.id, 0) }, onOpen = onServices, onLogout = onLogout)
            }
        }
        // Что играет — над вкладками, как плеер внизу сайта
        MiniPlayer()
        SiteTabBar(tab, unread, me.avatar) { tab = it }
    }
}

/**
 * Нижнее меню — плавающая капсула, как в Instagram: отступы от краёв, скругление, лёгкая полупрозрачная
 * подложка с тенью, только иконки сайта. Активная вкладка — в «таблетке» и в цвете сайта.
 */
@Composable
private fun SiteTabBar(selected: Tab, unread: Int, avatar: String, onSelect: (Tab) -> Unit) {
    val c = MaterialTheme.colorScheme
    val capsule = androidx.compose.foundation.shape.RoundedCornerShape(50)
    Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(start = 16.dp, end = 16.dp, top = 6.dp, bottom = 8.dp)) {
        Surface(
            shape = capsule,
            color = c.surfaceContainerLowest.copy(alpha = 0.94f),
            shadowElevation = 10.dp,
            border = androidx.compose.foundation.BorderStroke(1.dp, c.outlineVariant),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(Modifier.fillMaxWidth().height(60.dp).padding(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Tab.entries.forEach { t ->
                    val active = t == selected
                    Box(
                        Modifier.weight(1f).fillMaxHeight().pressable(ripple = false) { onSelect(t) }.clip(capsule)
                            .background(if (active) c.onSurface.copy(alpha = 0.08f) else Color.Transparent),
                        contentAlignment = Alignment.Center,
                    ) {
                        Box {
                            // Профиль — своя аватарка, как в Instagram; активная — в кольце цвета сайта
                            if (t == Tab.Profile) {
                                Box(
                                    Modifier.size(30.dp).clip(androidx.compose.foundation.shape.CircleShape)
                                        .background(if (active) c.primary else Color.Transparent).padding(2.dp),
                                ) { Avatar(avatar, 26.dp) }
                            } else {
                                SiteIcon(t.icon, 26.dp, tint = if (active) null else Color(0xFF8A8A8A))
                            }
                            if (t == Tab.Messenger && unread > 0) {
                                Badge(Modifier.align(Alignment.TopEnd).offset(x = 10.dp, y = (-6).dp)) { Text(if (unread > 99) "99+" else unread.toString()) }
                            }
                        }
                    }
                }
            }
        }
    }
}

/** «Сервисы» — как шторка на сайте: плитки с иконками сайта в белой карточке. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ServicesScreen(me: Me, onProfile: () -> Unit, onFriends: () -> Unit, onOpen: (String) -> Unit, onLogout: () -> Unit, onBack: (() -> Unit)? = null) {
    val uri = LocalUriHandler.current
    var askLogout by remember { mutableStateOf(false) }
    if (askLogout) {
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { askLogout = false },
            title = { Text("Выйти из аккаунта?") },
            confirmButton = { androidx.compose.material3.TextButton(onClick = { askLogout = false; onLogout() }) { Text("Выйти", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { androidx.compose.material3.TextButton(onClick = { askLogout = false }) { Text("Отмена") } },
        )
    }
    val dark = isDarkTheme()
    // Плитка: иконка сайта и подпись (как .tile в шторке сайта)
    val tiles = buildList {
        add(Triple("Профиль", "profile", onProfile))
        add(Triple("Друзья", "friends", onFriends))
        add(Triple("Музыка", "music") { onOpen("music") })
        add(Triple("Аниме", "manga") { onOpen("anime") })
        add(Triple("Сообщества", "groups") { onOpen("communities") })
        add(Triple("Видео", "video") { onOpen("videos") })
        add(Triple("Закладки", "bookmark") { onOpen("bookmarks") })
        add(Triple("Списки аниме", "note") { onOpen("lists") })
        add(Triple("Статья", "arts") { onOpen("article") })
        add(Triple("Настройки", "settings") { onOpen("settings") })
        if (me.isAdmin) add(Triple("Админка", "select") { onOpen("admin") })
        if (me.isAdmin) add(Triple("Жалобы", "notification") { onOpen("reports") })
        add(Triple(if (dark) "Светлый режим" else "Тёмный режим", "turn") { ThemeSettings.toggle(dark) })
        add(Triple("Сайт", "forward") { uri.openUri(SITE_URL) })
        add(Triple("Выйти", "logout") { askLogout = true })
    }
    Scaffold(topBar = { TopAppBar(navigationIcon = { if (onBack != null) IconButton(onClick = onBack) { BackArrow() } }, title = { Text("Сервисы", fontWeight = FontWeight.Bold) }) }) { padding ->
        Column(
            Modifier.fillMaxSize().padding(padding).verticalScroll(androidx.compose.foundation.rememberScrollState()).padding(horizontal = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Surface(shape = androidx.compose.foundation.shape.RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest) {
                Column {
                    Row(Modifier.fillMaxWidth().clickable(onClick = onProfile).padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(me.avatar, 48.dp)
                        Column(Modifier.padding(start = 12.dp)) {
                            Text(me.login, fontWeight = FontWeight.Bold, fontSize = 17.sp)
                            Text(me.email, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    if (!me.isActivated) {
                        Text(
                            "Почта не подтверждена: читать можно, а писать посты и комментарии — после подтверждения по ссылке из письма.",
                            fontSize = 13.sp,
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.padding(start = 12.dp, end = 12.dp, bottom = 12.dp),
                        )
                    }
                }
            }
            Surface(shape = androidx.compose.foundation.shape.RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest) {
                Column(Modifier.padding(vertical = 8.dp)) {
                    tiles.chunked(4).forEach { row ->
                        Row(Modifier.fillMaxWidth()) {
                            row.forEach { (title, icon, action) ->
                                Column(
                                    Modifier.weight(1f).pressable(ripple = false, onClick = action).clip(androidx.compose.foundation.shape.RoundedCornerShape(12.dp)).padding(vertical = 10.dp, horizontal = 4.dp),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    SiteIcon(icon, 26.dp)
                                    Text(
                                        title,
                                        fontSize = 12.sp,
                                        maxLines = 1,
                                        color = if (icon == "logout") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
                                        modifier = Modifier.padding(top = 6.dp),
                                    )
                                }
                            }
                            repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                        }
                    }
                }
            }
        }
    }
}
