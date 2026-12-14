package image

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type imageCase struct {
	ID, Op, Input, Pattern, Format string
	Args                           []json.RawMessage
	Tolerance, Quality             int
	AutoOrientation                *bool   `json:"auto_orientation"`
	DecodeAnimation                *bool   `json:"decode_animation"`
	RustDimensions                 *[2]int `json:"rust_dimensions"`
}

type imageFacts struct {
	Width, Height   int
	Aspect          float64
	MIME            string
	Samples         [][4]uint8
	InputMIME       string `json:"input_mime"`
	Frames          int    `json:"frame_count"`
	Animated        bool
	Delays          []float64 `json:"encoded_delays_ms"`
	URIPrefix       string    `json:"data_uri_prefix"`
	ByteSize        int       `json:"byte_size"`
	AutoOrientation bool      `json:"auto_orientation"`
	DecodeAnimation bool      `json:"decode_animation"`
	BlendingColor   string    `json:"blending_color"`
	Strip           bool
	Driver          string
}

func readFixture(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "conformance", path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fixtureSource(t testing.TB, pattern, format string) []byte {
	t.Helper()
	return readFixture(t, "fixtures/"+pattern+"-"+format+".bin")
}

func jsonFixture[T any](t testing.TB, path string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(readFixture(t, path), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func fixtureArg[T any](t *testing.T, data json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestCoreConformance(t *testing.T) {
	cases := jsonFixture[struct{ Cases []imageCase }](t, "cases/image.json").Cases
	oracle := jsonFixture[struct {
		Cases []struct {
			ID  string
			Out imageFacts
		}
	}](t, "fixtures/image.json").Cases
	if len(cases) != len(oracle) {
		t.Fatalf("%d cases, %d outputs", len(cases), len(oracle))
	}
	for n, c := range cases {
		if c.ID != oracle[n].ID {
			t.Fatalf("case %s has output %s", c.ID, oracle[n].ID)
		}
		t.Run(c.ID, func(t *testing.T) { checkCoreCase(t, c, oracle[n].Out) })
	}
}

func checkCoreCase(t *testing.T, c imageCase, want imageFacts) {
	t.Helper()
	opts := DefaultOptions()
	if c.AutoOrientation != nil {
		opts.AutoOrientation = *c.AutoOrientation
	}
	if c.DecodeAnimation != nil {
		opts.DecodeAnimation = *c.DecodeAnimation
	}
	m := NewManager(opts)
	if c.Op == "defaults" {
		o := m.Options()
		if o.AutoOrientation != want.AutoOrientation || o.DecodeAnimation != want.DecodeAnimation ||
			o.BlendingColor.Hex() != want.BlendingColor || o.Strip != want.Strip ||
			want.Driver != `Intervention\Image\Drivers\Gd\Driver` {
			t.Fatalf("config %+v differs from oracle %+v", o, want)
		}
		return
	}
	var img *Image
	var err error
	if c.Op == "create" {
		img, err = m.Create(24, 16)
	} else {
		input, pattern := c.Input, c.Pattern
		if input == "" {
			input = "png"
		}
		if pattern == "" {
			pattern = "checker"
		}
		img, err = m.Read(fixtureSource(t, pattern, input))
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := applyCase(t, img, c); err != nil {
		t.Fatal(err)
	}
	if want.InputMIME != "" && (img.SourceFormat().MediaType() != want.InputMIME || img.FrameCount() != want.Frames || img.IsAnimated() != want.Animated) {
		t.Fatalf("source facts differ: %v animated=%v", img, img.IsAnimated())
	}
	var encoded *EncodedImage
	switch c.Format {
	case "", "png":
		encoded, err = img.ToPNG()
	case "jpeg":
		encoded, err = img.ToJPEG(c.Quality)
	case "gif":
		encoded, err = img.ToGIF()
	case "webp":
		encoded, err = img.ToWebP(c.Quality)
	case "bmp":
		encoded, err = img.ToBMP()
	case "auto":
		encoded, err = img.EncodeAuto(c.Quality)
	default:
		f, ok := ParseFormat(c.Format)
		if !ok {
			t.Fatalf("unknown fixture format %s", c.Format)
		}
		encoded, err = img.Encode(f, c.Quality)
	}
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Read(encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	w, h := decoded.Dimensions()
	size := [2]int{want.Width, want.Height}
	if c.RustDimensions != nil {
		if size == *c.RustDimensions {
			t.Fatal("documented rotation size must differ from the oracle")
		}
		size = *c.RustDimensions
	} else if math.Abs(decoded.AspectRatio()-want.Aspect) >= 1e-12 {
		t.Errorf("aspect %g, want %g", decoded.AspectRatio(), want.Aspect)
	}
	if [2]int{w, h} != size || encoded.MediaType() != want.MIME || decoded.SourceFormat().MediaType() != want.MIME {
		t.Fatalf("output %v (%s), want %v (%s)", decoded, encoded.MediaType(), size, want.MIME)
	}
	points := [...]Point{{0, 0}, {w - 1, 0}, {w / 2, h / 2}, {0, h - 1}, {w - 1, h - 1}}
	if len(want.Samples) != len(points) {
		t.Fatalf("fixture has %d samples", len(want.Samples))
	}
	for n, point := range points {
		p, ok := decoded.PickColor(point.X, point.Y)
		if !ok {
			t.Fatalf("missing sample at %v", point)
		}
		actual, expected := p.Channels(), want.Samples[n]
		for ch, v := range actual {
			if ch < 3 && actual[3] == 0 && expected[3] == 0 {
				continue
			}
			diff := int(v) - int(expected[ch])
			if max(diff, -diff) > c.Tolerance {
				t.Errorf("sample %v got %v, want %v within %d", point, actual, expected, c.Tolerance)
				break
			}
		}
	}
	if want.Delays != nil {
		if len(want.Delays) != decoded.FrameCount() {
			t.Fatalf("got %d frames, want %d", decoded.FrameCount(), len(want.Delays))
		}
		for n, want := range want.Delays {
			if got, _ := decoded.FrameDelayMS(n); got != want {
				t.Errorf("frame %d delay %g ms, want %g ms", n, got, want)
			}
		}
	}
	if want.URIPrefix != "" {
		uri := encoded.ToDataURI()
		payload, ok := strings.CutPrefix(uri, want.URIPrefix)
		if !ok || want.ByteSize <= 0 || encoded.Size() != len(encoded.Bytes()) {
			t.Fatalf("incorrect encoded URI or size")
		}
		if data, err := base64.StdEncoding.DecodeString(payload); err != nil || !bytes.Equal(data, encoded.Bytes()) {
			t.Fatalf("incorrect encoded URI payload: %v", err)
		}
		for _, read := range []func() (*Image, error){
			func() (*Image, error) { return m.ReadDataURI(uri) },
			func() (*Image, error) { return m.ReadBase64(payload) },
		} {
			got, err := read()
			if err != nil || got.Width() != img.Width() || got.Height() != img.Height() {
				t.Fatalf("round-trip read %v: %v", got, err)
			}
		}
		if encoded.Format() == FormatWebP && c.Quality != 0 {
			info, err := preflightWebP(encoded.Bytes(), opts)
			wantKind := "VP8 "
			if c.Quality == 100 {
				wantKind = "VP8L"
			}
			if err != nil || info.kind != wantKind {
				t.Fatalf("WebP chunk %q, want %q (%v)", info.kind, wantKind, err)
			}
		}
	}
}

func applyCase(t *testing.T, img *Image, c imageCase) error {
	t.Helper()
	a := c.Args
	num := func(n int) int {
		if bytes.Equal(a[n], []byte("null")) {
			return Auto
		}
		return fixtureArg[int](t, a[n])
	}
	anchor := func(n int) Alignment {
		value, err := ParseAlignment(fixtureArg[string](t, a[n]))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	col := func(n int) Color {
		value, err := ParseColor(fixtureArg[string](t, a[n]))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	switch c.Op {
	case "create", "read", "encode":
	case "resize":
		return img.Resize(num(0), num(1))
	case "resizeDown":
		return img.ResizeDown(num(0), num(1))
	case "scale":
		return img.Scale(num(0), num(1))
	case "scaleDown":
		return img.ScaleDown(num(0), num(1))
	case "cover":
		return img.Cover(num(0), num(1), anchor(2))
	case "coverDown":
		return img.CoverDown(num(0), num(1), anchor(2))
	case "crop":
		return img.Crop(num(0), num(1), num(2), num(3), col(4), anchor(5))
	case "pad":
		return img.Pad(num(0), num(1), col(2), anchor(3))
	case "contain":
		return img.Contain(num(0), num(1), col(2), anchor(3))
	case "flip":
		img.Flip()
	case "flop":
		img.Flop()
	case "rotate":
		return img.Rotate(fixtureArg[float64](t, a[0]), col(1))
	case "orient":
		img.Orient()
	case "greyscale":
		img.Greyscale()
	case "invert":
		img.Invert()
	case "brightness":
		img.Brightness(num(0))
	case "contrast":
		img.Contrast(num(0))
	case "colorize":
		img.Colorize(num(0), num(1), num(2))
	case "blur":
		img.Blur(num(0))
	case "fill":
		if len(a) == 3 {
			img.FillRegion(col(0), num(1), num(2))
		} else {
			img.Fill(col(0))
		}
	case "place":
		stamp, err := Create(6, 4)
		if err != nil {
			return err
		}
		img.Place(stamp.Fill(ColorRGB(224, 32, 64)), anchor(0), num(1), num(2), num(3))
	default:
		t.Fatalf("unknown operation %q", c.Op)
	}
	return nil
}

func TestHigherLossyQualityPreservesMoreTexture(t *testing.T) {
	original, err := Read(fixtureSource(t, "textured", "png"))
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []Format{FormatJPEG, FormatWebP} {
		t.Run(string(format), func(t *testing.T) {
			score := func(quality int) (int, int) {
				t.Helper()
				encoded, err := original.Encode(format, quality)
				if err != nil {
					t.Fatal(err)
				}
				decoded, err := Read(encoded.Bytes())
				if err != nil {
					t.Fatal(err)
				}
				total := 0
				for y := range original.Height() {
					for x := range original.Width() {
						a, _ := decoded.PickColor(x, y)
						b, _ := original.PickColor(x, y)
						want := b.Channels()
						actual := a.Channels()
						for n, got := range actual[:3] {
							delta := int(got) - int(want[n])
							total += max(delta, -delta)
						}
					}
				}
				return encoded.Size(), total
			}
			lowSize, lowError := score(35)
			highSize, highError := score(95)
			if lowSize >= highSize || lowError <= highError {
				t.Fatalf("quality 35: %d bytes, error %d; quality 95: %d bytes, error %d", lowSize, lowError, highSize, highError)
			}
		})
	}
}
