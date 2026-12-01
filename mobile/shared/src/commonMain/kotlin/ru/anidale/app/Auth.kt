package ru.anidale.app

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private enum class AuthMode { Login, Register, Reset }

/** Экраны для гостя: вход, регистрация, восстановление пароля. */
@Composable
fun AuthScreen(state: SessionState.Guest, session: SessionViewModel) {
    var mode by remember { mutableStateOf(AuthMode.Login) }
    var email by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    var pass2 by remember { mutableStateOf("") }
    var consent by remember { mutableStateOf(false) }
    val uri = LocalUriHandler.current

    fun switch(to: AuthMode) {
        session.clearMessages()
        mode = to
    }

    fun submit() = when (mode) {
        AuthMode.Login -> session.login(email, pass)
        AuthMode.Register -> session.register(email, pass, pass2, consent)
        AuthMode.Reset -> session.requestReset(email)
    }

    Column(
        Modifier.widthIn(max = 420.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("AniDale", fontSize = 36.sp, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.primary)
        Text(
            when (mode) {
                AuthMode.Login -> "Вход"
                AuthMode.Register -> "Регистрация"
                AuthMode.Reset -> "Восстановление пароля"
            },
            style = MaterialTheme.typography.titleMedium,
        )
        OutlinedTextField(
            value = email,
            onValueChange = { email = it },
            label = { Text("Почта") },
            singleLine = true,
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Email,
                imeAction = if (mode == AuthMode.Reset) ImeAction.Done else ImeAction.Next,
            ),
            keyboardActions = KeyboardActions(onDone = { submit() }),
            modifier = Modifier.fillMaxWidth(),
        )
        if (mode != AuthMode.Reset) {
            OutlinedTextField(
                value = pass,
                onValueChange = { pass = it },
                label = { Text("Пароль") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Password,
                    imeAction = if (mode == AuthMode.Login) ImeAction.Done else ImeAction.Next,
                ),
                keyboardActions = KeyboardActions(onDone = { submit() }),
                modifier = Modifier.fillMaxWidth(),
            )
        }
        if (mode == AuthMode.Register) {
            OutlinedTextField(
                value = pass2,
                onValueChange = { pass2 = it },
                label = { Text("Пароль ещё раз") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                modifier = Modifier.fillMaxWidth(),
            )
            // Согласие по 152-ФЗ: без него сервер не регистрирует; ссылки — на документы сайта
            Row(verticalAlignment = Alignment.Top) {
                Checkbox(checked = consent, onCheckedChange = { consent = it })
                Column(Modifier.padding(top = 12.dp)) {
                    Text("Даю согласие на обработку персональных данных и подтверждаю, что ознакомился(-ась) с политикой", fontSize = 13.sp)
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Link("Согласие") { uri.openUri("$SITE_URL/consent") }
                        Link("Политика") { uri.openUri("$SITE_URL/privacy") }
                    }
                }
            }
        }
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        state.info?.let { Text(it, color = MaterialTheme.colorScheme.primary) }
        Spacer(Modifier.height(4.dp))
        Button(onClick = { submit() }, enabled = !state.busy, modifier = Modifier.fillMaxWidth().height(48.dp)) {
            if (state.busy) {
                CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            } else {
                Text(
                    when (mode) {
                        AuthMode.Login -> "Войти"
                        AuthMode.Register -> "Зарегистрироваться"
                        AuthMode.Reset -> "Прислать ссылку"
                    },
                )
            }
        }
        when (mode) {
            AuthMode.Login -> {
                TextButton(onClick = { switch(AuthMode.Register) }, modifier = Modifier.fillMaxWidth()) { Text("Нет аккаунта? Зарегистрироваться") }
                TextButton(onClick = { switch(AuthMode.Reset) }, modifier = Modifier.fillMaxWidth()) { Text("Забыли пароль?") }
            }
            else -> TextButton(onClick = { switch(AuthMode.Login) }, modifier = Modifier.fillMaxWidth()) { Text("Уже есть аккаунт? Войти") }
        }
    }
}

@Composable
private fun Link(text: String, onClick: () -> Unit) = Text(
    text,
    fontSize = 13.sp,
    color = MaterialTheme.colorScheme.primary,
    textDecoration = TextDecoration.Underline,
    modifier = Modifier.clickable(onClick = onClick),
)
