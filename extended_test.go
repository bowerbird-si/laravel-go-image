package image

import (
	"bytes"
	"errors"
	stdimage "image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAnimationOperations(t *testing.T) {
	a := makeImage(t, 4, 3).Fill(ColorBlack)
	b := makeImage(t, 4, 3).Fill(ColorWhite)
	input := []FrameInput{{a, 100 * time.Millisecond}, {b, 230 * time.Millisecond}, {a, 10 * time.Millisecond}}
	anim, err := Animate(input, 3)
	anim = mustImage(t, anim, err)
	a.Fill(ColorWhite)
	if !anim.IsAnimated() || anim.FrameCount() != 3 || anim.Loops() != 3 {
		t.Fatalf("unexpected animation properties: %v, loops %d", anim, anim.Loops())
	}
	if delay, ok := anim.FrameDelay(1); delay != 230*time.Millisecond || !ok {
		t.Errorf("frame delay = %v, %v", delay, ok)
	}
	if delay, ok := anim.FrameDelayMS(1); delay != 230 || !ok {
		t.Errorf("frame delay = %vms, %v", delay, ok)
	}
	if _, ok := anim.FrameDelay(-1); ok {
		t.Error("negative delay index accepted")
	}
	if got := anim.PickColors(0, 0); len(got) != 3 || got[0] != ColorBlack || got[1] != ColorWhite || got[2] != ColorBlack {
		t.Errorf("PickColors got %v", got)
	}
	if got := anim.PickColors(4, 0); got != nil {
		t.Errorf("out-of-bounds PickColors got %v", got)
	}
	anim.SetLoops(5)
	encoded, err := anim.ToGIF()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(encoded.Bytes())
	got = mustImage(t, got, err)
	if got.Loops() != 5 || got.FrameCount() != 3 {
		t.Fatalf("GIF round trip has %d loops, %d frames", got.Loops(), got.FrameCount())
	}
	copy := anim.Clone()
	if err := copy.SliceAnimation(1, math.MaxInt); err != nil || copy.FrameCount() != 2 || anim.FrameCount() != 3 {
		t.Fatalf("SliceAnimation: %v, %v", copy, err)
	}
	checkPixel(t, copy, 0, 0, ColorWhite)
	if err := copy.RemoveAnimation(1); err != nil || copy.IsAnimated() {
		t.Fatalf("RemoveAnimation: %v, %v", copy, err)
	}
	checkPixel(t, copy, 0, 0, ColorBlack)
	if err := copy.RemoveAnimation(10); !errors.Is(err, ErrInvalidGeometry) {
		t.Errorf("invalid frame: %v", err)
	}
	opts := DefaultOptions()
	opts.MaxFrames = 2
	if _, err := NewManager(opts).Animate(input, 0); !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("animation frame limit: %v", err)
	}
	for _, frames := range [][]FrameInput{nil, {{Image: nil}}, {{a, -1}}, {{Image: a}, {Image: makeImage(t, 2, 4)}}} {
		if _, err := Animate(frames, 0); !errors.Is(err, ErrInvalidGeometry) {
			t.Errorf("malformed animation: %v", err)
		}
	}
}

