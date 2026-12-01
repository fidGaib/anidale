package ru.anidale.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.ResetPasswordMutation
import ru.anidale.app.graphql.VerifyEmailMutation

/**
 * Ссылки из писем, открытые в приложении: https://anidale.ru/verify-email?token=… и /reset-password?token=….
 * Работают и без входа (новый пароль задают как раз когда войти не получается).
 */
@Composable
fun EmailLinkDialog(path: String, token: String, onDone: (verified: Boolean) -> Unit) {
    if (path.startsWith("/verify-email")) VerifyDialog(token, onDone) else ResetDialog(token) { onDone(false) }
}

@Composable
private fun VerifyDialog(token: String, onDone: (Boolean) -> Unit) {
    var result by remember { mutableStateOf<Pair<Boolean, String>?>(null) }
    LaunchedEffect(token) {
        val r = apollo.mutation(VerifyEmailMutation(token)).execute()
        result = if (r.data?.verifyEmail == true) true to "Почта подтверждена — теперь можно писать записи и комментарии."
        else false to (r.errorText() ?: "Ссылка устарела или уже использована. Запросите письмо ещё раз в настройках.")
    }
    AlertDialog(
        onDismissRequest = { result?.let { onDone(it.first) } },
        title = { Text("Подтверждение почты") },
        text = { result?.let { Text(it.second) } ?: CircularProgressIndicator() },
        confirmButton = { TextButton(enabled = result != null, onClick = { onDone(result?.first == true) }) { Text("Хорошо") } },
    )
}

@Composable
private fun ResetDialog(token: String, onDone: () -> Unit) {
    var pass by remember { mutableStateOf("") }
    var pass2 by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var done by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    AlertDialog(
        onDismissRequest = { if (!busy) onDone() },
        title = { Text("Новый пароль") },
        text = {
            if (done) {
                Text("Пароль изменён. Все сеансы завершены — войдите с новым паролем.")
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf(pass to "Новый пароль", pass2 to "Ещё раз").forEachIndexed { i, (v, label) ->
                        OutlinedTextField(
                            v,
                            { if (i == 0) pass = it else pass2 = it },
                            label = { Text(label) },
                            singleLine = true,
                            visualTransformation = PasswordVisualTransformation(),
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            }
        },
        confirmButton = {
            if (done) TextButton(onClick = onDone) { Text("Войти") }
            else TextButton(enabled = !busy && pass.isNotEmpty() && pass2.isNotEmpty(), onClick = {
                busy = true
                scope.launch {
                    val r = apollo.mutation(ResetPasswordMutation(token, pass, pass2)).execute()
                    busy = false
                    if (r.data?.resetPassword == true) done = true else error = r.errorText() ?: "Ссылка устарела — запросите новую"
                }
            }) { Text("Сохранить") }
        },
        dismissButton = { if (!done) TextButton(enabled = !busy, onClick = onDone) { Text("Отмена") } },
    )
}
