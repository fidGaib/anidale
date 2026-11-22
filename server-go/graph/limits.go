package graph

import (
	"net/http"
	"strings"
)

// maxComplexity — предел «стоимости» одной операции: каждое поле — 1 (gqlgen по умолчанию).
// Самый тяжёлый запрос клиента стоит заметно меньше (проверяет TestClientQueriesFitComplexity), а сотни
// алиасов одного списка (a1: getPosts … a300: getPosts) отклоняются, не дойдя до базы.
const maxComplexity = 600

// maxRootFields — сколько полей верхнего уровня (вместе с алиасами) в одной операции.
// Клиенту хватает единиц; алиасы — главный способ размножить тяжёлый запрос.
const maxRootFields = 20

// maxJSONBody — тело обычного (не multipart) запроса GraphQL. gqlgen читает его в память целиком,
// а nginx пропускает на /graphql до 2100 МБ ради загрузок — без этого предела один запрос забирал бы память.
// Самая длинная статья — 60 000 символов текста, в JSON это меньше мегабайта.
const maxJSONBody = 2 << 20

// QuotaFunc решает, можно ли принять загрузку размером bytes (multipart-запрос); ошибка — текст для человека.
type QuotaFunc func(r *http.Request, bytes int64) error

// WithLimits ограничивает тело запроса к /graphql: JSON — maxJSONBody, загрузки с файлами — квотой quota
// (по Content-Length, до чтения тела). Без Content-Length загрузка не принимается: размер нечем проверить.
func WithLimits(next http.Handler, quota QuotaFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
				if r.ContentLength < 0 {
					http.Error(w, "Не указан размер запроса", http.StatusLengthRequired)
					return
				}
				if quota != nil {
					if err := quota(r, r.ContentLength); err != nil {
						writeGraphQLError(w, http.StatusTooManyRequests, err.Error())
						return
					}
				}
			} else {
				if r.ContentLength > maxJSONBody {
					writeGraphQLError(w, http.StatusRequestEntityTooLarge, "Запрос слишком большой")
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// writeGraphQLError — ошибка в формате ответа GraphQL: клиент Apollo покажет её текст как обычно.
func writeGraphQLError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(message)
	_, _ = w.Write([]byte(`{"errors":[{"message":"` + escaped + `"}],"data":null}`))
}
