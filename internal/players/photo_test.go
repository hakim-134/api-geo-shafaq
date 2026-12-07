package players

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func TestPhotoJPEG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(200, 0, 1000, 800), image.NewUniform(color.RGBA{G: 255, A: 255}), image.Point{}, draw.Src)
	var input bytes.Buffer
	if err := jpeg.Encode(&input, src, nil); err != nil {
		t.Fatal(err)
	}
	// Insert an APP1 EXIF segment with a little-endian TIFF orientation tag.
	exif := []byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00")
	withExif := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	withExif = append(withExif, input.Bytes()[2:]...)
	data, err := PreparePhoto(t.Context(), withExif)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("Exif\x00\x00")) {
		t.Fatal("EXIF survived re-encoding")
	}
	got, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || got.Bounds() != image.Rect(0, 0, 256, 256) {
		t.Fatalf("expected a 256 × 256 JPEG: %v", err)
	}
	for _, x := range []int{0, 128, 255} {
		r, g, _, _ := got.At(x, 128).RGBA()
		if r > 0x2500 || g < 0xdc00 {
			t.Fatalf("pixel %d contains the red margins of the source", x)
		}
	}
}

func TestPhotoInputFormatsAndBounds(t *testing.T) {
	pngData := func(width, height int) []byte {
		t.Helper()
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	// A lossless 64 × 64 solid green WebP.
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4TBUAAAAvP8APAAdQwIj+B4CE8P+9FtH/1A8A")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"png", pngData(64, 80), nil},
		{"webp", webp, nil},
		{"garbage", []byte("hello"), ErrBadPhoto},
		{"small", pngData(40, 80), ErrBadPhoto},
		{"max side", pngData(64, 4096), nil},
		{"too tall", pngData(64, 4097), ErrBadPhoto},
		{"too wide", pngData(4097, 64), ErrBadPhoto},
		{"too many pixels", pngData(4000, 4001), ErrBadPhoto},
		{"truncated", pngData(64, 80)[:40], ErrBadPhoto},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := PreparePhoto(t.Context(), tc.data)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil {
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
				if err != nil || cfg.Width != 256 || cfg.Height != 256 {
					t.Fatalf("output %+v, %v", cfg, err)
				}
			}
		})
	}
}

func TestPhotoDecodeSlots(t *testing.T) {
	if cap(photoDecodeSlots) != 2 {
		t.Fatalf("decode slots: got %d, want 2", cap(photoDecodeSlots))
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	photoDecodeSlots <- struct{}{}
	defer func() { <-photoDecodeSlots }()
	t.Run("third decode waits for its deadline", func(t *testing.T) {
		photoDecodeSlots <- struct{}{}
		defer func() { <-photoDecodeSlots }()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		defer cancel()
		if _, err := PreparePhoto(ctx, b.Bytes()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiting for a slot: %v", err)
		}
	})
	if _, err := PreparePhoto(t.Context(), b.Bytes()); err != nil {
		t.Fatalf("decoding with a slot available: %v", err)
	}
}
