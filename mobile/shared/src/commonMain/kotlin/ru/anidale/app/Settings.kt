package ru.anidale.app

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.foundation.background
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.BlacklistQuery
import ru.anidale.app.graphql.ChangePasswordMutation
import ru.anidale.app.graphql.DeleteAccountMutation
import ru.anidale.app.graphql.EditProfileMutation
import ru.anidale.app.graphql.EndOtherSessionsMutation
import ru.anidale.app.graphql.EndSessionMutation
import ru.anidale.app.graphql.MyProfileQuery
import ru.anidale.app.graphql.PrivacyQuery
import ru.anidale.app.graphql.ResendVerificationMutation
import ru.anidale.app.graphql.SessionsQuery
import ru.anidale.app.graphql.UnblockUserMutation
import ru.anidale.app.graphql.UpdatePrivacyMutation
import ru.anidale.app.graphql.type.PrivacyInput
import ru.anidale.app.graphql.type.UpdateUser

/** Разделы настроек — как на сайте. */
enum class SettingsPage(val title: String) {
    Profile("Профиль"),
    Theme("Оформление"),
    Privacy("Приватность"),
    Blacklist("Чёрный список"),
    Notifications("Уведомления"),
    Security("Пароль и почта"),
    Sessions("Активные сеансы"),
    Delete("Удаление аккаунта"),
}

@Composable
private fun Back(onBack: () -> Unit) = IconButton(onClick = onBack) { BackArrow() }

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Page(title: String, onBack: () -> Unit, actions: @Composable RowScope.() -> Unit = {}, content: @Composable (PaddingValues) -> Unit) {
    Scaffold(topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text(title, fontWeight = FontWeight.Bold) }, actions = actions) }) { content(it) }
}

