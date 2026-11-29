package graph

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/99designs/gqlgen/complexity"
	"github.com/vektah/gqlparser/v2"

	"anidale/graph/generated"
)

// Все запросы клиента (loadtest/queries.json — их замороженные тексты) должны проходить пределы сервера:
// иначе после ужесточения лимитов сломается сам сайт.
func TestClientQueriesFitComplexity(t *testing.T) {
	raw, err := os.ReadFile("../../loadtest/queries.json")
	if err != nil {
		t.Skip("нет loadtest/queries.json:", err)
	}
	var queries map[string]string
	if err := json.Unmarshal(raw, &queries); err != nil {
		t.Fatal(err)
	}
	es := generated.NewExecutableSchema(generated.Config{Resolvers: &Resolver{}})
	worst, worstName := 0, ""
	for name, text := range queries {
		doc, errs := gqlparser.LoadQuery(es.Schema(), text)
		if errs != nil {
			t.Errorf("%s: запрос не разбирается схемой: %v", name, errs)
			continue
		}
		for _, op := range doc.Operations {
			c := complexity.Calculate(context.Background(), es, op, nil)
			if c > worst {
				worst, worstName = c, name
			}
			if c > maxComplexity {
				t.Errorf("%s: сложность %d больше предела %d", name, c, maxComplexity)
			}
			if n := len(op.SelectionSet); n > maxRootFields {
				t.Errorf("%s: %d полей верхнего уровня больше предела %d", name, n, maxRootFields)
			}
			if d := operationDepth(op, doc); d > maxDepth {
				t.Errorf("%s: глубина %d больше %d", name, d, maxDepth)
			}
		}
	}
	t.Logf("самый сложный запрос клиента: %s = %d (предел %d)", worstName, worst, maxComplexity)
}
