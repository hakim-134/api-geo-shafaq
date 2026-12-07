package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

const photoLimit = 1 << 20

func photoPath(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	path := "/v1/photos/" + id.String() + ".jpg"
	return &path
}

func (s *Server) PutMyPhoto(w http.ResponseWriter, r *http.Request) {
	u := s.player(w, r)
	if u == nil {
		return
	}
	if err := players.MayChangePhoto(*u, true); err != nil {
		fail(w, r, err)
		return
	}
	if !s.allow(w, r, "photo:"+u.ID.String(), 20, time.Hour) {
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_big")
		} else {
			writeError(w, http.StatusBadRequest, "bad_photo")
		}
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (media != "image/jpeg" && media != "image/png" && media != "image/webp") {
		fail(w, r, players.ErrBadPhoto)
		return
	}
	jpg, err := players.PreparePhoto(r.Context(), data)
	if err != nil {
		fail(w, r, err)
		return
	}
	s.changePhoto(w, r, u, jpg)
}

func (s *Server) DeleteMyPhoto(w http.ResponseWriter, r *http.Request) {
	u := s.player(w, r)
	if u == nil {
		return
	}
	if !u.Guest && u.PhotoID == nil {
		s.writeMe(w, r, u)
		return
	}
	s.changePhoto(w, r, u, nil)
}

func (s *Server) changePhoto(w http.ResponseWriter, r *http.Request, u *store.User, jpg []byte) {
	updated, changed, err := s.players.SetPhoto(r.Context(), u.ID, jpg)
	if err != nil {
		fail(w, r, err)
		return
	}
	if changed {
		s.profileChanged(w, r, updated)
	} else {
		s.writeMe(w, r, &updated)
	}
}

func (s *Server) GetPhoto(w http.ResponseWriter, r *http.Request, photoId string) {
	raw, ok := strings.CutSuffix(photoId, ".jpg")
	id, err := uuid.Parse(raw)
	if !ok || err != nil || raw != id.String() {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	data, err := s.q.GetPhoto(r.Context(), &id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(data)
}
