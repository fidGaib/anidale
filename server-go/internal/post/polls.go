package post

import (
	"context"
	"time"

	"anidale/internal/platform/apperr"
	"anidale/internal/poll"
)

// attachPolls раскладывает опросы по записям и по исходным записям репостов.
func (s *Service) attachPolls(ctx context.Context, ids []int, viewer int, byID map[int]*Post) error {
	if s.polls == nil {
		return nil
	}
	all := append([]int{}, ids...)
	for _, p := range byID {
		if p.RepostOf != nil {
			all = append(all, p.RepostOf.ID)
		}
	}
	polls, err := s.polls.ForPosts(ctx, all, viewer)
	if err != nil {
		return err
	}
	for id, p := range byID {
		p.Poll = polls[id]
		if p.RepostOf != nil {
			p.RepostOf.Poll = polls[p.RepostOf.ID]
		}
	}
	return nil
}

// pollInput — проверенный опрос новой записи; nil, если опроса нет.
func (s *Service) pollInput(in *poll.Input) (*poll.Input, error) {
	if in == nil {
		return nil, nil
	}
	if s.polls == nil {
		return nil, apperr.New("Опросы недоступны")
	}
	clean, err := poll.Normalize(*in, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return &clean, nil
}

// hasPoll — есть ли у записи опрос (запись с опросом может быть без текста).
func (s *Service) hasPoll(ctx context.Context, id int) bool {
	if s.polls == nil {
		return false
	}
	polls, err := s.polls.ForPosts(ctx, []int{id}, 0)
	return err == nil && polls[id] != nil
}

// forAll — запись для рассылки всем: без выбора того, чьими глазами она собрана.
func forAll(p Post) Post {
	if p.Poll != nil {
		public := *p.Poll
		public.MyVotes = []int{}
		p.Poll = &public
	}
	if p.RepostOf != nil && p.RepostOf.Poll != nil {
		src := *p.RepostOf
		public := *src.Poll
		public.MyVotes = []int{}
		src.Poll = &public
		p.RepostOf = &src
	}
	return p
}
