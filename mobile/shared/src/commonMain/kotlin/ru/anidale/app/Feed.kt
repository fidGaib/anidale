package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import coil3.compose.AsyncImage
import kotlinx.coroutines.delay

/** Причины жалобы — как на сайте (reportPost). */
private val ReportReasons = listOf(
    "spam" to "Спам",
    "abuse" to "Оскорбления",
    "adult" to "Материалы для взрослых",
    "violence" to "Насилие",
    "other" to "Другое",
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FeedScreen(
    me: Me,
    vm: FeedViewModel,
    onComments: (FeedPost) -> Unit,
    onCreate: () -> Unit,
    onProfile: (Int) -> Unit,
    unread: Int = 0,
    onNotifications: () -> Unit = {},
    header: androidx.compose.foundation.lazy.LazyListScope.() -> Unit = {},
    onSearch: () -> Unit = {},
) {
    Scaffold(
        topBar = {
            TopAppBar(
                // Своя аватарка слева — в профиль
                navigationIcon = {
                    Box(Modifier.padding(start = 12.dp, end = 4.dp).clip(androidx.compose.foundation.shape.CircleShape).clickable { onProfile(me.id) }) {
                        Avatar(me.avatar, 34.dp)
                    }
                },
                // «Создать» — плавающей кнопкой внизу ленты, как на сайте (плюса в шапке больше нет)
                title = { Text("Лента", fontWeight = FontWeight.Bold) },
                actions = {
                    IconButton(onClick = onSearch) { SiteIcon("search") }
                    IconButton(onClick = onNotifications) {
                        if (unread > 0) {
                            androidx.compose.material3.BadgedBox(badge = { androidx.compose.material3.Badge { Text(if (unread > 99) "99+" else unread.toString()) } }) {
                                SiteIcon("notification")
                            }
                        } else {
                            SiteIcon("notification")
                        }
                    }
                },
            )
        },
    ) { padding ->
        val fab = remember { HideOnScroll() }
        val open = LocalOpener.current
        Box(Modifier.fillMaxSize().padding(padding).nestedScroll(fab)) {
            PostList(me, vm, Modifier, onComments = onComments, onProfile = onProfile, emptyText = "Записей пока нет", header = {
                header()
            })
            // Плавающая «Создать»: прячется при прокрутке вниз и возвращается при прокрутке вверх
            CreateFab(fab.visible, Modifier.align(Alignment.BottomCenter), onClick = open.create)
        }
    }
}

/**
 * Записи списком: подгрузка страниц, обновление свайпом, просмотр фото и видео, меню записи.
 * header — то, что стоит над записями (например, шапка профиля).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PostList(
    me: Me,
    vm: PostListViewModel,
    modifier: Modifier = Modifier,
    onComments: (FeedPost) -> Unit,
    onProfile: (Int) -> Unit,
    emptyText: String,
    onRefresh: () -> Unit = {},
    header: LazyListScope.() -> Unit = {},
) {
    val state by vm.state.collectAsStateWithLifecycle()
    val list = rememberLazyListState()
    var photos by remember { mutableStateOf<Pair<List<String>, Int>?>(null) }
    var video by remember { mutableStateOf<String?>(null) }
    var track by remember { mutableStateOf<PostTrack?>(null) }
    var menuFor by remember { mutableStateOf<FeedPost?>(null) }
    var reportFor by remember { mutableStateOf<FeedPost?>(null) }
    var repostFor by remember { mutableStateOf<FeedPost?>(null) }
    var removeFor by remember { mutableStateOf<FeedPost?>(null) }
    var editFor by remember { mutableStateOf<FeedPost?>(null) }
    editFor?.let { post ->
        var text by remember(post.id) { mutableStateOf(post.text) }
        AlertDialog(
            onDismissRequest = { editFor = null },
            title = { Text("Изменить запись") },
            text = { SiteField(value = text, onValueChange = { text = it }, minLines = 4, maxLines = 12) },
            confirmButton = { TextButton(onClick = { vm.edit(post, text); editFor = null }, enabled = text.isNotBlank() || post.images.isNotEmpty() || post.videos.isNotEmpty() || post.poll != null) { Text("Сохранить") } },
            dismissButton = { TextButton(onClick = { editFor = null }) { Text("Отмена") } },
        )
    }
    photos?.let { (urls, start) -> PhotoViewer(urls, start) { photos = null } }
    video?.let { VideoViewer(it) { video = null } }
    // Трек из записи — в общий плеер (играет в фоне), остальные треки записи — следом
    LaunchedEffect(track) {
        track?.let { t ->
            val post = state.posts.firstOrNull { p -> p.tracks.any { it.id == t.id } }
            val list = (post?.tracks ?: listOf(t)).map { Track(it.id, it.title, it.artist, it.file) }
            MusicPlayer.play(list, list.indexOfFirst { it.file == t.file }.coerceAtLeast(0))
            track = null
        }
    }

    LaunchedEffect(state.notice) {
        if (state.notice != null) {
            delay(2500)
            vm.noticeShown()
        }
    }
    // Почти долистали до конца — следующая страница
    val nearEnd by remember { derivedStateOf { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 4 } }
    LaunchedEffect(nearEnd, state.posts.size) { if (nearEnd && state.posts.isNotEmpty()) vm.loadMore() }
    // Просмотры: записи, которые побыли на экране, засчитываются пачкой
    LaunchedEffect(list) {
        androidx.compose.runtime.snapshotFlow { list.layoutInfo.visibleItemsInfo.mapNotNull { it.key as? Int } }
            .collect { ids ->
                delay(1500)
                vm.markViewed(ids)
            }
    }

    val clipboard = androidx.compose.ui.platform.LocalClipboardManager.current
    val opener = LocalOpener.current
    // Меню ⋯ как на сайте: контурные иконки, разделитель, «Пожаловаться» и «Удалить» красным
    menuFor?.let { post ->
        val mine = post.author?.id == me.id
        fun act(f: () -> Unit) { menuFor = null; f() }
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            if (mine) {
                IconMenuAction(LineIcons.MenuEdit, "Редактировать") {
                    act { if (post.articleId != null) opener.article(post.articleId) else editFor = post }
                }
                if (post.community == null && !post.archived) {
                    IconMenuAction(if (post.pinned) LineIcons.MenuUnpin else LineIcons.MenuPin, if (post.pinned) "Открепить от страницы" else "Закрепить на странице") { act { vm.pin(post) } }
                }
                if (post.community == null) {
                    IconMenuAction(if (post.archived) LineIcons.MenuUnarchive else LineIcons.MenuArchive, if (post.archived) "Убрать из архива" else "Архивировать запись") { act { vm.archive(post) } }
                }
            }
            IconMenuAction(if (post.bookmarked) LineIcons.MenuUnbookmark else LineIcons.MenuBookmark, if (post.bookmarked) "Убрать из закладок" else "Сохранить в закладках") { act { vm.bookmark(post) } }
            IconMenuAction(LineIcons.MenuCopy, "Скопировать ссылку") {
                act {
                    clipboard.setText(androidx.compose.ui.text.AnnotatedString(postLink(post.id)))
                    vm.showNotice("Ссылка скопирована")
                }
            }
            androidx.compose.material3.HorizontalDivider(Modifier.padding(horizontal = 16.dp, vertical = 4.dp), color = MaterialTheme.colorScheme.outlineVariant)
            if (mine) IconMenuAction(LineIcons.MenuRemove, "Удалить", danger = true) { act { removeFor = post } }
            else IconMenuAction(LineIcons.MenuReport, "Пожаловаться", danger = true) { act { reportFor = post } }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    reportFor?.let { post ->
        ModalBottomSheet(onDismissRequest = { reportFor = null }) {
            Text("Пожаловаться на запись", fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            ReportReasons.forEach { (code, title) -> MenuAction(title) { vm.report(post, code); reportFor = null } }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    removeFor?.let { post ->
        AlertDialog(
            onDismissRequest = { removeFor = null },
            title = { Text("Удалить запись?") },
            text = { Text("Запись пропадёт со страницы и из ленты. Вернуть нельзя.") },
            confirmButton = { TextButton(onClick = { vm.remove(post); removeFor = null }) { Text("Удалить", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removeFor = null }) { Text("Отмена") } },
        )
    }
    repostFor?.let { post ->
        var comment by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { repostFor = null },
            title = { Text("Репост к себе") },
            text = {
                SiteField(
                    value = comment,
                    onValueChange = { comment = it },
                    placeholder = { Text("Комментарий (необязательно)") },
                    maxLines = 4,
                )
            },
            confirmButton = { TextButton(onClick = { vm.repost(post, comment); repostFor = null }) { Text("Опубликовать") } },
            dismissButton = { TextButton(onClick = { repostFor = null }) { Text("Отмена") } },
        )
    }

    PullToRefreshBox(
        isRefreshing = state.refreshing,
        onRefresh = { vm.refresh(); onRefresh() },
        modifier = modifier.fillMaxSize(),
    ) {
        LazyColumn(
            state = list,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 10.dp, end = 10.dp, top = 6.dp, bottom = 88.dp),
        ) {
            // Над записями — отступы между блоками шапки; сами записи лежат на одной подложке без зазоров
            SpacedItems(this).header()
            when {
                state.loading -> item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                state.posts.isEmpty() -> item {
                    Box(Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) {
                        Text(state.error ?: emptyText, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                else -> itemsIndexed(state.posts, key = { _, it -> it.id }) { i, post ->
                    // Скругления только у краёв общей подложки: сверху у первой записи, снизу у последней
                    val r = 10.dp
                    val shape = RoundedCornerShape(
                        topStart = if (i == 0) r else 0.dp, topEnd = if (i == 0) r else 0.dp,
                        bottomStart = if (i == state.posts.lastIndex) r else 0.dp, bottomEnd = if (i == state.posts.lastIndex) r else 0.dp,
                    )
                    PostCard(
                        post,
                        shape = shape,
                        onLike = { vm.like(post) },
                        onComments = { onComments(post) },
                        onRepost = { repostFor = post },
                        onMenu = { menuFor = post },
                        onPhoto = { urls, i -> photos = urls to i },
                        onVideo = { video = it },
                        onTrack = { track = it },
                        onVote = { poll, ids -> vm.vote(post, poll, ids) },
                        onRetract = { poll -> vm.retract(post, poll) },
                        onProfile = onProfile,
                    )
                }
            }
            if (state.loadingMore) {
                item { Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(26.dp)) } }
            }
        }
        state.notice?.let {
            Surface(
                shape = RoundedCornerShape(20.dp),
                color = MaterialTheme.colorScheme.inverseSurface,
                modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 96.dp),
            ) { Text(it, color = MaterialTheme.colorScheme.inverseOnSurface, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }
        }
    }
}

/** Цвета действий записи — как на сайте: серые в обеих темах, поставленный лайк красный. */
private val ActionGray = Color(0xFF8A8A8A)
private val LikeRed = Color(0xFFE0245E)

/** Ссылка на запись, как «Скопировать ссылку» на сайте. */
fun postLink(id: Int) = "$SITE_URL/feed?post=$id"

/**
 * Запись в ленте, как карточка сайта (как во ВКонтакте): автор и ⋯, фото от края до края
 * (слайдер с точками или сетка), подпись под фото, внизу — действия и время записи.
 */
@Composable
fun PostCard(
    post: FeedPost,
    onLike: () -> Unit,
    onComments: () -> Unit,
    onRepost: () -> Unit,
    onMenu: () -> Unit,
    onPhoto: (List<String>, Int) -> Unit,
    onVideo: (String) -> Unit,
    onTrack: (PostTrack) -> Unit,
    onVote: (PollModel, List<Int>) -> Unit,
    onRetract: (PollModel) -> Unit,
    onProfile: (Int) -> Unit = {},
    shape: androidx.compose.ui.graphics.Shape = RoundedCornerShape(10.dp),
) {
    val open = LocalOpener.current
    val pad = Modifier.padding(horizontal = 12.dp)
    Surface(shape = shape, color = MaterialTheme.colorScheme.surfaceContainerLowest) {
        Column(Modifier.padding(top = 8.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            // Шапка: сообщество или автор, отметки «закреплено» / «в архиве», круглая ⋯
            val head = post.community ?: post.author
            Row(pad, verticalAlignment = Alignment.CenterVertically) {
                Row(
                    Modifier.weight(1f).clip(RoundedCornerShape(8.dp)).clickable(enabled = head != null) {
                        // Запись сообщества — на страницу сообщества, иначе — к автору
                        if (post.community != null) open.community(post.community.id) else post.author?.let { onProfile(it.id) }
                    },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Avatar(head?.avatar.orEmpty(), 44.dp)
                    Text(
                        head?.login ?: "Удалённый пользователь",
                        fontWeight = FontWeight.Bold,
                        fontSize = 16.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
                val marks = listOfNotNull(if (post.pinned) "📌 Закреплено" else null, if (post.archived) "🗄 В архиве" else null)
                if (marks.isNotEmpty()) Text(marks.joinToString(" · "), fontSize = 12.sp, color = ActionGray, modifier = Modifier.padding(horizontal = 6.dp))
                Box(
                    Modifier.size(34.dp).clip(CircleShape).pressable(onClick = onMenu),
                    contentAlignment = Alignment.Center,
                ) { LineIcon(LineIcons.DotsH, 20.dp, tint = ActionGray) }
            }
            if (post.articleId != null) {
                Column(
                    pad.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable { open.article(post.articleId) }.padding(12.dp),
                ) {
                    Text("Статья", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary)
                    Text(post.articleTitle.orEmpty(), fontWeight = FontWeight.SemiBold)
                    if (!post.articleExcerpt.isNullOrBlank()) Text(post.articleExcerpt, fontSize = 13.sp, maxLines = 3, overflow = TextOverflow.Ellipsis)
                }
            } else {
                // Фото — от края до края карточки, без скруглений
                if (post.images.isNotEmpty()) PostImages(post.images, post.imageLayout, onPhoto)
                post.videos.forEach { v -> Box(pad) { PostVideoTile(v) { onVideo(storageUrl(v.file)) } } }
            }
            // Как во ВКонтакте: подпись под фото; нажатие открывает запись
            if (post.text.isNotBlank() && post.articleId == null) Box(pad.clickable(onClick = onComments)) { ExpandableText(post.text, post.mentions) }
            if (post.articleId == null) post.tracks.forEach { t -> Box(pad) { TrackRow(t) { onTrack(t) } } }
            post.poll?.let { Box(pad) { PollView(it, onVote = { ids -> onVote(it, ids) }, onRetract = { onRetract(it) }) } }
            post.repostOf?.let { r -> Box(pad) { RepostCard(r, onPhoto, onVideo, onVote, onRetract) } }
            if (post.repostDeleted) {
                Text("Исходная запись удалена", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = pad)
            }
            // Действия: лайк, комментарии, репост; справа — когда опубликовано (нажатие открывает запись)
            Row(Modifier.padding(horizontal = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                PostAction(if (post.liked) LineIcons.HeartFilled else LineIcons.Heart, post.likes, tint = if (post.liked) LikeRed else ActionGray, onClick = onLike)
                PostAction(LineIcons.Comment, post.comments, onClick = onComments)
                PostAction(LineIcons.Share, post.reposts, onClick = onRepost)
                Spacer(Modifier.weight(1f))
                Text(
                    formatAgo(post.date) + if (post.edited) " · изменено" else "",
                    fontSize = 13.sp,
                    color = ActionGray,
                    maxLines = 1,
                    modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(onClick = onComments).padding(horizontal = 6.dp, vertical = 4.dp),
                )
            }
        }
    }
}

/** Действие записи: иконка и счётчик серым, без подложки; при нажатии «пружинит». */
@Composable
private fun PostAction(icon: androidx.compose.ui.graphics.vector.ImageVector, count: Int, tint: Color = ActionGray, onClick: () -> Unit) {
    Row(
        Modifier.height(34.dp).clip(RoundedCornerShape(17.dp)).pressable(onClick = onClick)
            .padding(start = 8.dp, end = if (count > 0) 12.dp else 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        LineIcon(icon, 22.dp, tint = tint)
        if (count > 0) Text(compactCount(count), fontSize = 14.sp, color = tint)
    }
}

/**
 * Над записями списка: каждый блок шапки получает отступ снизу (записи под ней идут без зазоров).
 * Все варианты items(...) сводятся к items(count, ...), поэтому хватает двух переопределений.
 */
private class SpacedItems(private val base: LazyListScope) : LazyListScope by base {
    override fun item(key: Any?, contentType: Any?, content: @Composable androidx.compose.foundation.lazy.LazyItemScope.() -> Unit) =
        base.item(key, contentType) { Box(Modifier.padding(bottom = 10.dp)) { content() } }

    override fun items(
        count: Int,
        key: ((index: Int) -> Any)?,
        contentType: (index: Int) -> Any?,
        itemContent: @Composable androidx.compose.foundation.lazy.LazyItemScope.(index: Int) -> Unit,
    ) = base.items(count, key, contentType) { i -> Box(Modifier.padding(bottom = 10.dp)) { itemContent(i) } }
}

/**
 * «Что у вас нового?» — как поле над лентой на сайте: аватар, серое поле, значок фото.
 * Нажатие открывает экран новой записи.
 */
@Composable
fun Composer(me: Me, onCreate: () -> Unit) {
    Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest, modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.clickable(onClick = onCreate).padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
            Avatar(me.avatar, 40.dp)
            Box(
                Modifier.weight(1f).padding(horizontal = 10.dp).clip(RoundedCornerShape(10.dp))
                    .background(MaterialTheme.colorScheme.surfaceContainerHighest).padding(horizontal = 14.dp, vertical = 11.dp),
            ) { Text("Что у вас нового?", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 15.sp) }
            SiteIcon("add_photo", 26.dp)
        }
    }
}

/** Длинный текст: первые 8 строк и «Показать полностью». */
@Composable
private fun ExpandableText(text: String, mentions: Map<String, Int> = emptyMap()) {
    var expanded by remember { mutableStateOf(false) }
    var overflow by remember { mutableStateOf(false) }
    val open = LocalOpener.current
    val link = MaterialTheme.colorScheme.primary
    val rich = remember(text, mentions, link) { linkify(text, mentions, link, open) }
    Column {
        Text(
            rich,
            fontSize = 15.sp,
            maxLines = if (expanded) Int.MAX_VALUE else 8,
            overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!expanded) overflow = it.hasVisualOverflow },
        )
        if (overflow && !expanded) {
            Text("Показать полностью", color = MaterialTheme.colorScheme.primary, fontSize = 14.sp, modifier = Modifier.clickable { expanded = true }.padding(top = 2.dp))
        }
    }
}

private val TagRegex = Regex("#[\\p{L}\\p{N}_]{1,64}")
private val MentionRegex = Regex("@[^\\s,!?;:()«»\"']{1,64}")

/** #хэштеги и @упоминания — ссылками: тег открывает записи с ним, упоминание — страницу человека. */
fun linkify(text: String, mentions: Map<String, Int>, color: androidx.compose.ui.graphics.Color, open: Opener) =
    androidx.compose.ui.text.buildAnnotatedString {
        append(text)
        val style = androidx.compose.ui.text.TextLinkStyles(androidx.compose.ui.text.SpanStyle(color = color))
        TagRegex.findAll(text).forEach { m ->
            val tag = m.value.drop(1)
            addLink(androidx.compose.ui.text.LinkAnnotation.Clickable("tag:$tag", style) { open.tag(tag) }, m.range.first, m.range.last + 1)
        }
        MentionRegex.findAll(text).forEach { m ->
            val login = m.value.drop(1).trimEnd('.')
            val id = mentions[login.lowercase()] ?: return@forEach
            addLink(androidx.compose.ui.text.LinkAnnotation.Clickable("user:$id", style) { open.profile(id) }, m.range.first, m.range.first + 1 + login.length)
        }
    }

/**
 * Фото записи, как на сайте: slider — по одному со свайпом и точками внизу (высота по первому фото,
 * от 4:5 до 16:9, за фото — размытая копия), grid — сетка без пустых мест, «+N» после десятого.
 */
@Composable
fun PostImages(images: List<PostImage>, layout: String, onOpen: (List<String>, Int) -> Unit, modifier: Modifier = Modifier) {
    val full = images.map { imageUrl(it.medium) }
    val placeholder = MaterialTheme.colorScheme.surfaceVariant
    if (layout == "grid" && images.size > 1) {
        val rows = remember(images) { gridRows(images.map { gridRatio(it.width, it.height) }) }
        val hidden = images.size - GRID_MAX
        Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            rows.forEach { row ->
                Row(Modifier.fillMaxWidth().aspectRatio(row.aspect), horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                    row.cells.forEach { cell ->
                        val more = hidden > 0 && cell.index == GRID_MAX - 1
                        Box(Modifier.weight(cell.ratio).fillMaxHeight().background(placeholder).clickable { onOpen(full, cell.index) }) {
                            AsyncImage(full[cell.index], null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                            if (more) {
                                Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.5f)), contentAlignment = Alignment.Center) {
                                    Text("+$hidden", color = Color.White, fontSize = 28.sp, fontWeight = FontWeight.SemiBold)
                                }
                            }
                        }
                    }
                }
            }
        }
        return
    }
    val first = images[0]
    val pager = androidx.compose.foundation.pager.rememberPagerState { images.size }
    Box(modifier.fillMaxWidth().aspectRatio(sliderAspect(first.width, first.height)).background(placeholder)) {
        androidx.compose.foundation.pager.HorizontalPager(pager, Modifier.fillMaxSize(), key = { it }) { i ->
            val img = images[i]
            Box(Modifier.fillMaxSize().clipToBounds().clickable { onOpen(full, i) }, contentAlignment = Alignment.Center) {
                // Размытая копия заполняет поля, само фото — целиком
                AsyncImage(imageUrl(img.small.ifBlank { img.medium }), null, Modifier.fillMaxSize().blur(15.dp), contentScale = ContentScale.Crop)
                AsyncImage(full[i], null, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
            }
        }
        if (images.size > 1) {
            Row(
                Modifier.align(Alignment.BottomCenter).padding(bottom = 10.dp).clip(RoundedCornerShape(10.dp))
                    .background(Color.Black.copy(alpha = 0.3f)).padding(horizontal = 8.dp, vertical = 5.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                repeat(images.size) { i ->
                    val active = i == pager.currentPage
                    Box(Modifier.size(if (active) 7.dp else 6.dp).clip(CircleShape).background(if (active) Color.White else Color.White.copy(alpha = 0.5f)))
                }
            }
        }
    }
}

@Composable
private fun PostVideoTile(v: PostVideo, onClick: () -> Unit) {
    Box(
        Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(12.dp))
            .background(Color(0xFF1B1B1B)).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(Modifier.size(56.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.55f)), contentAlignment = Alignment.Center) {
            LineIcon(LineIcons.Play, 24.dp, tint = Color.White)
        }
        if (v.title.isNotBlank()) {
            Text(
                v.title,
                color = Color.White.copy(alpha = 0.85f),
                fontSize = 12.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.align(Alignment.BottomStart).padding(10.dp),
            )
        }
    }
}

