package ru.anidale.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.delay
import ru.anidale.app.graphql.MentionSuggestionsQuery
import ru.anidale.app.graphql.fragment.OwnerFields

private val Typing = Regex("(^|\\s)@([^\\s@]{0,32})$")

/**
 * Подсказки при наборе @: пока последнее слово текста начинается с @, показываем людей
 * (друзей первыми). Выбор подставляет «@логин ».
 */
@Composable
fun MentionSuggestions(text: String, onText: (String) -> Unit, modifier: Modifier = Modifier) {
    val m = Typing.find(text)
    val search = m?.groupValues?.get(2)
    var people by remember { mutableStateOf<List<OwnerFields>>(emptyList()) }
    LaunchedEffect(search) {
        if (search == null) {
            people = emptyList()
            return@LaunchedEffect
        }
        delay(200)
        people = apollo.query(MentionSuggestionsQuery(search, Optional.present(8))).execute().data?.mentionSuggestions?.map { it.ownerFields }.orEmpty()
    }
    if (m == null || people.isEmpty()) return
    LazyRow(modifier, contentPadding = PaddingValues(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        items(people, key = { it.id ?: 0 }) { u ->
            AssistChip(
                onClick = {
                    val start = m.range.first + m.groupValues[1].length
                    onText(text.substring(0, start) + "@" + u.login.orEmpty() + " ")
                },
                label = {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Avatar(u.avatar.orEmpty(), 20.dp)
                        Text(u.login.orEmpty(), modifier = Modifier.padding(start = 6.dp))
                    }
                },
            )
        }
    }
}

