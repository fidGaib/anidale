package graph

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"anidale/graph/generated"
	"anidale/internal/platform/apperr"
)

// maxDepth — запросы глубже 10 вложенных полей отклоняются: так нельзя заставить сервер собирать гигантский ответ.
const maxDepth = 10

// Запрос с файлами: файл до 2 ГБ плюс запас на служебные части multipart
// (как client_max_body_size у /graphql в nginx). Отдельных пределов для картинок и вложений нет.
const maxUpload = 2100 << 20

// NewHandler — HTTP-обработчик /graphql.
func NewHandler(r *Resolver, production bool, log *slog.Logger) http.Handler {
	srv := handler.New(generated.NewExecutableSchema(generated.Config{Resolvers: r}))
	srv.AddTransport(transport.Options{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.POST{})
	srv.AddTransport(transport.MultipartForm{MaxMemory: 32 << 20, MaxUploadSize: maxUpload})
	srv.SetQueryCache(lru.New[*ast.QueryDocument](1000))
	// В продакшене схему по запросу не выдаём: так чужому труднее изучать API
	if !production {
		srv.Use(extension.Introspection{})
	}

	// Сложность: сотни алиасов одного тяжёлого поля не должны превращаться в сотни запросов к базе
	srv.Use(extension.FixedComplexityLimit(maxComplexity))

	srv.AroundOperations(func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		oc := graphql.GetOperationContext(ctx)
		if depth := operationDepth(oc.Operation, oc.Doc); depth > maxDepth {
			return graphql.OneShot(graphql.ErrorResponse(ctx,
				"Запрос слишком глубокий: %d уровней, допустимо не больше %d", depth, maxDepth))
		}
		if oc.Operation != nil && len(oc.Operation.SelectionSet) > maxRootFields {
			return graphql.OneShot(graphql.ErrorResponse(ctx,
				"Слишком много полей в одном запросе: %d, допустимо не больше %d", len(oc.Operation.SelectionSet), maxRootFields))
		}
		return next(ctx)
	})

	// Паника в резолвере: клиент получает «внутреннюю ошибку», подробности — в лог.
	srv.SetRecoverFunc(func(_ context.Context, p any) error {
		log.Error("паника в резолвере", "panic", p)
		return errors.New("internal")
	})

	srv.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		presented := graphql.DefaultErrorPresenter(ctx, err)
		if message, ok := apperr.Public(err); ok {
			presented.Message = message
			return presented
		}
		// Ошибки разбора и проверки запроса понятны клиенту как есть
		var gqlErr *gqlerror.Error
		if errors.As(err, &gqlErr) && gqlErr.Err == nil {
			return presented
		}
		path := ""
		if field := graphql.GetFieldContext(ctx); field != nil {
			path = field.Path().String()
		}
		log.Error("ошибка запроса", "path", path, "err", err)
		presented.Message = "Внутренняя ошибка сервера"
		return presented
	})
	return srv
}

// operationDepth — глубина вложенности полей с учётом фрагментов. Служебные поля __* не считаются.
func operationDepth(op *ast.OperationDefinition, doc *ast.QueryDocument) int {
	if op == nil {
		return 0
	}
	fragments := map[string]*ast.FragmentDefinition{}
	for _, f := range doc.Fragments {
		fragments[f.Name] = f
	}
	var depth func(set ast.SelectionSet, seen map[string]bool) int
	depth = func(set ast.SelectionSet, seen map[string]bool) int {
		deepest := 0
		for _, sel := range set {
			switch s := sel.(type) {
			case *ast.Field:
				if strings.HasPrefix(s.Name, "__") {
					continue
				}
				deepest = max(deepest, 1+depth(s.SelectionSet, seen))
			case *ast.InlineFragment:
				deepest = max(deepest, depth(s.SelectionSet, seen))
			case *ast.FragmentSpread:
				if seen[s.Name] || fragments[s.Name] == nil {
					continue
				}
				next := map[string]bool{s.Name: true}
				for k := range seen {
					next[k] = true
				}
				deepest = max(deepest, depth(fragments[s.Name].SelectionSet, next))
			}
		}
		return deepest
	}
	return depth(op.SelectionSet, map[string]bool{})
}
