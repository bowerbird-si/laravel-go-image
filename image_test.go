package image

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image/color"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionMatchesRelease(t *testing.T) {
	data, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "## [") || !strings.Contains(line, "] - ") {
			continue
		}
		if !strings.HasPrefix(line, "## ["+Version+"] - ") {
			t.Fatalf("Version = %q, latest release is %s", Version, line)
		}
		return
	}
	t.Fatal("no dated release in CHANGELOG.md")
}

func TestColor(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  Color
		hex   string
	}{
		{"#abc", Color{170, 187, 204, 255}, "aabbcc"},
		{"aBcD", Color{170, 187, 204, 221}, "aabbccdd"},
		{"123456", Color{18, 52, 86, 255}, "123456"},
		{"#12345678", Color{18, 52, 86, 120}, "12345678"},
		{"TrAnSpArEnT", Color{}, "00000000"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := ParseColor(tc.input)
			if err != nil || got != tc.want || got.Hex() != tc.hex || got.String() != tc.hex {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
			r, g, b, a := got.RGBA()
			wr, wg, wb, wa := color.NRGBA(tc.want).RGBA()
			if r != wr || g != wg || b != wb || a != wa {
				t.Fatal("RGBA interop differs from color.NRGBA")
			}
		})
	}
	for _, s := range []string{"", "#", "#xxa", "##aaa", " 123"} {
		if _, err := ParseColor(s); !errors.Is(err, ErrInvalidColor) {
			t.Errorf("ParseColor(%q) got %v", s, err)
		}
	}
	src := Color{200, 80, 40, 128}
	if c := blendPixel(ColorRGB(40, 160, 240), src); c != (Color{120, 120, 140, 255}) {
		t.Errorf("opaque destination blend = %v", c)
	}
	if c := blendPixel(Color{5, 6, 7, 0}, Color{8, 9, 10, 0}); c != ColorTransparent {
		t.Error("compositing two transparent pixels did not return transparent black")
	}
}

func mustImage(t testing.TB, img *Image, err error) *Image {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func makeImage(t testing.TB, w, h int) *Image {
	t.Helper()
	img, err := Create(w, h)
	return mustImage(t, img, err)
}

func checkPixel(t testing.TB, img *Image, x, y int, want Color) {
	t.Helper()
	if got, ok := img.PickColor(x, y); !ok || got != want {
		t.Errorf("(%d,%d) = %v, %v, want %v", x, y, got, ok, want)
	}
}

func TestAllocationLimits(t *testing.T) {
	for _, tc := range []struct {
		name      string
		width     int
		height    int
		configure func(*Options)
	}{
		{"dimension", 5, 1, func(o *Options) { o.MaxDimension = 4 }},
		{"pixels", 3, 3, func(o *Options) { o.MaxPixels = 8 }},
		{"no frames", 1, 1, func(o *Options) { o.MaxFrames = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultOptions()
			tc.configure(&opts)
			if _, err := NewManager(opts).Create(tc.width, tc.height); !errors.Is(err, ErrLimitExceeded) {
				t.Errorf("got %v, want ErrLimitExceeded", err)
			}
		})
	}
	opts := DefaultOptions()
	opts.MaxInputBytes = 8
	manager := NewManager(opts)
	stream := &countingStream{}
	if _, err := manager.ReadStream(stream); !errors.Is(err, ErrLimitExceeded) || stream.n != 9 {
		t.Fatalf("read %d bytes, got %v", stream.n, err)
	}
	for _, read := range []func() (*Image, error){
		func() (*Image, error) { return manager.Read(make([]byte, 9)) },
		func() (*Image, error) { return manager.ReadBase64(strings.Repeat("A", 16)) },
		func() (*Image, error) { return manager.ReadBase64(strings.Repeat("A", 12)) },
		func() (*Image, error) { return manager.ReadDataURI("data:image/png;base64," + strings.Repeat("A", 16)) },
	} {
		if _, err := read(); !errors.Is(err, ErrLimitExceeded) {
			t.Errorf("got %v, want ErrLimitExceeded", err)
		}
	}
}

type countingStream struct{ n int }

func (r *countingStream) Read(p []byte) (int, error) {
	clear(p)
	r.n += len(p)
	return len(p), nil
}

func TestResampleBudgetsAreAtomic(t *testing.T) {
	opts := DefaultOptions()
	opts.MaxPixels = 2048
	manager := NewManager(opts)
	base, err := manager.Create(2, 32)
	base = mustImage(t, base, err).Fill(ColorWhite)
	anim, err := manager.Animate([]FrameInput{{Image: base}, {Image: base}, {Image: base}}, 0)
	anim = mustImage(t, anim, err)
	tall := makeImage(t, 2, 4096).Fill(ColorRGB(40, 60, 80))
	for _, tc := range []struct {
		name string
		img  *Image
		w, h int
		err  error
	}{
		{"intermediate", tall, 4096, 2, ErrLimitExceeded},
		{"work", anim, 48, 1, ErrLimitExceeded},
		{"geometry", anim, 0, Auto, ErrInvalidGeometry},
		{"negative dimension", anim, -2, Auto, ErrInvalidGeometry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.img.Clone()
			if err := tc.img.Resize(tc.w, tc.h); !errors.Is(err, tc.err) {
				t.Fatalf("got %v, want %v", err, tc.err)
			}
			for n, f := range tc.img.frames {
				want := before.frames[n].buf
				if f.buf.Rect != want.Rect || !bytes.Equal(f.buf.Pix, want.Pix) {
					t.Fatalf("frame %d mutated", n)
				}
			}
		})
	}
}

