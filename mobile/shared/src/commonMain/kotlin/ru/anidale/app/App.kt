package ru.anidale.app

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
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

@Serializable private data object ConversationsRoute

@Serializable private data class ChatRoute(val id: Int, val login: String, val avatar: String)

@Serializable private data object NewChatRoute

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
                ) { LoginScreen(s, session::login) }
                is SessionState.SignedIn -> SignedIn(s.me, session::logout)
            }
        }
    }
}

/** Вошли: сокет событий включён, экраны — список диалогов и чат. */
@Composable
private fun SignedIn(me: Me, onLogout: () -> Unit) {
    DisposableEffect(me.id) {
        Realtime.start()
        onDispose { Realtime.stop() }
    }
    val nav = rememberNavController()
    NavHost(nav, startDestination = ConversationsRoute) {
        composable<ConversationsRoute> {
            ConversationsScreen(
                me,
                onOpen = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) },
                onNewChat = { nav.navigate(NewChatRoute) },
                onLogout = onLogout,
            )
        }
        composable<NewChatRoute> {
            NewChatScreen(
                me,
                // Из поиска сразу в чат; «назад» из чата — к списку, не к поиску
                onOpen = { nav.navigate(ChatRoute(it.id, it.login, it.avatar)) { popUpTo(ConversationsRoute) } },
                onBack = { nav.popBackStack() },
            )
        }
        composable<ChatRoute> { entry ->
            val r = entry.toRoute<ChatRoute>()
            ChatScreen(me, Peer(r.id, r.login, r.avatar), onBack = { nav.popBackStack() })
        }
    }
}

@Composable
private fun LoginScreen(state: SessionState.Guest, onLogin: (String, String) -> Unit) {
    var email by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    Column(
        Modifier.widthIn(max = 420.dp).fillMaxWidth().padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("AniDale", fontSize = 36.sp, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.primary)
        Text("Вход", style = MaterialTheme.typography.titleMedium)
        OutlinedTextField(
            value = email,
            onValueChange = { email = it },
            label = { Text("Почта") },
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next),
            modifier = Modifier.fillMaxWidth(),
        )
        OutlinedTextField(
            value = pass,
            onValueChange = { pass = it },
            label = { Text("Пароль") },
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { onLogin(email, pass) }),
            modifier = Modifier.fillMaxWidth(),
        )
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        Spacer(Modifier.height(4.dp))
        Button(
            onClick = { onLogin(email, pass) },
            enabled = !state.busy,
            modifier = Modifier.fillMaxWidth().height(48.dp),
        ) {
            if (state.busy) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) else Text("Войти")
        }
    }
}