func TestGIFDisposal(t *testing.T) {
	palette := color.Palette{color.NRGBA{}, color.NRGBA{B: 255, A: 255}, color.NRGBA{R: 255, A: 255}}
	full := stdimage.NewPaletted(stdimage.Rect(0, 0, 4, 1), palette)
	for n := range full.Pix {
		full.Pix[n] = 1
	}
	redAt := func(x int) *stdimage.Paletted {
		img := stdimage.NewPaletted(stdimage.Rect(x, 0, x+1, 1), palette)
		img.Pix[0] = 2
		return img
	}
	var out bytes.Buffer
	err := gif.EncodeAll(&out, &gif.GIF{
		Image:    []*stdimage.Paletted{full, redAt(1), redAt(2), redAt(3)},
		Delay:    []int{1, 2, 3, 4},
		Disposal: []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground, gif.DisposalNone},
		Config:   stdimage.Config{ColorModel: palette, Width: 4, Height: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	image, err := Read(out.Bytes())
	image = mustImage(t, image, err)
	blue, red := ColorRGB(0, 0, 255), ColorRGB(255, 0, 0)
	for x, want := range [][4]Color{
		{blue, blue, blue, blue},
		{blue, red, blue, blue},
		{blue, blue, red, ColorTransparent},
		{blue, blue, blue, red},
	} {
		colors := image.PickColors(x, 0)
		if len(colors) != 4 || [4]Color(colors) != want {
			t.Errorf("frame colors at %d: %v, want %v", x, colors, want)
		}
	}
}

func TestImageMetadataOperations(t *testing.T) {
	img := makeImage(t, 3, 2)
	if img.SourceFormat() != "" || img.Resolution() != (Resolution{300, 300}) || img.Colorspace() != ColorspaceRGB {
		t.Fatalf("unexpected defaults: %v, %+v, %s", img, img.Resolution(), img.Colorspace())
	}
	img.SetOrigin(FormatPNG)
	if png, err := img.EncodeAuto(DefaultQuality); err != nil || png.Format() != FormatPNG {
		t.Fatalf("EncodeAuto: %v", err)
	}
	if err := img.SetResolution(72, 96); err != nil || img.Resolution() != (Resolution{72, 96}) {
		t.Fatalf("SetResolution: %v, %v", img.Resolution(), err)
	}
	if err := img.SetResolution(math.NaN(), 96); !errors.Is(err, ErrInvalidGeometry) {
		t.Errorf("invalid resolution: %v", err)
	}
	img.SetBlendingColor(ColorRGB(21, 43, 65))
	img.BlendTransparency()
	checkPixel(t, img, 0, 0, img.BlendingColor())
	img.BlendTransparency(ColorWhite)
	checkPixel(t, img, 0, 0, ColorRGB(21, 43, 65))

	profile := []byte{1, 2, 3}
	if err := img.SetProfile(profile); err != nil {
		t.Fatal(err)
	}
	profile[0] = 2
	clone := img.Clone()
	clone.Profile()[1] = 4
	clone.DrawPixel(0, 0, ColorBlack)
	clone.ToNRGBA().Pix[0] = 200
	if got := img.Profile(); !bytes.Equal(got, []byte{1, 2, 3}) {
		t.Errorf("ICC aliased storage: %v", got)
	}
	checkPixel(t, img, 0, 0, ColorRGB(21, 43, 65))
	checkPixel(t, clone, 0, 0, ColorBlack)
	if len(clone.RemoveProfile().Profile()) != 0 || len(img.Profile()) != 3 {
		t.Fatal("RemoveProfile altered the wrong profile")
	}
	if err := img.SetProfile(make([]byte, metadataCap+1)); !errors.Is(err, ErrLimitExceeded) || len(img.Profile()) != 3 {
		t.Errorf("oversized profile: %v", err)
	}
}

func TestFiltersAndCanvas(t *testing.T) {
	t.Run("gamma", func(t *testing.T) {
		img := makeImage(t, 2, 2).Fill(ColorRGB(64, 144, 255))
		if err := img.Gamma(2); err != nil {
			t.Fatal(err)
		}
		checkPixel(t, img, 1, 1, ColorRGB(127, 191, 255))
		if err := img.Gamma(math.Inf(1)); !errors.Is(err, ErrInvalidGeometry) {
			t.Errorf("gamma infinity: %v", err)
		}
	})
	t.Run("sharpen", func(t *testing.T) {
		img := makeImage(t, 3, 3).Fill(ColorRGB(100, 100, 100))
		img.DrawPixel(1, 1, ColorRGB(200, 200, 200)).Sharpen(100)
		checkPixel(t, img, 1, 1, ColorWhite)
		checkPixel(t, img, 1, 0, ColorBlack)
	})
	t.Run("pixelate", func(t *testing.T) {
		img := makeImage(t, 3, 3).Fill(ColorBlack).DrawPixel(1, 1, ColorWhite)
		if err := img.Pixelate(2); err != nil {
			t.Fatal(err)
		}
		checkPixel(t, img, 0, 0, ColorRGB(63, 63, 63))
		checkPixel(t, img, 2, 2, ColorBlack)
		if err := img.Pixelate(0); !errors.Is(err, ErrInvalidGeometry) {
			t.Errorf("pixel size zero: %v", err)
		}
	})
	t.Run("reduce colors", func(t *testing.T) {
		img := makeImage(t, 4, 1)
		img.DrawPixel(0, 0, ColorRGB(0, 0, 0)).DrawPixel(1, 0, ColorRGB(20, 20, 20))
		img.DrawPixel(2, 0, ColorRGB(200, 200, 200)).DrawPixel(3, 0, ColorRGB(240, 240, 240))
		if err := img.ReduceColors(2); err != nil {
			t.Fatal(err)
		}
		checkPixel(t, img, 0, 0, ColorRGB(10, 10, 10))
		checkPixel(t, img, 3, 0, ColorRGB(220, 220, 220))
		if err := img.ReduceColors(257); !errors.Is(err, ErrInvalidGeometry) {
			t.Errorf("palette size 257: %v", err)
		}
	})
	t.Run("resize canvas and trim", func(t *testing.T) {
		img := makeImage(t, 2, 2).Fill(ColorBlack)
		if err := img.ResizeCanvas(4, 4, ColorWhite, AlignCenter); err != nil {
			t.Fatal(err)
		}
		checkPixel(t, img, 0, 0, ColorWhite)
		checkPixel(t, img, 1, 1, ColorBlack)
		if err := img.ResizeCanvasRelative(2, 1, ColorWhite, AlignBottomRight); err != nil {
			t.Fatal(err)
		}
		if w, h := img.Dimensions(); w != 6 || h != 5 {
			t.Fatalf("relative canvas %dx%d", w, h)
		}
		img.Trim(0)
		if w, h := img.Dimensions(); w != 2 || h != 2 {
			t.Fatalf("trimmed canvas %dx%d", w, h)
		}
		checkPixel(t, img, 0, 0, ColorBlack)
		img.Trim(100)
		if w, h := img.Dimensions(); w != 1 || h != 1 {
			t.Fatalf("trimmed uniform canvas %dx%d", w, h)
		}
	})
}

func TestDrawPrimitives(t *testing.T) {
	for _, tc := range []struct {
		name string
		draw func(*Image) error
		hit  Point
		want Color
	}{
		{"pixel", func(i *Image) error { i.DrawPixel(2, 4, ColorBlack); return nil }, Point{2, 4}, ColorBlack},
		{"line", func(i *Image) error { return i.DrawLine(-100, 4, 100, 4, ColorBlack, 1) }, Point{7, 4}, ColorBlack},
		{"rectangle fill", func(i *Image) error { return i.DrawRectangle(1, 1, 5, 5, ColorWhite, ColorBlack, 1) }, Point{3, 3}, ColorWhite},
		{"rectangle border", func(i *Image) error { return i.DrawRectangle(1, 1, 5, 5, ColorWhite, ColorBlack, 1) }, Point{5, 3}, ColorBlack},
		{"ellipse", func(i *Image) error { return i.DrawEllipse(4, 4, 5, 3, ColorWhite, ColorBlack, 1) }, Point{4, 4}, ColorWhite},
		{"circle", func(i *Image) error { return i.DrawCircle(4, 4, 3, ColorWhite, ColorBlack, 1) }, Point{7, 4}, ColorBlack},
		{"polygon", func(i *Image) error {
			return i.DrawPolygon([]Point{{1, 1}, {6, 1}, {6, 6}, {1, 6}}, ColorWhite, ColorBlack, 1)
		}, Point{3, 3}, ColorWhite},
		{"quadratic", func(i *Image) error { return i.DrawBezier([]Point{{1, 1}, {4, 5}, {7, 1}}, ColorBlack, 1) }, Point{4, 3}, ColorBlack},
		{"cubic", func(i *Image) error { return i.DrawBezier([]Point{{1, 1}, {2, 5}, {6, 5}, {7, 1}}, ColorBlack, 1) }, Point{4, 4}, ColorBlack},
		{"alpha", func(i *Image) error { return i.DrawLine(3, 1, 3, 6, ColorRGBA(90, 90, 90, 128), 1) }, Point{3, 3}, ColorRGBA(90, 90, 90, 128)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := makeImage(t, 9, 9)
			img, err := Animate([]FrameInput{{Image: frame}, {Image: frame}}, 0)
			img = mustImage(t, img, err)
			if err := tc.draw(img); err != nil {
				t.Fatal(err)
			}
			colors := img.PickColors(tc.hit.X, tc.hit.Y)
			if len(colors) != 2 || colors[0] != tc.want || colors[1] != tc.want {
				t.Errorf("got %v, want %v on each frame", colors, tc.want)
			}
			checkPixel(t, img, 8, 8, ColorTransparent)
		})
	}
}

func TestEncodingAliases(t *testing.T) {
	img := makeImage(t, 3, 2).Fill(ColorRGBA(120, 80, 190, 130))
	for _, tc := range []struct {
		name   string
		fn     func() (*EncodedImage, error)
		format Format
	}{
		{"TIFF", img.ToTIFF, FormatTIFF},
		{"TIF", img.ToTIF, FormatTIFF},
		{"Bitmap", img.ToBitmap, FormatBMP},
		{"JPG", func() (*EncodedImage, error) { return img.ToJPG(90) }, FormatJPEG},
		{"media type", func() (*EncodedImage, error) { return img.EncodeByMediaType("image/x-ms-bmp", 0) }, FormatBMP},
		{"extension", func() (*EncodedImage, error) { return img.EncodeByExtension(".TIF", 0) }, FormatTIFF},
		{"path", func() (*EncodedImage, error) { return img.EncodeByPath("thumb.webp", 100) }, FormatWebP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := tc.fn()
			if err != nil {
				t.Fatal(err)
			}
			data := encoded.Bytes()
			d, err := Read(data)
			d = mustImage(t, d, err)
			if encoded.Format() != tc.format || d.SourceFormat() != tc.format || encoded.Mimetype() != tc.format.MediaType() ||
				encoded.Size() != len(data) || encoded.String() != string(data) {
				t.Fatalf("unexpected output %v", d)
			}
			switch tc.format {
			case FormatTIFF, FormatWebP:
				checkPixel(t, d, 0, 0, ColorRGBA(120, 80, 190, 130))
			case FormatBMP:
				checkPixel(t, d, 0, 0, ColorRGB(120, 80, 190))
			}
		})
	}
	for _, encode := range []func(...int) (*EncodedImage, error){img.ToAVIF, img.ToHEIC, img.ToJP2, img.ToJPEG2000} {
		if _, err := encode(); !errors.Is(err, ErrUnsupported) {
			t.Errorf("unsupported encoding: %v", err)
		}
	}
}

