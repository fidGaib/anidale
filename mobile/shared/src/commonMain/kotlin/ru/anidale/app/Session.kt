package ru.anidale.app

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.LoginMutation
import ru.anidale.app.graphql.LogoutQuery
import ru.anidale.app.graphql.MeQuery
import ru.anidale.app.graphql.RegistrationMutation
import ru.anidale.app.graphql.RequestPasswordResetMutation

/** Кто вошёл. */
data class Me(val id: Int, val login: String, val email: String, val isActivated: Boolean, val isAdmin: Boolean, val avatar: String = "")

sealed interface SessionState {
    /** Проверяем сохранённую сессию при запуске. */
    data object Checking : SessionState
    /** info — нейтральное сообщение (например, «письмо отправлено»). */
    data class Guest(val error: String? = null, val busy: Boolean = false, val info: String? = null) : SessionState
    data class SignedIn(val me: Me) : SessionState
}

class SessionViewModel : ViewModel() {
    private val _state = MutableStateFlow<SessionState>(SessionState.Checking)
    val state: StateFlow<SessionState> = _state.asStateFlow()

    init {
        viewModelScope.launch { restore() }
    }

    /** Сессия из cookie, сохранённых с прошлого входа. */
    /** Перечитать сессию (например, после подтверждения почты по ссылке). */
    fun reload() {
        viewModelScope.launch { restore() }
    }

    private suspend fun restore() {
        val r = apollo.query(MeQuery()).execute()
        val user = r.data?.refresh
        _state.value = if (user != null) {
            SessionState.SignedIn(Me(user.id, user.login, user.email, user.isActivated, user.isAdmin, user.avatar))
        } else {
            SessionState.Guest()
        }
    }

    fun login(email: String, pass: String) {
        if (email.isBlank() || pass.isBlank()) {
            _state.value = SessionState.Guest(error = "Введите почту и пароль")
            return
        }
        _state.value = SessionState.Guest(busy = true)
        viewModelScope.launch {
            val r = apollo.mutation(LoginMutation(email.trim(), pass)).execute()
            val user = r.data?.login
            if (user == null) {
                _state.value = SessionState.Guest(error = r.errorText() ?: "Не удалось войти")
                return@launch
            }
            // Права (админ) приходят только в refresh — догружаем полный профиль
            restore()
        }
    }

    /** Регистрация: сервер сразу открывает сессию и шлёт письмо для подтверждения почты. */
    fun register(email: String, pass: String, pass2: String, consent: Boolean) {
        when {
            email.isBlank() || pass.isBlank() -> {
                _state.value = SessionState.Guest(error = "Введите почту и пароль"); return
            }
            pass != pass2 -> {
                _state.value = SessionState.Guest(error = "Пароли не совпадают"); return
            }
            !consent -> {
                _state.value = SessionState.Guest(error = "Нужно согласие на обработку персональных данных"); return
            }
        }
        _state.value = SessionState.Guest(busy = true)
        viewModelScope.launch {
            val r = apollo.mutation(RegistrationMutation(email.trim(), pass, pass2, Optional.present(true))).execute()
            if (r.data?.registration == null) {
                _state.value = SessionState.Guest(error = r.errorText() ?: "Не удалось зарегистрироваться")
                return@launch
            }
            restore()
        }
    }

    /** Ссылка для нового пароля на почту. Ответ одинаковый, есть такая почта или нет. */
    fun requestReset(email: String) {
        if (email.isBlank()) {
            _state.value = SessionState.Guest(error = "Введите почту"); return
        }
        _state.value = SessionState.Guest(busy = true)
        viewModelScope.launch {
            val r = apollo.mutation(RequestPasswordResetMutation(email.trim())).execute()
            _state.value = if (r.data != null) {
                SessionState.Guest(info = "Если такая почта есть, на неё придёт письмо со ссылкой. Ссылка действует 1 час.")
            } else {
                SessionState.Guest(error = r.errorText() ?: "Не получилось")
            }
        }
    }

    /** Сбросить ошибку и сообщение при переходе между экранами входа. */
    fun clearMessages() {
        if (_state.value is SessionState.Guest) _state.value = SessionState.Guest()
    }

    fun logout() {
        viewModelScope.launch {
            apollo.query(LogoutQuery()).execute()
            _state.value = SessionState.Guest()
        }
    }
}
