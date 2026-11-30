package notify

import (
	"context"
	"slices"

	"anidale/internal/notify/notifydb"
	"anidale/internal/platform/apperr"
)

// Kinds — все виды уведомлений, которые можно выключить в настройках, в порядке показа.
// Новый вид уведомлений — одна строка здесь (и подпись в client/src/widgets/settings/notifications.tsx).
// Вид не из списка всё равно доставляется, просто его нельзя выключить.
var Kinds = []string{
	"like",              // лайк записи
	"comment",           // комментарий к записи
	"reply",             // ответ на ваш комментарий
	"mention",           // вас упомянули в записи или комментарии
	"repost",            // репост записи
	"track",             // кто-то добавил себе ваш трек
	"episode",           // новая серия аниме из «Смотрю» / «Запланировано»
	"community_request", // заявка на вступление в ваше сообщество
	"community_suggest", // предложенная запись в ваше сообщество
	"community_accept",  // заявку приняли или предложенную запись опубликовали
	"community_invite",  // приглашение в сообщество
}

// Setting — включён ли вид уведомлений (тип NotificationSetting).
type Setting struct {
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

// Settings — настройки текущего пользователя по всем видам из Kinds.
func (s *Service) Settings(ctx context.Context) ([]Setting, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	muted, err := s.q.MutedKinds(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Setting, len(Kinds))
	for i, kind := range Kinds {
		out[i] = Setting{Type: kind, Enabled: !slices.Contains(muted, kind)}
	}
	return out, nil
}

// SetSetting включает или выключает вид уведомлений текущему пользователю.
// Уже созданные уведомления остаются: настройка касается только новых.
func (s *Service) SetSetting(ctx context.Context, kind string, enabled bool) (Setting, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return Setting{}, err
	}
	if !slices.Contains(Kinds, kind) {
		return Setting{}, apperr.New("Неизвестный вид уведомлений")
	}
	if enabled {
		err = s.q.Unmute(ctx, notifydb.UnmuteParams{UserId: sess.ID, Type: kind})
	} else {
		err = s.q.Mute(ctx, notifydb.MuteParams{UserId: sess.ID, Type: kind})
	}
	if err != nil {
		return Setting{}, err
	}
	return Setting{Type: kind, Enabled: enabled}, nil
}