func TestEncodedSave(t *testing.T) {
	img := makeImage(t, 3, 2).Fill(ColorBlack)
	encoded, err := img.ToPNG()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "image.png")
	if err := encoded.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, encoded.Bytes()) {
		t.Fatal("saved file differs from the encoded bytes")
	}
}

func TestSingleFrameGIFRoundTrip(t *testing.T) {
	black := makeImage(t, 2, 2).Fill(ColorBlack)
	white := makeImage(t, 2, 2).Fill(ColorWhite)
	anim, err := Animate([]FrameInput{{black, 0}, {white, 237 * time.Millisecond}}, 3)
	anim = mustImage(t, anim, err)
	if err := anim.SliceAnimation(1, 1); err != nil {
		t.Fatal(err)
	}
	encoded, err := anim.ToGIF()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Read(encoded.Bytes())
	decoded = mustImage(t, decoded, err)
	delay, ok := decoded.FrameDelay(0)
	if decoded.FrameCount() != 1 || decoded.Loops() != -1 || !ok || delay != 230*time.Millisecond {
		t.Fatalf("round trip: %d frames, %d loops, delay %v (%v)", decoded.FrameCount(), decoded.Loops(), delay, ok)
	}
	checkPixel(t, decoded, 0, 0, ColorWhite)
}