func TestResamplePremultiplied(t *testing.T) {
	img := makeImage(t, 4096, 2)
	if err := img.DrawLine(0, 1, 4095, 1, ColorRGB(0, 0, 200), 1); err != nil {
		t.Fatal(err)
	}
	for x := range 4096 {
		if x%2 == 0 {
			img.DrawPixel(x, 0, ColorRGB(200, 0, 0))
		} else {
			img.frames[0].buf.SetNRGBA(x, 0, color.NRGBA{G: 255})
		}
	}
	if err := img.Resize(2, 4095); err != nil {
		t.Fatal(err)
	}
	checkPixel(t, img, 0, 0, Color{200, 0, 0, 128})
	checkPixel(t, img, 1, 2047, Color{67, 0, 133, 191})
	checkPixel(t, img, 1, 4094, ColorRGB(0, 0, 200))
}

func TestPathRead(t *testing.T) {
	img := makeImage(t, 3, 2).Fill(ColorWhite)
	dir := t.TempDir()
	path := filepath.Join(dir, "test.png")
	if err := img.Save(path, 0); err != nil {
		t.Fatal(err)
	}
	m := DefaultManager()
	for _, read := range []func(string) (*Image, error){ReadPath, m.ReadFileNoFollow} {
		got, err := read(path)
		checkPixel(t, mustImage(t, got, err), 2, 1, ColorWhite)
	}
	if _, err := m.ReadFileNoFollow(dir); !errors.Is(err, ErrUnsupportedInput) {
		t.Errorf("directory: %v", err)
	}
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(path, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	got, err := m.ReadPath(link)
	checkPixel(t, mustImage(t, got, err), 0, 0, ColorWhite)
	if _, err := m.ReadFileNoFollow(link); err == nil {
		t.Fatal("ReadFileNoFollow followed a symlink")
	}
}

func TestEXIFOrientationAndStrip(t *testing.T) {
	data := fixtureSource(t, "gradient", "exif")
	opts := DefaultOptions()
	opts.AutoOrientation = false
	raw, err := NewManager(opts).Read(data)
	raw = mustImage(t, raw, err)
	if raw.Width() != 24 || raw.Height() != 16 || raw.orientation != OrientationRotate90 {
		t.Fatalf("raw EXIF image %v has orientation %d", raw, raw.orientation)
	}
	raw.Orient()
	auto, err := Read(data)
	auto = mustImage(t, auto, err)
	if raw.Width() != 16 || raw.Height() != 24 || !bytes.Equal(raw.ToNRGBA().Pix, auto.ToNRGBA().Pix) {
		t.Fatal("manual orientation differs from auto orientation")
	}
	if !bytes.Equal(raw.Orient().ToNRGBA().Pix, auto.ToNRGBA().Pix) {
		t.Fatal("Orient applied metadata twice")
	}
	for _, format := range []Format{FormatJPEG, FormatPNG, FormatWebP, FormatTIFF} {
		t.Run(string(format), func(t *testing.T) {
			encoded, err := raw.Encode(format, 100)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded.Bytes(), []byte("Exif\x00\x00")) || bytes.Contains(encoded.Bytes(), []byte("eXIf")) ||
				bytes.Contains(encoded.Bytes(), []byte("EXIF")) || bytes.Contains(encoded.Bytes(), []byte("XMP ")) {
				t.Fatal("encoder retained EXIF or XMP")
			}
			reopened, err := Read(encoded.Bytes())
			reopened = mustImage(t, reopened, err)
			if reopened.Width() != 16 || reopened.Height() != 24 {
				t.Fatal("re-encoded image was rotated again")
			}
		})
	}
}

