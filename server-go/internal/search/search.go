// Package search — полнотекстовый поиск через сервис search (Rust, tantivy, gRPC).
//
// Индекс — копия поисковых текстов из базы: логины, тексты записей, названия треков, сообществ и релизов.
// Обновляется сам: триггеры базы шлют в канал search строку "<вид>:<id>" при каждой записи, правке
// или удалении (миграция 00003), а Run слушает канал и пересылает строки в индекс. Пока сервер
// был выключен, уведомления терялись бы — поэтому при запуске и раз в 10 минут число документов
// каждого вида сверяется с базой и при расхождении вид переиндексируется целиком.
//
// Пока вид не сверен или сервис search недоступен, Hits отвечает ok = false, и модули ищут
// прежним поиском по подстроке: сайт работает и без search.
package search

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"anidale/internal/platform/searchpb"
)

// Виды документов — как в сервисе search.
const (
	Users       = "user"
	Posts       = "post"
	Music       = "music"
	Communities = "community"
	Anime       = "anime"
)

const (
	// maxHits — сколько найденных id берётся из индекса; дальше SQL отсекает невидимое и листает страницы.
	maxHits      = 1000
	queryTimeout = 2 * time.Second
	syncEvery    = 10 * time.Minute
	// pingEvery — как часто проверять, что сервис search жив и не перезапускался.
	pingEvery   = 15 * time.Second
	retryEvery  = 30 * time.Second
	pageSize    = 1000
	batchWindow = 200 * time.Millisecond
)

// source — откуда берётся документ вида: таблица и выражения заголовка (ищется и по подстроке) и текста.
// Выражения — константы этого файла, пользовательских данных в SQL нет.
type source struct {
	table, title, body string
}

var sources = map[string]source{
	Users:       {`"User"`, `login`, `''`},
	Posts:       {`"Post"`, `''`, `description`},
	Music:       {`"Music"`, `title || ' ' || artist`, `''`},
	Communities: {`"Community"`, `name`, `description`},
	Anime:       {`"AnimeRelease"`, `title || ' ' || "originalTitle"`, `''`},
}

var kinds = []string{Users, Posts, Music, Communities, Anime}

type Service struct {
	conn   *grpc.ClientConn
	api    searchpb.SearchClient
	db     *pgxpool.Pool
	log    *slog.Logger
	ready  sync.Map // вид → true, когда индекс сверен с базой
	warned atomic.Bool
	// instance — метка запуска сервиса search, с которым сверен индекс
	instance string
}

// Dial не ждёт соединения: search может запуститься позже.
func Dial(addr string, pool *pgxpool.Pool, log *slog.Logger) (*Service, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Service{conn: conn, api: searchpb.NewSearchClient(conn), db: pool, log: log}, nil
}

func (s *Service) Close() error { return s.conn.Close() }

// Hits — id документов вида, самые подходящие первыми. ok = false — индексом пользоваться нельзя
// (сервис недоступен или вид ещё не сверен), нужен прежний поиск. Нулевой *Service тоже отвечает false.
func (s *Service) Hits(ctx context.Context, kind, text string) (ids []int, ok bool) {
	text = strings.TrimSpace(text)
	if s == nil || text == "" {
		return nil, false
	}
	if ready, _ := s.ready.Load(kind); ready != true {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := s.api.Query(ctx, &searchpb.QueryRequest{Kind: kind, Text: text, Limit: maxHits})
	if err != nil {
		if !s.warned.Swap(true) {
			s.log.Warn("поиск по индексу недоступен, ищем по подстроке", "err", err)
		}
		return nil, false
	}
	s.warned.Store(false)
	ids = make([]int, len(res.Ids))
	for i, id := range res.Ids {
		ids[i] = int(id)
	}
	return ids, true
}

// Run держит индекс в согласии с базой, пока не отменён ctx.
func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		err := s.session(ctx)
		s.markAll(false)
		if ctx.Err() != nil {
			return
		}
		s.log.Warn("синхронизация поиска прервана, повтор через 30 с", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryEvery):
		}
	}
}

func (s *Service) markAll(ready bool) {
	for _, k := range kinds {
		s.ready.Store(k, ready)
	}
}

