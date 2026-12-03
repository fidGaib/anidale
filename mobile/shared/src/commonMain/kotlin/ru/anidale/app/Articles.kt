package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import ru.anidale.app.graphql.ArticleQuery
import ru.anidale.app.graphql.BookmarksQuery

/** Блок статьи: абзац, заголовок, цитата, список или картинка — как в редакторе сайта. */
sealed interface ArticleBlock {
    data class Paragraph(val text: String) : ArticleBlock
    data class Heading(val text: String) : ArticleBlock
    data class Quote(val text: String) : ArticleBlock
    data class Bullets(val items: List<String>) : ArticleBlock
    data class Image(val src: String, val caption: String) : ArticleBlock
}

fun parseArticle(content: String): List<ArticleBlock> = runCatching {
    Json.parseToJsonElement(content).jsonArray.mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        fun str(k: String) = (o[k] as? JsonPrimitive)?.content.orEmpty()
        when (str("type")) {
            "h" -> ArticleBlock.Heading(str("text"))
            "quote" -> ArticleBlock.Quote(str("text"))
            "list" -> ArticleBlock.Bullets((o["items"] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.content }.orEmpty())
            "image" -> str("src").takeIf { it.isNotBlank() }?.let { ArticleBlock.Image(it, str("caption")) }
            else -> ArticleBlock.Paragraph(str("text"))
        }
    }
}.getOrElse { listOf(ArticleBlock.Paragraph(content)) }

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ArticleScreen(me: Me, id: Int, onBack: () -> Unit, onProfile: (Int) -> Unit, onComments: (postId: Int) -> Unit, onEdit: (Int) -> Unit) {
    var article by remember { mutableStateOf<ArticleQuery.GetArticle?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var loading by remember { mutableStateOf(true) }
    var photo by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(id) {
        val r = apollo.query(ArticleQuery(id)).execute()
        article = r.data?.getArticle
        error = if (article == null) r.errorText() ?: "Статья не найдена или недоступна" else null
        loading = false
    }
    photo?.let { PhotoViewer(listOf(it), 0) { photo = null } }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) } },
                title = { Text("Статья", fontWeight = FontWeight.Bold) },
                actions = {
                    article?.let { a ->
                        TextButton(onClick = { onComments(a.postId) }) { Text("💬 Комментарии") }
                        if (a.user.ownerFields.id == me.id) TextButton(onClick = { onEdit(a.id) }) { Text("Изменить") }
                    }
                },
            )
        },
    ) { padding ->
        val a = article
        if (a == null) {
            Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) {
                if (loading) CircularProgressIndicator() else Text(error.orEmpty(), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            return@Scaffold
        }
        val blocks = remember(a.content) { parseArticle(a.content) }
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 32.dp)) {
            if (a.cover.isNotBlank()) {
                item { AsyncImage(imageUrl(a.cover), null, Modifier.fillMaxWidth().aspectRatio(16f / 9f), contentScale = ContentScale.Crop) }
            }
            item {
                Column(Modifier.padding(16.dp)) {
                    Text(a.title, fontWeight = FontWeight.Bold, fontSize = 26.sp, lineHeight = 32.sp)
                    val u = a.user.ownerFields
                    Row(Modifier.padding(top = 12.dp).clickable { u.id?.let(onProfile) }, verticalAlignment = Alignment.CenterVertically) {
                        Avatar(u.avatar.orEmpty(), 36.dp)
                        Column(Modifier.padding(start = 10.dp)) {
                            Text(u.login.orEmpty(), fontWeight = FontWeight.SemiBold)
                            Text(dayTime(a.date) + if (a.editedAt != null) " · изменено" else "", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            }
            items(blocks.size) { i ->
                when (val b = blocks[i]) {
                    is ArticleBlock.Paragraph -> Text(b.text, fontSize = 17.sp, lineHeight = 26.sp, modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp))
                    is ArticleBlock.Heading -> Text(b.text, fontSize = 21.sp, fontWeight = FontWeight.Bold, modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 4.dp))
                    is ArticleBlock.Quote -> Row(Modifier.padding(horizontal = 16.dp, vertical = 8.dp).height(IntrinsicSize.Min)) {
                        Box(Modifier.width(3.dp).fillMaxHeight().background(MaterialTheme.colorScheme.primary))
                        Text(b.text, fontSize = 17.sp, fontStyle = FontStyle.Italic, lineHeight = 26.sp, modifier = Modifier.padding(start = 12.dp))
                    }
                    is ArticleBlock.Bullets -> Column(Modifier.padding(horizontal = 16.dp, vertical = 6.dp)) {
                        b.items.forEach { Row { Text("•  ", fontSize = 17.sp); Text(it, fontSize = 17.sp, lineHeight = 26.sp) } }
                    }
                    is ArticleBlock.Image -> Column(Modifier.padding(vertical = 8.dp)) {
                        AsyncImage(
                            imageUrl(b.src),
                            b.caption,
                            Modifier.fillMaxWidth().padding(horizontal = 16.dp).clip(RoundedCornerShape(12.dp)).clickable { photo = imageUrl(b.src) },
                            contentScale = ContentScale.FillWidth,
                        )
                        if (b.caption.isNotBlank()) Text(b.caption, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                    }
                }
            }
        }
    }
}

class BookmarksViewModel : PostListViewModel({ page ->
    val r = apollo.query(BookmarksQuery(FEED_PAGE, page)).execute()
    r.data?.getBookmarks?.map { it.postFields.toModel() } to r.errorText()
})

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BookmarksScreen(me: Me, vm: BookmarksViewModel, onBack: () -> Unit, onComments: (FeedPost) -> Unit, onProfile: (Int) -> Unit) {
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) } },
                title = { Text("Закладки", fontWeight = FontWeight.Bold) },
            )
        },
    ) { padding ->
        PostList(me, vm, Modifier.padding(padding), onComments = onComments, onProfile = onProfile, emptyText = "Сохраняйте записи через меню ⋯ — они появятся здесь")
    }
}

