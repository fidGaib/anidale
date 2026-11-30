package graph

import (
	"anidale/graph/model"
	"anidale/internal/poll"
)

// pollInput — опрос новой записи из схемы; nil — без опроса.
func pollInput(in *model.PollInput) *poll.Input {
	if in == nil {
		return nil
	}
	return &poll.Input{Question: in.Question, Options: in.Options, Anonymous: boolOr(in.Anonymous),
		Multiple: boolOr(in.Multiple), EndsAt: in.EndsAt}
}
