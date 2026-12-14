package laravelimage_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/bowerbird-si/laravel-go-image"
	"github.com/bowerbird-si/laravel-go-image/laravelimage"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

func TestCookbookThumbnailResponse(t *testing.T) {
	app, err := laravel.New(appOptions(laravelimage.New(func(cfg *laravelimage.Config) {
		cfg.Options.Strip = true
	}), nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	src, err := image.Create(320, 240)
	if err != nil {
		t.Fatal(err)
	}
	src.Fill(image.ColorRGB(80, 120, 150))
	encodedSrc, err := src.ToPNG()
	if err != nil {
		t.Fatal(err)
	}

	makeThumb := func(ctx context.Context, uploadBytes []byte) (*web.Response, error) {
		img, err := laravelimage.Read(ctx, uploadBytes)
		if err != nil {
			return nil, err
		}
		if err := img.Cover(160, 160, image.AlignCenter); err != nil {
			return nil, err
		}
		return laravelimage.Response(img, image.FormatWebP, 85)
	}

	res, err := makeThumb(app.Context(context.Background()), encodedSrc.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Status)
	}
	if got := res.Header.Get("Content-Type"); got != "image/webp" {
		t.Fatalf("Content-Type = %q, want image/webp", got)
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	decoded, err := image.Read(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Width() != 160 || decoded.Height() != 160 {
		t.Fatalf("dimensions = %dx%d, want 160x160", decoded.Width(), decoded.Height())
	}
}

func TestCookbookStrictUploadBudgets(t *testing.T) {
	opts := image.DefaultOptions()
	opts.MaxDimension = 1024
	opts.MaxPixels = 1_000_000
	opts.MaxFrames = 1
	opts.MaxInputBytes = 2 * 1024 * 1024
	opts.DecodeAnimation = false
	opts.Strip = true
	manager := image.NewManager(opts)

	if _, err := manager.Read([]byte("<svg/>")); !errors.Is(err, image.ErrSVG) {
		t.Fatalf("expected ErrSVG, got %v", err)
	}
	if _, err := manager.Read([]byte("not an image")); !errors.Is(err, image.ErrUnsupportedInput) {
		t.Fatalf("expected ErrUnsupportedInput, got %v", err)
	}
}

func TestCookbookWatermarkAndJPEGBlend(t *testing.T) {
	base, err := image.Create(320, 200)
	if err != nil {
		t.Fatal(err)
	}
	base.Fill(image.ColorRGBA(40, 80, 120, 200))

	stamp, err := image.Create(48, 24)
	if err != nil {
		t.Fatal(err)
	}
	stamp.Fill(image.ColorRGB(255, 220, 60))

	base.Place(stamp, image.AlignBottomRight, 8, 8, 75)
	base.SetBlendingColor(image.ColorRGB(245, 245, 245))

	encoded, err := base.ToJPEG(88)
	if err != nil {
		t.Fatal(err)
	}
	if encoded.MediaType() != "image/jpeg" || encoded.Size() == 0 {
		t.Fatalf("unexpected JPEG output: %s %d bytes", encoded.MediaType(), encoded.Size())
	}
}

func TestCookbookAnimatedGIF(t *testing.T) {
	f1, err := image.Create(64, 48)
	if err != nil {
		t.Fatal(err)
	}
	f1.Fill(image.ColorRGB(220, 60, 60))

	f2, err := image.Create(64, 48)
	if err != nil {
		t.Fatal(err)
	}
	f2.Fill(image.ColorRGB(60, 180, 90))

	f3, err := image.Create(64, 48)
	if err != nil {
		t.Fatal(err)
	}
	f3.Fill(image.ColorRGB(60, 110, 220))

	anim, err := image.Animate([]image.FrameInput{
		{Image: f1, Delay: 100 * time.Millisecond},
		{Image: f2, Delay: 150 * time.Millisecond},
		{Image: f3, Delay: 200 * time.Millisecond},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := anim.ScaleDown(32, image.Auto); err != nil {
		t.Fatal(err)
	}
	if err := anim.SliceAnimation(0, 2); err != nil {
		t.Fatal(err)
	}
	out, err := anim.ToGIF()
	if err != nil {
		t.Fatal(err)
	}
	roundTrip, err := image.Read(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if roundTrip.Width() != 32 || roundTrip.Height() != 24 || roundTrip.FrameCount() != 2 {
		t.Fatalf("got %dx%d (%d frames), want 32x24 (2 frames)", roundTrip.Width(), roundTrip.Height(), roundTrip.FrameCount())
	}
}

func TestCookbookFiltersQuantizeTrim(t *testing.T) {
	canvas, err := image.Create(40, 40)
	if err != nil {
		t.Fatal(err)
	}
	canvas.Fill(image.ColorWhite)
	if err := canvas.DrawRectangle(8, 8, 24, 24, image.ColorRGB(30, 100, 180), image.ColorBlack, 2); err != nil {
		t.Fatal(err)
	}

	preview := canvas.Clone()
	preview.Trim(5)
	preview.Brightness(10).Contrast(15).Sharpen(25)
	if err := preview.ReduceColors(16); err != nil {
		t.Fatal(err)
	}
	encoded, err := preview.ToPNG()
	if err != nil {
		t.Fatal(err)
	}
	if encoded.MediaType() != "image/png" || preview.Width() != 24 || preview.Height() != 24 {
		t.Fatalf("got %dx%d %s, want 24x24 image/png", preview.Width(), preview.Height(), encoded.MediaType())
	}
	if canvas.Width() != 40 || canvas.Height() != 40 {
		t.Fatalf("clone mutated original: %dx%d", canvas.Width(), canvas.Height())
	}
}

func TestCookbookDrawAndTIFF(t *testing.T) {
	img, err := image.Create(80, 60)
	if err != nil {
		t.Fatal(err)
	}
	img.Fill(image.ColorRGB(250, 250, 250))
	if err := img.DrawCircle(24, 30, 14, image.ColorRGB(70, 130, 180), image.ColorBlack, 2); err != nil {
		t.Fatal(err)
	}
	if err := img.DrawPolygon([]image.Point{{X: 48, Y: 14}, {X: 72, Y: 30}, {X: 48, Y: 46}}, image.ColorRGB(220, 90, 60), image.ColorBlack, 1); err != nil {
		t.Fatal(err)
	}
	if err := img.DrawBezier([]image.Point{{X: 8, Y: 52}, {X: 40, Y: 36}, {X: 72, Y: 52}}, image.ColorRGB(30, 30, 30), 2); err != nil {
		t.Fatal(err)
	}

	encoded, err := img.ToTIFF()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := image.Read(encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if encoded.MediaType() != "image/tiff" || decoded.Width() != 80 || decoded.Height() != 60 {
		t.Fatalf("unexpected TIFF: %s %dx%d", encoded.MediaType(), decoded.Width(), decoded.Height())
	}
}
