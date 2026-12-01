package ru.anidale.app

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.LoginMutation
import ru.anidale.app.graphql.LogoutQuery
import ru.anidale.app.graphql.MeQuery

/** Кто вошёл. */
data class Me(val id: Int, val login: String, val email: String, val isActivated: Boolean, val isAdmin: Boolean)

sealed interface SessionState {
    /** Проверяем сохранённую сессию при запуске. */
    data object Checking : SessionState
    data class Guest(val error: String? = null, val busy: Boolean = false) : SessionState
    data class SignedIn(val me: Me) : SessionState
}

class SessionViewModel : ViewModel() {
    private val _state = MutableStateFlow<SessionState>(SessionState.Checking)
    val state: StateFlow<SessionState> = _state.asStateFlow()

    init {
        viewModelScope.launch { restore() }
    }

    /** Сессия из cookie, сохранённых с прошлого входа. */
    private suspend fun restore() {
        val r = apollo.query(MeQuery()).execute()
        val user = r.data?.refresh
        _state.value = if (user != null) {
            SessionState.SignedIn(Me(user.id, user.login, user.email, user.isActivated, user.isAdmin))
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

    fun logout() {
        viewModelScope.launch {
            apollo.query(LogoutQuery()).execute()
            _state.value = SessionState.Guest()
        }
    }
}
