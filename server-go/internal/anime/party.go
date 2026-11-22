package anime

import (
	"context"
	"crypto/rand"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
)

// Совместный просмотр: ведущий создаёт комнату и делится кодом, участники входят по нему.
// Любой участник может поставить паузу, перемотать или сменить серию — остальные получают
// событие watchParty по WebSocket и подстраивают свой плеер.

const (
	partyCodeLength = 8
	partyMaxMembers = 20
	partyIdle       = 24 * time.Hour
)

// Party — комната совместного просмотра (тип WatchParty).
type Party struct {
	Code      string          `json:"code"`
	Host      content.Owner   `json:"host"`
	ReleaseID int             `json:"releaseId"`
	EpisodeID int             `json:"episodeId"`
	Position  float64         `json:"position"`
	Paused    bool            `json:"paused"`
	UpdatedAt time.Time       `json:"updatedAt"`
	Members   []content.Owner `json:"members"`
}

// PartyEvent — событие для участников: что изменилось и кто это сделал.
type PartyEvent struct {
	Party *Party `json:"party"`
	By    int    `json:"by"`
	// Action: sync — плеер, join — вошёл, leave — вышел, close — комната закрыта
	Action string `json:"action"`
}

// Realtime — рассылка по WebSocket (realtime.Hub).
type Realtime interface {
	ToUsers(ctx context.Context, event string, data any, users ...int)
}

// SetRealtime подключает рассылку событий совместного просмотра.
func (s *Service) SetRealtime(hub Realtime) { s.hub = hub }

// Код без похожих символов (0/O, 1/I/l): его диктуют голосом и вводят руками.
const partyAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newPartyCode() string {
	b := make([]byte, partyCodeLength)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = partyAlphabet[int(b[i])%len(partyAlphabet)]
	}
	return string(b)
}

func normCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func (s *Service) loadParty(ctx context.Context, code string) (*Party, error) {
	var p Party
	err := s.db.QueryRow(ctx, `
		SELECT w.code, w."releaseId", w."episodeId", w.position, w.paused, w."updatedAt", u.id, u.login, u.avatar
		FROM "WatchParty" w JOIN "User" u ON u.id = w."hostId"
		WHERE w.code = $1 AND w."updatedAt" > now() - $2::interval`, code, partyIdle.String()).
		Scan(&p.Code, &p.ReleaseID, &p.EpisodeID, &p.Position, &p.Paused, &p.UpdatedAt, &p.Host.ID, &p.Host.Login, &p.Host.Avatar)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT u.id, u.login, u.avatar FROM "WatchPartyMember" m JOIN "User" u ON u.id = m."userId"
		WHERE m.code = $1 ORDER BY m."joinedAt"`, code)
	if err != nil {
		return nil, err
	}
	p.Members, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (content.Owner, error) {
		var o content.Owner
		return o, r.Scan(&o.ID, &o.Login, &o.Avatar)
	})
	return &p, err
}

// broadcast — событие всем участникам, кроме того, кто его вызвал.
func (s *Service) broadcast(ctx context.Context, p *Party, by int, action string) {
	if s.hub == nil || p == nil {
		return
	}
	var to []int
	for _, m := range p.Members {
		if m.ID != by {
			to = append(to, m.ID)
		}
	}
	if len(to) > 0 {
		s.hub.ToUsers(ctx, "watchParty", PartyEvent{Party: p, By: by, Action: action}, to...)
	}
}

func (s *Service) episodeOfRelease(ctx context.Context, releaseID, episodeID int) error {
	release, err := s.Release(ctx, releaseID)
	if err != nil {
		return err
	}
	if release == nil {
		return apperr.New("Релиз не найден")
	}
	for _, e := range release.Episodes {
		if e.ID == episodeID {
			return nil
		}
	}
	return apperr.New("Серия не найдена")
}

// WatchParty — комната по коду; nil — нет или закрыта.
func (s *Service) WatchParty(ctx context.Context, code string) (*Party, error) {
	return s.loadParty(ctx, normCode(code))
}

// CreateWatchParty создаёт комнату, ведущий сразу в ней.
func (s *Service) CreateWatchParty(ctx context.Context, releaseID, episodeID int) (*Party, error) {
	if err := s.requirePlayback(); err != nil {
		return nil, err
	}
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.episodeOfRelease(ctx, releaseID, episodeID); err != nil {
		return nil, err
	}
	// Заодно убираем заброшенные комнаты
	_, _ = s.db.Exec(ctx, `DELETE FROM "WatchParty" WHERE "updatedAt" < now() - $1::interval`, partyIdle.String())
	code := newPartyCode()
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO "WatchParty" (code, "hostId", "releaseId", "episodeId") VALUES ($1, $2, $3, $4)`,
			code, sess.ID, releaseID, episodeID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO "WatchPartyMember" (code, "userId") VALUES ($1, $2)`, code, sess.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.loadParty(ctx, code)
}

// JoinWatchParty — войти в комнату по коду.
func (s *Service) JoinWatchParty(ctx context.Context, code string) (*Party, error) {
	if err := s.requirePlayback(); err != nil {
		return nil, err
	}
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	code = normCode(code)
	p, err := s.loadParty(ctx, code)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, apperr.New("Комната не найдена или уже закрыта")
	}
	member := false
	for _, m := range p.Members {
		member = member || m.ID == sess.ID
	}
	if !member {
		if len(p.Members) >= partyMaxMembers {
			return nil, apperr.New("В комнате уже нет мест")
		}
		if _, err := s.db.Exec(ctx, `INSERT INTO "WatchPartyMember" (code, "userId") VALUES ($1, $2) ON CONFLICT DO NOTHING`, code, sess.ID); err != nil {
			return nil, err
		}
		if p, err = s.loadParty(ctx, code); err != nil {
			return nil, err
		}
		s.broadcast(ctx, p, sess.ID, "join")
	}
	return p, nil
}

// LeaveWatchParty — выйти. Ушёл ведущий — комната закрывается для всех.
func (s *Service) LeaveWatchParty(ctx context.Context, code string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	code = normCode(code)
	p, err := s.loadParty(ctx, code)
	if err != nil || p == nil {
		return false, err
	}
	if p.Host.ID == sess.ID {
		if _, err := s.db.Exec(ctx, `DELETE FROM "WatchParty" WHERE code = $1`, code); err != nil {
			return false, err
		}
		s.broadcast(ctx, p, sess.ID, "close")
		return true, nil
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM "WatchPartyMember" WHERE code = $1 AND "userId" = $2`, code, sess.ID); err != nil {
		return false, err
	}
	if p, err = s.loadParty(ctx, code); err == nil {
		s.broadcast(ctx, p, sess.ID, "leave")
	}
	return true, nil
}

// SyncWatchParty — участник поставил паузу, перемотал или сменил серию.
func (s *Service) SyncWatchParty(ctx context.Context, code string, episodeID int, position float64, paused bool) (*Party, error) {
	if err := s.requirePlayback(); err != nil {
		return nil, err
	}
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(position) || math.IsInf(position, 0) || position < 0 {
		return nil, apperr.New("Некорректная позиция")
	}
	code = normCode(code)
	p, err := s.loadParty(ctx, code)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, apperr.New("Комната не найдена или уже закрыта")
	}
	member := false
	for _, m := range p.Members {
		member = member || m.ID == sess.ID
	}
	if !member {
		return nil, apperr.New("Сначала войдите в комнату")
	}
	if episodeID != p.EpisodeID {
		if err := s.episodeOfRelease(ctx, p.ReleaseID, episodeID); err != nil {
			return nil, err
		}
	}
	if _, err := s.db.Exec(ctx, `UPDATE "WatchParty" SET "episodeId" = $2, position = $3, paused = $4, "updatedAt" = now() WHERE code = $1`,
		code, episodeID, position, paused); err != nil {
		return nil, err
	}
	if p, err = s.loadParty(ctx, code); err != nil {
		return nil, err
	}
	s.broadcast(ctx, p, sess.ID, "sync")
	return p, nil
}
