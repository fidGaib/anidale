package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.put
import ru.anidale.app.graphql.ArticleQuery
import ru.anidale.app.graphql.CreateArticleMutation
import ru.anidale.app.graphql.EditArticleMutation
import ru.anidale.app.graphql.type.CreateArticle
import ru.anidale.app.graphql.type.EditArticle

/** Блок в редакторе статьи. Картинка либо уже лежит в статье (src), либо выбрана с телефона (picked). */
private data class DraftBlock(
    val id: Int,
    val type: String,
    val text: String = "",
    val caption: String = "",
    val src: String? = null,
    val picked: PickedMedia? = null,
)

private val draftJson = Json { ignoreUnknownKeys = true }
private const val MAX_ARTICLE_TITLE = 120

private fun parseDraftBlocks(content: String): List<DraftBlock> = runCatching {
    draftJson.parseToJsonElement(content).let { it as? JsonArray ?: return@runCatching emptyList() }
        .mapIndexedNotNull { index, element ->
            val o = element as? JsonObject ?: return@mapIndexedNotNull null
            fun str(key: String) = (o[key] as? JsonPrimitive)?.content.orEmpty()
            when (str("type")) {
                "image" -> DraftBlock(index + 1, "image", caption = str("caption"), src = str("src").ifBlank { null })
                "list" -> DraftBlock(
                    index + 1,
                    "list",
                    text = (o["items"] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.content }.orEmpty().joinToString("\n"),
                )
                "h", "quote", "p" -> DraftBlock(index + 1, str("type"), text = str("text"))
                else -> null
            }
        }
}.getOrElse { emptyList() }

private fun nextDraftId(blocks: List<DraftBlock>) = (blocks.maxOfOrNull { it.id } ?: 0) + 1

/** Заголовок блока для меню и подписи поля. */
private fun blockLabel(type: String) = when (type) {
    "h" -> "Заголовок"
    "quote" -> "Цитата"
    "list" -> "Список"
    "image" -> "Фото"
    else -> "Текст"
}

/** Есть ли в статье что-то, кроме пустых полей. */
private fun hasDraftContent(blocks: List<DraftBlock>) =
    blocks.any { if (it.type == "image") it.picked != null || !it.src.isNullOrBlank() else it.text.isNotBlank() }

/** Собирает content и новые файлы так же, как редактор сайта. */
private fun serializeDraft(blocks: List<DraftBlock>): Pair<String, List<PickedMedia>> {
    val images = mutableListOf<PickedMedia>()
    val content = buildJsonArray {
        blocks.forEach { b ->
            when (b.type) {
                "image" -> {
                    val picked = b.picked
                    if (picked != null) {
                        images.add(picked)
                        addJsonObject {
                            put("type", "image")
                            put("file", images.size - 1)
                            put("caption", b.caption.trim())
                        }
                    } else if (!b.src.isNullOrBlank()) {
                        addJsonObject {
                            put("type", "image")
                            put("src", b.src)
                            put("caption", b.caption.trim())
                        }
                    }
                }
                "list" -> addJsonObject {
                    put("type", "list")
                    put("items", buildJsonArray {
                        b.text.split('\n').map { it.trim() }.filter { it.isNotEmpty() }.forEach { add(it) }
                    })
                }
                else -> addJsonObject {
                    put("type", b.type)
                    put("text", b.text)
                }
            }
        }
    }.toString()
    return content to images
}

