package players

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

var (
	photoDecodeSlots = make(chan struct{}, 2)

	ErrBadPhoto     = errors.New("bad_photo")
	ErrGuestPhoto   = errors.New("guest_photo")
	ErrPhotoBlocked = errors.New("photo_blocked")
)

// PreparePhoto decodes only bounded images and returns a fresh JPEG with no source metadata.
func PreparePhoto(ctx context.Context, data []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") ||
		min(cfg.Width, cfg.Height) < 64 || max(cfg.Width, cfg.Height) > 4096 || cfg.Width*cfg.Height > 16_000_000 {
		return nil, ErrBadPhoto
	}
	select {
	case photoDecodeSlots <- struct{}{}:
		defer func() { <-photoDecodeSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBadPhoto
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	start := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, 256, 256))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, image.Rectangle{Min: start, Max: start.Add(image.Pt(side, side))}, draw.Src, nil)
	var out bytes.Buffer
	err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85})
	return out.Bytes(), err
}

func MayChangePhoto(u store.User, upload bool) error {
	if u.Guest {
		return ErrGuestPhoto
	}
	if upload && u.PhotoBlockedAt != nil {
		return ErrPhotoBlocked
	}
	return nil
}

// SetPhoto replaces a player's JPEG, or removes it when data is nil. It reports whether the photo changed.
func (s *Service) SetPhoto(ctx context.Context, id uuid.UUID, data []byte) (store.User, bool, error) {
	var u store.User
	var changed bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		current, err := q.LockPhotoUser(ctx, id)
		if err != nil {
			return err
		}
		if err := MayChangePhoto(current, data != nil); err != nil {
			return err
		}
		change := store.SetPhotoIDParams{ID: id}
		if data == nil {
			if current.PhotoID == nil {
				u = current
				return nil
			}
			err = q.DeletePhoto(ctx, id)
		} else {
			photoID := uuid.New()
			change.PhotoID = &photoID
			err = q.StorePhoto(ctx, store.StorePhotoParams{UserID: id, Data: data})
		}
		if err != nil {
			return err
		}
		u, err = q.SetPhotoID(ctx, change)
		changed = err == nil
		return err
	})
	return u, changed && err == nil, err
}

// TakeDownPhoto removes the image and closes its reports under the same lock uploads use.
func (s *Service) TakeDownPhoto(ctx context.Context, id uuid.UUID) (int64, error) {
	var closed int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		n, err := q.BlockPhoto(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		if err := q.DeletePhoto(ctx, id); err != nil {
			return err
		}
		closed, err = q.ResolvePhotoReports(ctx, id)
		return err
	})
	return closed, err
}
