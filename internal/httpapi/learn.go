package httpapi

import (
	"net/http"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/learn"
)

func quizCard(c learn.Card) oapi.QuizCard {
	out := oapi.QuizCard{
		Id: c.ID, Topic: oapi.QuizCardTopic(c.Topic), Area: c.Area, Steps: oapi.QuizCardSteps(c.Steps),
		Count: c.Count, Known: c.Known, Levels: c.Levels, Level: c.Level, Bests: make([]oapi.QuizBest, len(c.Bests)),
	}
	// KADASTR: decision 0023. Salar has its own name within Qibray.
	out.Name = textPtr(c.Name)
	for i, b := range c.Bests {
		out.Bests[i] = oapi.QuizBest{Size: b.Size, Rights: b.Rights, Ms: b.Ms}
	}
	return out
}

func (s *Server) ListQuizzes(w http.ResponseWriter, r *http.Request) {
	u := s.player(w, r)
	if u == nil {
		return
	}
	cards, err := s.learn.List(r.Context(), u.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := oapi.QuizList{Quizzes: make([]oapi.QuizCard, len(cards))}
	for i, c := range cards {
		out.Quizzes[i] = quizCard(c)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) GetQuiz(w http.ResponseWriter, r *http.Request, id oapi.QuizId) {
	u := s.player(w, r)
	if u == nil {
		return
	}
	q, err := s.learn.Get(r.Context(), u.ID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := oapi.Quiz{Card: quizCard(q.Card), Items: make([]oapi.QuizItem, len(q.Items))}
	for i, item := range q.Items {
		out.Items[i] = oapi.QuizItem{Id: item.ID, Part: strPtr(item.Part), Name: text(item.Name), Known: item.Known}
		out.Items[i].Hint = textPtr(item.Hint) // KADASTR: decision 0031.
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) SaveQuizAnswers(w http.ResponseWriter, r *http.Request, id oapi.QuizId) {
	u := s.player(w, r)
	if u == nil {
		return
	}
	// False and zero are valid values for required fields.
	var in struct {
		Answers []struct {
			Item  string `json:"item"`
			Right *bool  `json:"right"`
		} `json:"answers"`
		Test *struct {
			Size   *int `json:"size"`
			Rights *int `json:"rights"`
			Ms     int  `json:"ms"`
		} `json:"test"`
	}
	if !decode(r, &in) || in.Answers == nil {
		fail(w, r, learn.ErrBadInput)
		return
	}
	answers := make([]learn.Answer, len(in.Answers))
	for i, a := range in.Answers {
		if a.Right == nil {
			fail(w, r, learn.ErrBadInput)
			return
		}
		answers[i] = learn.Answer{Item: a.Item, Right: *a.Right}
	}
	var test *learn.Test
	if t := in.Test; t != nil {
		if t.Size == nil || t.Rights == nil {
			fail(w, r, learn.ErrBadInput)
			return
		}
		test = &learn.Test{Size: *t.Size, Rights: *t.Rights, Ms: t.Ms}
	}
	card, err := s.learn.Save(r.Context(), u.ID, id, answers, test)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, quizCard(card))
}