// session — одно подключение: LISTEN, сверка, затем обработка уведомлений. Возвращается при ошибке.
func (s *Service) session(ctx context.Context) error {
	conn, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	// Сначала подписка, потом сверка: правки, сделанные во время переиндексации, не потеряются
	if _, err := conn.Exec(ctx, "LISTEN search"); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), "UNLISTEN search") }()
	if err := s.syncAll(ctx); err != nil {
		return err
	}

	notes := make(chan string, 4096)
	listenErr := make(chan error, 1)
	listenCtx, stopListen := context.WithCancel(ctx)
	defer stopListen()
	go func() {
		for {
			n, err := conn.Conn().WaitForNotification(listenCtx)
			if err != nil {
				listenErr <- err
				return
			}
			notes <- n.Payload
		}
	}()

	tick := time.NewTicker(syncEvery)
	defer tick.Stop()
	// Перезапущенный search мог создать индекс заново: проверяем метку запуска
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	pending := map[string]map[int]bool{}
	var flush <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-listenErr:
			return err
		case <-tick.C:
			if err := s.syncAll(ctx); err != nil {
				return err
			}
		case <-ping.C:
			stats, err := s.api.Stats(ctx, &searchpb.StatsRequest{})
			if err != nil {
				return err
			}
			if stats.Instance != s.instance {
				s.log.Info("поиск: сервис search перезапущен, сверяем индекс")
				if err := s.syncAll(ctx); err != nil {
					return err
				}
			}
		case payload := <-notes:
			kind, idText, found := strings.Cut(payload, ":")
			id, err := strconv.Atoi(idText)
			if !found || err != nil || sources[kind] == (source{}) {
				continue
			}
			if pending[kind] == nil {
				pending[kind] = map[int]bool{}
			}
			pending[kind][id] = true
			// Пачка за 200 мс: массовое удаление или импорт — один запрос к индексу, а не тысячи
			if flush == nil {
				flush = time.After(batchWindow)
			}
		case <-flush:
			flush = nil
			for kind, set := range pending {
				ids := make([]int, 0, len(set))
				for id := range set {
					ids = append(ids, id)
				}
				if err := s.refresh(ctx, kind, ids); err != nil {
					return err
				}
			}
			pending = map[string]map[int]bool{}
		}
	}
}

// syncAll сверяет число документов каждого вида с базой и переиндексирует разошедшиеся виды.
func (s *Service) syncAll(ctx context.Context) error {
	stats, err := s.api.Stats(ctx, &searchpb.StatsRequest{})
	if err != nil {
		return err
	}
	s.instance = stats.Instance
	for _, kind := range kinds {
		var count int
		if err := s.db.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s`, sources[kind].table)).Scan(&count); err != nil {
			return err
		}
		if uint64(count) != stats.Docs[kind] {
			s.ready.Store(kind, false)
			started := time.Now()
			if err := s.reindex(ctx, kind); err != nil {
				return err
			}
			s.log.Info("поиск: вид переиндексирован", "kind", kind, "docs", count, "took", time.Since(started).Round(time.Millisecond))
		}
		s.ready.Store(kind, true)
	}
	return nil
}

func (s *Service) reindex(ctx context.Context, kind string) error {
	if _, err := s.api.Clear(ctx, &searchpb.ClearRequest{Kind: kind}); err != nil {
		return err
	}
	src := sources[kind]
	after := 0
	for {
		rows, err := s.db.Query(ctx, fmt.Sprintf(
			`SELECT id, %s, %s FROM %s WHERE id > $1 ORDER BY id LIMIT %d`, src.title, src.body, src.table, pageSize), after)
		if err != nil {
			return err
		}
		docs, err := collect(rows, kind)
		if err != nil {
			return err
		}
		if len(docs) == 0 {
			return nil
		}
		if _, err := s.api.Upsert(ctx, &searchpb.UpsertRequest{Docs: docs}); err != nil {
			return err
		}
		after = int(docs[len(docs)-1].Id)
	}
}

// refresh перечитывает документы из базы: найденные заменяются в индексе, исчезнувшие удаляются.
func (s *Service) refresh(ctx context.Context, kind string, ids []int) error {
	src := sources[kind]
	rows, err := s.db.Query(ctx, fmt.Sprintf(`SELECT id, %s, %s FROM %s WHERE id = ANY($1)`, src.title, src.body, src.table), ids)
	if err != nil {
		return err
	}
	docs, err := collect(rows, kind)
	if err != nil {
		return err
	}
	if len(docs) > 0 {
		if _, err := s.api.Upsert(ctx, &searchpb.UpsertRequest{Docs: docs}); err != nil {
			return err
		}
	}
	found := map[int64]bool{}
	for _, d := range docs {
		found[d.Id] = true
	}
	var gone []int64
	for _, id := range ids {
		if !found[int64(id)] {
			gone = append(gone, int64(id))
		}
	}
	if len(gone) > 0 {
		if _, err := s.api.Delete(ctx, &searchpb.DeleteRequest{Kind: kind, Ids: gone}); err != nil {
			return err
		}
	}
	return nil
}

func collect(rows pgx.Rows, kind string) ([]*searchpb.Doc, error) {
	defer rows.Close()
	var docs []*searchpb.Doc
	for rows.Next() {
		var (
			id          int
			title, body *string
		)
		if err := rows.Scan(&id, &title, &body); err != nil {
			return nil, err
		}
		docs = append(docs, &searchpb.Doc{Kind: kind, Id: int64(id), Title: deref(title), Body: deref(body)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return docs, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