/**
 * Редактор статьи: создание (id = null) и правка. Как на сайте — обложка, заголовок и блоки:
 * текст, заголовок, цитата, список и фото. communityId — статья на стене сообщества.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ArticleEditorScreen(
    me: Me,
    articleId: Int?,
    communityId: Int?,
    onBack: () -> Unit,
    onSaved: (articleId: Int) -> Unit,
) {
    var title by remember { mutableStateOf("") }
    var blocks by remember { mutableStateOf(listOf(DraftBlock(1, "p"))) }
    var coverPicked by remember { mutableStateOf<PickedMedia?>(null) }
    var coverExisting by remember { mutableStateOf<String?>(null) }
    var coverRemoved by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(articleId != null) }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var dirty by remember { mutableStateOf(false) }
    var pickCover by remember { mutableStateOf(false) }
    var pickBlock by remember { mutableStateOf<Int?>(null) }
    var askClose by remember { mutableStateOf(false) }
    var loaded by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    val mediaPicker = rememberMediaPicker { picked ->
        val image = picked.firstOrNull { !it.isVideo }
        val target = pickBlock
        when {
            pickCover -> {
                if (image != null) {
                    coverPicked = image
                    coverRemoved = false
                    dirty = true
                    error = null
                }
                pickCover = false
            }
            target != null -> {
                if (image != null) {
                    if (target == -1) {
                        // Новый блок с фото добавляем в конец
                        blocks = blocks + DraftBlock(nextDraftId(blocks), "image", picked = image)
                    } else {
                        blocks = blocks.map { if (it.id == target) it.copy(picked = image, src = null) else it }
                    }
                    dirty = true
                    error = null
                }
                pickBlock = null
            }
        }
    }

    // Правка: один раз подставляем сохранённую статью, чтобы обновление не затирало набранное
    LaunchedEffect(articleId) {
        val id = articleId ?: return@LaunchedEffect
        val r = apollo.query(ArticleQuery(id)).execute()
        val a = r.data?.getArticle
        if (a == null) {
            error = r.errorText() ?: "Статья не найдена или недоступна"
            loading = false
            return@LaunchedEffect
        }
        title = a.title
        blocks = parseDraftBlocks(a.content).ifEmpty { listOf(DraftBlock(1, "p")) }
        coverExisting = a.cover.ifBlank { null }
        loaded = true
        loading = false
    }

    fun addBlock(type: String) {
        if (type == "image") {
            pickBlock = -1
            mediaPicker()
            return
        }
        blocks = blocks + DraftBlock(nextDraftId(blocks), type)
        dirty = true
    }

    fun removeBlock(id: Int) {
        if (blocks.size <= 1) return
        blocks = blocks.filterNot { it.id == id }
        dirty = true
    }

    fun moveBlock(id: Int, delta: Int) {
        val index = blocks.indexOfFirst { it.id == id }
        val target = index + delta
        if (index < 0 || target !in blocks.indices) return
        val next = blocks.toMutableList()
        val tmp = next[index]
        next[index] = next[target]
        next[target] = tmp
        blocks = next
        dirty = true
    }

    fun updateBlock(id: Int, transform: (DraftBlock) -> DraftBlock) {
        blocks = blocks.map { if (it.id == id) transform(it) else it }
        dirty = true
    }

    fun close() {
        if (saving) return
        if (dirty && hasDraftContent(blocks)) {
            askClose = true
            return
        }
        onBack()
    }

    fun save() {
        if (saving) return
        error = null
        if (title.isBlank()) {
            error = "Введите заголовок статьи"
            return
        }
        if (!hasDraftContent(blocks)) {
            error = "Напишите хоть что-нибудь"
            return
        }
        val (content, images) = serializeDraft(blocks)
        saving = true
        scope.launch {
            val (saved, err) = if (articleId == null) {
                apollo.mutation(
                    CreateArticleMutation(
                        CreateArticle(
                            communityId = Optional.presentIfNotNull(communityId),
                            title = title.trim(),
                            content = content,
                            cover = if (coverPicked != null) Optional.present(coverPicked!!.upload) else Optional.Absent,
                            images = if (images.isEmpty()) Optional.Absent else Optional.present(images.map { it.upload }),
                        ),
                    ),
                ).execute().let { it.data?.createArticle?.article?.id to it.errorText() }
            } else {
                apollo.mutation(
                    EditArticleMutation(
                        EditArticle(
                            id = articleId,
                            title = title.trim(),
                            content = content,
                            cover = if (coverPicked != null) Optional.present(coverPicked!!.upload) else Optional.Absent,
                            removeCover = if (coverRemoved) Optional.present(true) else Optional.Absent,
                            images = if (images.isEmpty()) Optional.Absent else Optional.present(images.map { it.upload }),
                        ),
                    ),
                ).execute().let { it.data?.editArticle?.article?.id to it.errorText() }
            }
            saving = false
            if (saved != null) {
                dirty = false
                onSaved(saved)
            } else {
                error = err ?: "Не удалось сохранить статью"
            }
        }
    }

    if (askClose) {
        AlertDialog(
            onDismissRequest = { askClose = false },
            title = { Text("Закрыть редактор?") },
            text = { Text("Несохранённые изменения пропадут.") },
            confirmButton = {
                TextButton(onClick = { askClose = false; onBack() }) {
                    Text("Выйти", color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { askClose = false }) { Text("Остаться") } },
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = { close() }) { Text("←", fontSize = 22.sp) } },
                title = { Text(if (articleId == null) "Новая статья" else "Статья", fontWeight = FontWeight.Bold) },
                actions = {
                    TextButton(enabled = !saving && !loading, onClick = { save() }) {
                        Text(if (saving) "Сохраняем…" else "Сохранить")
                    }
                },
            )
        },
    ) { padding ->
        if (loading) {
            Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            return@Scaffold
        }
        LazyColumn(
            Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item {
                val cover = coverPicked
                val existing = coverExisting
                Box(
                    Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(12.dp))
                        .background(MaterialTheme.colorScheme.surfaceContainerHigh)
                        .clickable { pickCover = true; mediaPicker() },
                    contentAlignment = Alignment.Center,
                ) {
                    when {
                        cover != null -> AsyncImage(cover.preview, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                        existing != null && !coverRemoved -> AsyncImage(imageUrl(existing), null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                        else -> Text("＋ Добавить обложку", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                if (coverPicked != null || (coverExisting != null && !coverRemoved)) {
                    TextButton(onClick = { coverPicked = null; coverRemoved = true; dirty = true }) { Text("Убрать обложку") }
                }
            }
            item {
                OutlinedTextField(
                    value = title,
                    onValueChange = { title = it.take(MAX_ARTICLE_TITLE); dirty = true },
                    label = { Text("Заголовок") },
                    placeholder = { Text("Хотите что-то написать?") },
                    singleLine = false,
                    textStyle = MaterialTheme.typography.headlineSmall.copy(fontWeight = FontWeight.Bold),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            error?.let { message -> item { Text(message, color = MaterialTheme.colorScheme.error) } }
            itemsIndexed(blocks, key = { _, b -> b.id }) { index, block ->
                Card(shape = RoundedCornerShape(12.dp)) {
                    Column(Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(blockLabel(block.type), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                            TextButton(enabled = index > 0, onClick = { moveBlock(block.id, -1) }) { Text("↑") }
                            TextButton(enabled = index < blocks.lastIndex, onClick = { moveBlock(block.id, 1) }) { Text("↓") }
                            TextButton(enabled = blocks.size > 1, onClick = { removeBlock(block.id) }) {
                                Text("✕", color = MaterialTheme.colorScheme.error)
                            }
                        }
                        when (block.type) {
                            "image" -> {
                                val model: Any? = block.picked?.preview ?: block.src?.let { imageUrl(it) }
                                Box(
                                    Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(8.dp))
                                        .background(MaterialTheme.colorScheme.surfaceContainerHigh)
                                        .clickable { pickBlock = block.id; mediaPicker() },
                                    contentAlignment = Alignment.Center,
                                ) {
                                    if (model != null) AsyncImage(model, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                                    else Text("＋ Выбрать фото", color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                OutlinedTextField(
                                    value = block.caption,
                                    onValueChange = { value -> updateBlock(block.id) { it.copy(caption = value) } },
                                    label = { Text("Подпись к фото") },
                                    singleLine = true,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                            "list" -> OutlinedTextField(
                                value = block.text,
                                onValueChange = { value -> updateBlock(block.id) { it.copy(text = value) } },
                                label = { Text("Пункты — каждый с новой строки") },
                                minLines = 3,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            else -> OutlinedTextField(
                                value = block.text,
                                onValueChange = { value -> updateBlock(block.id) { it.copy(text = value) } },
                                label = { Text(blockLabel(block.type)) },
                                minLines = if (block.type == "h") 1 else 3,
                                textStyle = if (block.type == "h") MaterialTheme.typography.titleLarge.copy(fontWeight = FontWeight.Bold) else MaterialTheme.typography.bodyLarge,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }
            }
            item {
                Text("Добавить блок", fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 6.dp))
                Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf("p" to "Текст", "h" to "Заголовок", "quote" to "Цитата", "list" to "Список", "image" to "Фото").forEach { (type, label) ->
                        AssistChip(onClick = { addBlock(type) }, label = { Text(label) })
                    }
                }
            }
        }
    }
}