func TestDrawingLimitsAreAtomic(t *testing.T) {
	polygon := make([]Point, maxDrawPoints+1)
	box := []Point{{0, 0}, {3, 0}, {3, 3}, {0, 3}}
	for _, tc := range []struct {
		name             string
		maxPixels        uint64
		drawAt, drawOver func(*Image) error
	}{
		{
			"polygon point count", DefaultOptions().MaxPixels,
			func(i *Image) error { return i.DrawPolygon(polygon[:maxDrawPoints], ColorBlack, ColorTransparent, 0) },
			func(i *Image) error { return i.DrawPolygon(polygon, ColorBlack, ColorTransparent, 0) },
		},
		{
			// Four 16-pixel stroke boxes plus 16-pixel applyStroke pass consume 80 work.
			"polygon outline work", 40,
			func(i *Image) error { return i.DrawPolygon(box, ColorTransparent, ColorBlack, 20) },
			func(i *Image) error {
				return i.DrawPolygon(append([]Point{{0, 0}}, box...), ColorTransparent, ColorBlack, 20)
			},
		},
		{
			// 16-pixel applyStroke pass plus four 16-pixel segments consume 80 work.
			// With maxPixels=40 (budget=80 across 2 frames), 4 segments fit and 5 exceed.
			"Bezier wide stroke work", 40,
			func(i *Image) error { return i.DrawBezier([]Point{{0, 0}, {2, 0}, {4, 0}}, ColorBlack, 20) },
			func(i *Image) error { return i.DrawBezier([]Point{{0, 0}, {2, 0}, {5, 0}}, ColorBlack, 20) },
		},
		{
			// Three 16-pixel segments consume 48 work (fitting budget 64 on their own),
			// while adding the 16-pixel applyStroke mask pass hits 64 (at limit) and 4 segments (80) fail.
			"Bezier mask application pushes over budget", 32,
			func(i *Image) error { return i.DrawBezier([]Point{{0, 0}, {1, 0}, {3, 0}}, ColorBlack, 20) },
			func(i *Image) error { return i.DrawBezier([]Point{{0, 0}, {2, 0}, {4, 0}}, ColorBlack, 20) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultOptions()
			opts.MaxPixels = tc.maxPixels
			base := makeImage(t, 4, 4).Fill(ColorWhite)
			other := makeImage(t, 4, 4).Fill(ColorRGB(100, 120, 140))
			img, err := NewManager(opts).Animate([]FrameInput{{Image: base}, {Image: other}}, 0)
			img = mustImage(t, img, err)
			if err := tc.drawAt(img.Clone()); err != nil {
				t.Fatalf("at limit: %v", err)
			}
			before := img.Clone()
			if err := tc.drawOver(img); !errors.Is(err, ErrLimitExceeded) {
				t.Fatalf("over limit: %v", err)
			}
			for n, frame := range img.frames {
				if !bytes.Equal(frame.buf.Pix, before.frames[n].buf.Pix) {
					t.Fatalf("frame %d mutated", n)
				}
			}
		})
	}
}
