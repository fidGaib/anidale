package ru.anidale.app

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.ReportedPostsQuery
import ru.anidale.app.graphql.ResolvePostReportsMutation

private val ReasonLabel = mapOf("spam" to "Спам", "abuse" to "Оскорбления", "adult" to "18+", "violence" to "Насилие", "other" to "Другое")

/** Жалобы на записи (администратор): удалить запись или отклонить жалобы. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ReportsScreen(onBack: () -> Unit, onProfile: (Int) -> Unit) {
    var items by remember { mutableStateOf<List<ReportedPostsQuery.ReportedPost>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        val r = apollo.query(ReportedPostsQuery(Optional.present(50), Optional.present(0))).execute()
        items = r.data?.reportedPosts
        error = r.errorText()
    }
    fun resolve(id: Int, remove: Boolean) {
        scope.launch {
            val r = apollo.mutation(ResolvePostReportsMutation(id, remove)).execute()
            if (r.data?.resolvePostReports == true) items = items?.filter { it.post.postFields.id != id } else error = r.errorText() ?: "Не получилось"
        }
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) } },
                title = { Text("Жалобы" + (items?.size?.takeIf { it > 0 }?.let { " · $it" } ?: ""), fontWeight = FontWeight.Bold) },
            )
        },
    ) { padding ->
        val list = items
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(10.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            error?.let { item { Text(it, color = MaterialTheme.colorScheme.error) } }
            when {
                list == null -> item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                list.isEmpty() -> item { Text("Открытых жалоб нет", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp)) }
                else -> items(list, key = { it.post.postFields.id ?: 0 }) { rp ->
                    val post = rp.post.postFields.toModel()
                    Column {
                        Text(
                            "Жалоб: ${rp.reportsCount} · " + rp.reasons.joinToString { "${ReasonLabel[it.reason] ?: it.reason} ${it.count}" },
                            fontSize = 13.sp,
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.padding(bottom = 6.dp),
                        )
                        PostCard(post, onLike = {}, onComments = {}, onRepost = {}, onMenu = {}, onPhoto = { _, _ -> }, onVideo = {}, onTrack = {}, onVote = { _, _ -> }, onRetract = {}, onProfile = onProfile)
                        Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = { resolve(post.id, true) }, colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)) { Text("Удалить запись") }
                            OutlinedButton(onClick = { resolve(post.id, false) }) { Text("Отклонить жалобы") }
                        }
                    }
                }
            }
        }
    }
}