@Composable
private fun TrackRow(t: PostTrack, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.05f))
            .clickable(onClick = onClick).padding(8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            Modifier.size(38.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.15f)),
            contentAlignment = Alignment.Center,
        ) { SiteIcon("music", 20.dp) }
        Column(Modifier.weight(1f)) {
            Text(t.title.ifBlank { "Без названия" }, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp)
            if (t.artist.isNotBlank()) Text(t.artist, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** Карточка исходного поста внутри репоста. */
@Composable
private fun RepostCard(
    r: RepostModel,
    onPhoto: (List<String>, Int) -> Unit,
    onVideo: (String) -> Unit,
    onVote: (PollModel, List<Int>) -> Unit,
    onRetract: (PollModel) -> Unit,
) {
    Row(Modifier.fillMaxWidth()) {
        Box(Modifier.width(3.dp).fillMaxHeight().background(MaterialTheme.colorScheme.primary.copy(alpha = 0.5f)))
        Column(Modifier.padding(start = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Avatar(r.author?.avatar.orEmpty(), 28.dp)
                Text(r.author?.login ?: "Удалённый пользователь", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                Text(shortTime(r.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (r.text.isNotBlank()) ExpandableText(r.text)
            if (r.images.isNotEmpty()) PostImages(r.images, "slider", onPhoto, Modifier.clip(RoundedCornerShape(10.dp)))
            r.videos.forEach { v -> PostVideoTile(v) { onVideo(storageUrl(v.file)) } }
            r.poll?.let { PollView(it, onVote = { ids -> onVote(it, ids) }, onRetract = { onRetract(it) }) }
        }
    }
}

/**
 * Опрос: до голосования — варианты (один или несколько), после — итоги полосками с процентами.
 * Голос можно отменить, пока опрос не закрыт.
 */
@Composable
fun PollView(poll: PollModel, onVote: (List<Int>) -> Unit, onRetract: () -> Unit) {
    val chosen = remember(poll.id, poll.myVotes) { mutableStateListOf<Int>() }
    var votersOf by remember { mutableStateOf<PollOptionModel?>(null) }
    votersOf?.let { o -> PollVotersDialog(o) { votersOf = null } }
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.04f)).padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(poll.question, fontWeight = FontWeight.SemiBold)
        val total = poll.options.sumOf { it.votes }.coerceAtLeast(1)
        poll.options.forEach { o ->
            if (poll.showResults) {
                val share = o.votes.toFloat() / total
                val mine = o.id in poll.myVotes
                // В открытом опросе по нажатию — кто выбрал вариант
                Box(
                    Modifier.fillMaxWidth().heightIn(min = 36.dp).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable(enabled = !poll.anonymous && o.votes > 0) { votersOf = o },
                ) {
                    Box(
                        Modifier.fillMaxWidth(share).height(36.dp)
                            .background(MaterialTheme.colorScheme.primary.copy(alpha = if (mine) 0.35f else 0.18f)),
                    )
                    Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 8.dp)) {
                        Text((if (mine) "✓ " else "") + o.text, modifier = Modifier.weight(1f), fontSize = 14.sp)
                        Text("${(share * 100).toInt()}%", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            } else {
                val picked = o.id in chosen
                Row(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                        .background(if (picked) MaterialTheme.colorScheme.primary.copy(alpha = 0.18f) else MaterialTheme.colorScheme.surfaceVariant)
                        .clickable {
                            if (poll.multiple) {
                                if (picked) chosen.remove(o.id) else chosen.add(o.id)
                            } else {
                                onVote(listOf(o.id)) // один ответ — голос сразу
                            }
                        }
                        .padding(horizontal = 10.dp, vertical = 10.dp),
                ) {
                    Text((if (poll.multiple) (if (picked) "☑ " else "☐ ") else "○ ") + o.text, fontSize = 14.sp)
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            val info = buildString {
                append("${poll.votersCount} ${votersWord(poll.votersCount)}")
                if (poll.anonymous) append(" · анонимно")
                if (poll.closed) append(" · завершён")
            }
            Text(info, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            when {
                !poll.showResults && poll.multiple && chosen.isNotEmpty() ->
                    TextButton(onClick = { onVote(chosen.toList()) }) { Text("Голосовать") }
                poll.myVotes.isNotEmpty() && !poll.closed ->
                    TextButton(onClick = onRetract) { Text("Отменить голос") }
            }
        }
    }
}

@Composable
private fun PollVotersDialog(option: PollOptionModel, onClose: () -> Unit) {
    var voters by remember { mutableStateOf<List<ru.anidale.app.graphql.fragment.OwnerFields>?>(null) }
    val open = LocalOpener.current
    LaunchedEffect(option.id) {
        voters = apollo.query(ru.anidale.app.graphql.PollVotersQuery(option.id, com.apollographql.apollo.api.Optional.present(200), com.apollographql.apollo.api.Optional.present(0)))
            .execute().data?.pollVoters?.map { it.ownerFields } ?: emptyList()
    }
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(option.text, maxLines = 2) },
        text = {
            val list = voters
            if (list == null) CircularProgressIndicator()
            else androidx.compose.foundation.lazy.LazyColumn(Modifier.heightIn(max = 420.dp)) {
                items(list.size) { i ->
                    val u = list[i]
                    Row(
                        Modifier.fillMaxWidth().clickable { onClose(); u.id?.let(open.profile) }.padding(vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Avatar(u.avatar.orEmpty(), 32.dp)
                        Text(u.login.orEmpty(), modifier = Modifier.padding(start = 10.dp))
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onClose) { Text("Закрыть") } },
    )
}

/** «1 голос», «3 голоса», «5 голосов». */
fun votersWord(n: Int): String {
    val m100 = n % 100
    val m10 = n % 10
    return when {
        m100 in 11..14 -> "голосов"
        m10 == 1 -> "голос"
        m10 in 2..4 -> "голоса"
        else -> "голосов"
    }
}
