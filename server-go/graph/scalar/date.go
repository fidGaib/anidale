// Package scalar — скаляры GraphQL.
package scalar

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/99designs/gqlgen/graphql"
)

// MarshalDate отдаёт дату числом миллисекунд с 1970 года — так её ждёт клиент.
func MarshalDate(t time.Time) graphql.Marshaler {
	return graphql.WriterFunc(func(w io.Writer) {
		_, _ = io.WriteString(w, strconv.FormatInt(t.UnixMilli(), 10))
	})
}

// UnmarshalDate принимает миллисекунды (число). Время возвращается в UTC.
func UnmarshalDate(v any) (time.Time, error) {
	var ms int64
	switch value := v.(type) {
	case int:
		ms = int64(value)
	case int64:
		ms = value
	case float64:
		ms = int64(value)
	case json.Number:
		n, err := value.Int64()
		if err != nil {
			f, ferr := value.Float64()
			if ferr != nil {
				return time.Time{}, fmt.Errorf("дата должна быть числом миллисекунд")
			}
			n = int64(f)
		}
		ms = n
	default:
		return time.Time{}, fmt.Errorf("дата должна быть числом миллисекунд")
	}
	return time.UnixMilli(ms).UTC(), nil
}
