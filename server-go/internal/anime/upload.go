package anime

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/media"
)

// UploadHandler — /uploads/anime/video: загрузка серии потоком прямо на диск, мимо GraphQL.
// POST — тело запроса и есть файл (имя в заголовке X-File-Name), ответ — путь в anime/incoming.
// DELETE ?file=… — убрать загрузку, если серию так и не сохранили.
func (s *Service) UploadHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodDelete {
			w.Header().Set("Allow", "POST, DELETE")
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"message": "Метод не поддерживается"})
			return
		}
		if err := s.requireAdmin(r.Context()); err != nil {
			message := "Нет доступа"
			if public, ok := apperr.Public(err); ok {
				message = public
			}
			writeJSON(w, http.StatusForbidden, map[string]string{"message": message})
			return
		}
		if r.Method == http.MethodDelete {
			s.files.Discard(r.URL.Query().Get("file"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.ContentLength > MaxVideoSize {
			w.Header().Set("Connection", "close")
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"message": ErrTooLarge.Error()})
			return
		}
		// Кириллицу в заголовке не передать, поэтому клиент кодирует имя
		name, err := url.QueryUnescape(r.Header.Get("X-File-Name"))
		if err != nil || name == "" {
			name = "Видео"
		}
		video, err := s.files.SaveIncoming(r.Context(), r.Body, name)
		var rejected *media.ErrRejected
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, video)
		case errors.Is(err, ErrTooLarge):
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"message": err.Error()})
		case errors.As(err, &rejected):
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": rejected.Reason})
		default:
			s.log.Error("не удалось загрузить видео аниме", "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Не удалось загрузить видео"})
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