func TestICCPreservation(t *testing.T) {
	// Cross the JPEG fragment border without making the PNG's ICC compression large.
	profile := bytes.Repeat([]byte("test ICC payload"), 5000)
	for _, format := range []Format{FormatJPEG, FormatPNG, FormatWebP} {
		t.Run(string(format), func(t *testing.T) {
			img := makeImage(t, 4, 3).Fill(Color{30, 60, 90, 150})
			if err := img.SetProfile(profile); err != nil {
				t.Fatal(err)
			}
			encoded, err := img.Encode(format, 100)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := Read(encoded.Bytes())
			raw = mustImage(t, raw, err)
			if !bytes.Equal(raw.Profile(), profile) {
				t.Fatal("profile did not survive round-trip")
			}
			opts := DefaultOptions()
			opts.Strip = true
			stripped, err := NewManager(opts).Read(encoded.Bytes())
			stripped = mustImage(t, stripped, err)
			if len(stripped.Profile()) != 0 {
				t.Fatal("strip read retained ICC")
			}
			if err := stripped.SetProfile(profile); err != nil {
				t.Fatal(err)
			}
			withoutICC, err := stripped.Encode(format, 100)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Read(withoutICC.Bytes())
			if len(mustImage(t, got, err).Profile()) != 0 {
				t.Fatal("strip encode retained ICC")
			}
		})
	}
}

func TestOpaqueDestinationAlpha(t *testing.T) {
	dst, src := ColorRGB(40, 160, 240), ColorRGBA(200, 80, 40, 128)
	stamp := makeImage(t, 1, 1).Fill(src)
	for _, tc := range []struct {
		name  string
		apply func(*Image) error
	}{
		{"fill", func(i *Image) error { i.Fill(src); return nil }},
		{"place", func(i *Image) error { i.Place(stamp, AlignCenter, 0, 0, 100); return nil }},
		{"blend transparency", func(i *Image) error { i.BlendTransparency(dst); return nil }},
		{"draw pixel", func(i *Image) error { i.DrawPixel(0, 0, src); return nil }},
		{"draw rectangle", func(i *Image) error { return i.DrawRectangle(0, 0, 1, 1, src, ColorTransparent, 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := makeImage(t, 1, 1)
			if tc.name == "blend transparency" {
				img.Fill(src)
			} else {
				img.Fill(dst)
			}
			if err := tc.apply(img); err != nil {
				t.Fatal(err)
			}
			checkPixel(t, img, 0, 0, ColorRGBA(120, 120, 140, 255))
		})
	}
}

func TestICCSizeBoundary(t *testing.T) {
	profile := make([]byte, metadataCap)
	img := makeImage(t, 2, 2).Fill(ColorBlack)
	if err := img.SetProfile(profile); err != nil {
		t.Fatal(err)
	}
	for _, format := range []Format{FormatJPEG, FormatPNG, FormatWebP} {
		t.Run(string(format), func(t *testing.T) {
			encoded, err := img.Encode(format, 100)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := Read(encoded.Bytes())
			if !bytes.Equal(mustImage(t, decoded, err).Profile(), profile) {
				t.Fatal("profile changed in round trip")
			}
		})
	}
	// Incompressible raw data needs room for zlib and iCCP framing beyond 4 MiB.
	rng := rand.NewChaCha8([32]byte{1})
	_, _ = rng.Read(profile)
	if err := img.SetProfile(profile); err != nil {
		t.Fatal(err)
	}
	encoded, err := img.ToPNG()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Read(encoded.Bytes())
	if !bytes.Equal(mustImage(t, decoded, err).Profile(), profile) {
		t.Fatal("incompressible profile changed in round trip")
	}
	if err := img.SetProfile(make([]byte, metadataCap+1)); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("oversized profile: %v", err)
	}
}

func TestDataURIHeaderLimit(t *testing.T) {
	data, err := os.ReadFile("testdata/conformance/fixtures/flat-png.bin")
	if err != nil {
		t.Fatal(err)
	}
	at := func(offset int) string {
		const prefix, suffix = "data:image/png;name=", ";base64"
		return prefix + strings.Repeat("x", offset-len(prefix)-len(suffix)) + suffix + "," + base64.StdEncoding.EncodeToString(data)
	}
	for _, tc := range []struct {
		uri  string
		want error
	}{
		{at(127), nil},
		{at(128), ErrLimitExceeded},
		{"DATA:IMAGE/png;" + strings.Repeat("x", 1<<20), ErrLimitExceeded},
		{"data:text/plain;" + strings.Repeat("x", 1<<20), ErrUnsupportedInput},
		{"data:image/png;" + strings.Repeat("x", 12), ErrUnsupportedInput},
		{"data:image/png;" + strings.Repeat("x", maxDataURIHeader) + ";base64,AAAA", ErrLimitExceeded},
	} {
		if _, err := ReadDataURI(tc.uri); !errors.Is(err, tc.want) {
			t.Errorf("ReadDataURI with %d bytes got %v, want %v", len(tc.uri), err, tc.want)
		}
	}
}