@Composable
fun SettingsScreen(me: Me, onBack: () -> Unit, onPage: (SettingsPage) -> Unit) {
    Page("Настройки", onBack) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding).padding(horizontal = 8.dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceContainerLowest)) {
            items(SettingsPage.entries) { p ->
                Row(Modifier.fillMaxWidth().clickable { onPage(p) }.padding(horizontal = 24.dp, vertical = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(p.title, fontSize = 16.sp, modifier = Modifier.weight(1f), color = if (p == SettingsPage.Delete) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface)
                    Text("›", fontSize = 20.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            item {
                Text(
                    "Вы вошли как ${me.login} · ${me.email}",
                    fontSize = 12.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(24.dp),
                )
            }
        }
    }
}

@Composable
fun SettingsPageScreen(me: Me, page: SettingsPage, onBack: () -> Unit, onProfile: (Int) -> Unit, onLoggedOut: () -> Unit) {
    when (page) {
        SettingsPage.Profile -> ProfileSettings(me, onBack)
        SettingsPage.Privacy -> PrivacySettings(onBack)
        SettingsPage.Blacklist -> BlacklistSettings(onBack, onProfile)
        SettingsPage.Notifications -> NotificationSettingsScreen(onBack)
        SettingsPage.Security -> SecuritySettings(me, onBack)
        SettingsPage.Sessions -> SessionsSettings(onBack)
        SettingsPage.Delete -> DeleteAccount(onBack, onLoggedOut)
        SettingsPage.Theme -> ThemeSettingsPage(onBack)
    }
}

// ---------- Профиль ----------

@Composable
private fun ProfileSettings(me: Me, onBack: () -> Unit) {
    var loaded by remember { mutableStateOf(false) }
    var login by remember { mutableStateOf(me.login) }
    var birth by remember { mutableStateOf("") }
    var status by remember { mutableStateOf("") }
    var city by remember { mutableStateOf("") }
    var work by remember { mutableStateOf("") }
    var education by remember { mutableStateOf("") }
    var about by remember { mutableStateOf("") }
    var website by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        apollo.query(MyProfileQuery(me.id)).execute().data?.getUser?.let { u ->
            login = u.login
            birth = u.birthDate?.let { ms -> formatLocal(ms).substringBefore(' ') }.orEmpty()
            status = u.status.orEmpty(); city = u.city.orEmpty(); work = u.work.orEmpty()
            education = u.education.orEmpty(); about = u.about.orEmpty(); website = u.website.orEmpty()
        }
        loaded = true
    }
    Page("Профиль", onBack, actions = {
        TextButton(enabled = loaded && !busy, onClick = {
            val birthMs = if (birth.isBlank()) null else parseLocal("$birth 12:00")
            if (birth.isNotBlank() && birthMs == null) {
                message = "Дата рождения — в виде 05.03.2001"
                return@TextButton
            }
            busy = true
            scope.launch {
                val r = apollo.mutation(
                    EditProfileMutation(
                        Optional.present(
                            UpdateUser(
                                login = if (login.trim() != me.login) Optional.present(login.trim()) else Optional.Absent,
                                birthDate = Optional.presentIfNotNull(birthMs),
                                status = Optional.present(status.trim()),
                                city = Optional.present(city.trim()),
                                work = Optional.present(work.trim()),
                                education = Optional.present(education.trim()),
                                about = Optional.present(about.trim()),
                                website = Optional.present(website.trim()),
                            ),
                        ),
                    ),
                ).execute()
                busy = false
                message = if (r.data?.updateUser != null) "Сохранено" else r.errorText() ?: "Не сохранилось"
            }
        }) { Text("Сохранить") }
    }) { padding ->
        if (!loaded) return@Page Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        Column(Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            SiteField(login, { login = it.take(32) }, label = { Text("Логин") }, supportingText = { Text("Под этим именем вас видят в ленте и сообщениях") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(status, { status = it.take(140) }, label = { Text("Статус") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(birth, { birth = it.take(10) }, label = { Text("Дата рождения") }, placeholder = { Text("05.03.2001") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(city, { city = it.take(100) }, label = { Text("Город") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(work, { work = it.take(100) }, label = { Text("Работа") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(education, { education = it.take(100) }, label = { Text("Учёба") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(website, { website = it.take(200) }, label = { Text("Сайт") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            SiteField(about, { about = it.take(1000) }, label = { Text("О себе") }, minLines = 3, modifier = Modifier.fillMaxWidth())
            Text("Аватар и обложку меняйте на своей странице.", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            message?.let { Text(it, color = MaterialTheme.colorScheme.primary) }
        }
    }
}

// ---------- Приватность ----------

private val Audience = mapOf("all" to "Все", "friends" to "Друзья", "nobody" to "Никто")

@Composable
private fun PrivacySettings(onBack: () -> Unit) {
    var p by remember { mutableStateOf<PrivacyQuery.GetPrivacy?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) { p = apollo.query(PrivacyQuery()).execute().data?.getPrivacy }
    fun save(input: PrivacyInput) {
        scope.launch {
            val r = apollo.mutation(UpdatePrivacyMutation(input)).execute()
            r.data?.updatePrivacy?.let { u -> p = PrivacyQuery.GetPrivacy(u.profile, u.friends, u.messages, u.comments, u.showOnline) }
            error = if (r.data == null) r.errorText() else null
        }
    }
    Page("Приватность", onBack) { padding ->
        val v = p ?: return@Page Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        Column(Modifier.fillMaxSize().padding(padding).verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            Choice("Кто видит страницу и записи", v.profile, listOf("all", "friends")) { save(PrivacyInput(profile = Optional.present(it))) }
            Choice("Кто видит друзей и подписки", v.friends, listOf("all", "friends", "nobody")) { save(PrivacyInput(friends = Optional.present(it))) }
            Choice("Кто может писать в личку", v.messages, listOf("all", "friends", "nobody")) { save(PrivacyInput(messages = Optional.present(it))) }
            Choice("Кто может комментировать записи", v.comments, listOf("all", "friends", "nobody")) { save(PrivacyInput(comments = Optional.present(it))) }
            Row(Modifier.fillMaxWidth().clickable { save(PrivacyInput(showOnline = Optional.present(!v.showOnline))) }, verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Показывать «в сети»")
                    Text("Если выключить, другие увидят «был недавно»", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = v.showOnline, onCheckedChange = null)
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        }
    }
}

@Composable
private fun Choice(title: String, value: String, options: List<String>, onPick: (String) -> Unit) {
    Column {
        Text(title, fontWeight = FontWeight.SemiBold)
        Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            options.forEach { o -> FilterChip(selected = value == o, onClick = { if (value != o) onPick(o) }, label = { Text(Audience[o] ?: o) }) }
        }
    }
}

// ---------- Чёрный список ----------

@Composable
private fun BlacklistSettings(onBack: () -> Unit, onProfile: (Int) -> Unit) {
    var list by remember { mutableStateOf<List<BlacklistQuery.GetBlacklist>?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) { list = apollo.query(BlacklistQuery(Optional.present(200), Optional.present(0))).execute().data?.getBlacklist ?: emptyList() }
    Page("Чёрный список", onBack) { padding ->
        val l = list
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(12.dp)) {
            when {
                l == null -> item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                l.isEmpty() -> item { Text("В чёрном списке никого нет. Заблокировать человека можно на его странице.", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp)) }
                else -> items(l, key = { it.id }) { u ->
                    Row(Modifier.fillMaxWidth().clickable { onProfile(u.id) }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(u.avatar, 44.dp)
                        Text(u.login, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f).padding(start = 12.dp))
                        TextButton(onClick = {
                            scope.launch { if (apollo.mutation(UnblockUserMutation(u.id)).execute().data != null) list = list?.filter { it.id != u.id } }
                        }) { Text("Разблокировать") }
                    }
                }
            }
        }
    }
}

// ---------- Пароль и почта ----------

@Composable
private fun SecuritySettings(me: Me, onBack: () -> Unit) {
    var old by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    var pass2 by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<Pair<String, Boolean>?>(null) }
    var resent by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Page("Пароль и почта", onBack) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("Почта", fontWeight = FontWeight.Bold)
            Text(me.email + if (me.isActivated) " · подтверждена" else " · не подтверждена")
            if (!me.isActivated) {
                OutlinedButton(onClick = {
                    scope.launch {
                        val r = apollo.mutation(ResendVerificationMutation()).execute()
                        resent = if (r.data?.resendVerificationEmail == true) "Письмо отправлено — проверьте почту (и «Рассылки»)" else r.errorText() ?: "Не отправилось"
                    }
                }) { Text("Отправить письмо ещё раз") }
                resent?.let { Text(it, fontSize = 13.sp) }
            }
            HorizontalDivider(Modifier.padding(vertical = 8.dp))
            Text("Смена пароля", fontWeight = FontWeight.Bold)
            Text("Остальные сеансы завершатся, этот останется.", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            PasswordField(old, { old = it }, "Текущий пароль")
            PasswordField(pass, { pass = it }, "Новый пароль")
            PasswordField(pass2, { pass2 = it }, "Новый пароль ещё раз")
            Button(enabled = !busy && old.isNotEmpty() && pass.isNotEmpty() && pass2.isNotEmpty(), onClick = {
                busy = true
                scope.launch {
                    val r = apollo.mutation(ChangePasswordMutation(old, pass, pass2)).execute()
                    busy = false
                    message = if (r.data?.changePassword == true) {
                        old = ""; pass = ""; pass2 = ""
                        "Пароль изменён" to true
                    } else {
                        (r.errorText() ?: "Не получилось") to false
                    }
                }
            }) { Text("Сменить пароль") }
            message?.let { (t, ok) -> Text(t, color = if (ok) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error) }
        }
    }
}

@Composable
private fun PasswordField(value: String, onChange: (String) -> Unit, label: String) = SiteField(
    value,
    onChange,
    label = { Text(label) },
    singleLine = true,
    visualTransformation = PasswordVisualTransformation(),
    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
    modifier = Modifier.fillMaxWidth(),
)

// ---------- Сеансы ----------

@Composable
private fun SessionsSettings(onBack: () -> Unit) {
    var list by remember { mutableStateOf<List<SessionsQuery.Session>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var askAll by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    suspend fun load() { list = apollo.query(SessionsQuery()).execute().data?.sessions ?: emptyList() }
    LaunchedEffect(Unit) { load() }
    if (askAll) {
        AlertDialog(
            onDismissRequest = { askAll = false },
            title = { Text("Завершить все другие сеансы?") },
            text = { Text("На остальных устройствах придётся войти заново.") },
            confirmButton = {
                TextButton(onClick = {
                    askAll = false
                    scope.launch {
                        val n = apollo.mutation(EndOtherSessionsMutation()).execute().data?.endOtherSessions
                        notice = if (n != null) "Завершено сеансов: $n" else "Не получилось"
                        load()
                    }
                }) { Text("Завершить", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { askAll = false }) { Text("Отмена") } },
        )
    }
    Page("Активные сеансы", onBack) { padding ->
        val l = list
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            notice?.let { item { Text(it, color = MaterialTheme.colorScheme.primary) } }
            if (l == null) item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
            else {
                items(l, key = { it.id }) { s ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(if (s.mobile) "📱" else "💻", fontSize = 24.sp)
                        Column(Modifier.weight(1f).padding(start = 12.dp)) {
                            Text("${s.browser} · ${s.os}", fontWeight = FontWeight.SemiBold)
                            Text(
                                (if (s.current) "Этот сеанс" else "Был активен ${dayTime(s.lastActiveAt)}") + " · ${s.ip}",
                                fontSize = 12.sp,
                                color = if (s.current) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        if (!s.current) TextButton(onClick = {
                            scope.launch { if (apollo.mutation(EndSessionMutation(s.id)).execute().data?.endSession == true) list = list?.filter { it.id != s.id } }
                        }) { Text("Завершить") }
                    }
                }
                if (l.count { !it.current } > 0) item { OutlinedButton(onClick = { askAll = true }) { Text("Завершить все другие сеансы") } }
            }
        }
    }
}

// ---------- Удаление аккаунта ----------

@Composable
private fun DeleteAccount(onBack: () -> Unit, onDeleted: () -> Unit) {
    var pass by remember { mutableStateOf("") }
    var ask by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    if (ask) {
        AlertDialog(
            onDismissRequest = { ask = false },
            title = { Text("Удалить аккаунт?") },
            text = { Text("Страница сразу скроется, все сеансы завершатся. 7 дней удаление можно отменить, войдя снова; потом данные сотрутся навсегда.") },
            confirmButton = {
                TextButton(onClick = {
                    ask = false
                    busy = true
                    scope.launch {
                        val r = apollo.mutation(DeleteAccountMutation(pass)).execute()
                        busy = false
                        if (r.data?.deleteAccount != null) onDeleted() else error = r.errorText() ?: "Не получилось"
                    }
                }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { ask = false }) { Text("Отмена") } },
        )
    }
    Page("Удаление аккаунта", onBack) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("После удаления страница скрывается сразу. В течение 7 дней всё можно вернуть — просто войдите снова. Потом записи, сообщения и файлы сотрутся.")
            PasswordField(pass, { pass = it }, "Пароль для подтверждения")
            Button(
                onClick = { ask = true },
                enabled = pass.isNotEmpty() && !busy,
                colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
            ) { Text("Удалить аккаунт") }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        }
    }
}


// ---------- Оформление ----------

@Composable
private fun ThemeSettingsPage(onBack: () -> Unit) {
    Page("Оформление", onBack) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Тема", fontWeight = FontWeight.SemiBold)
            ThemeMode.entries.forEach { m ->
                Row(Modifier.fillMaxWidth().clickable { ThemeSettings.set(m) }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = ThemeSettings.mode == m, onClick = { ThemeSettings.set(m) })
                    Text(m.title, modifier = Modifier.padding(start = 8.dp))
                }
            }
            Text("Быстро переключить можно плиткой «Тёмный режим» в «Сервисах».", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
