package laravelimage_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"

	"github.com/bowerbird-si/laravel-go-image"
	"github.com/bowerbird-si/laravel-go-image/laravelimage"
	"go.laravel.com/web"
)

type conformanceCase struct {
	ID        string
	Op        string
	Args      []json.RawMessage
	Tolerance int
}

type conformanceFacts struct {
	Driver  string
	Options struct {
		AutoOrientation bool
		DecodeAnimation bool
		BackgroundColor string
		Strip           bool
	}
	Status  int
	Width   int
	Height  int
	Aspect  float64
	MIME    string
	Samples [][4]uint8
}

func TestLaravelConformance(t *testing.T) {
	var input struct{ Cases []conformanceCase }
	var expected struct {
		Cases []struct {
			ID  string
			Out conformanceFacts
		}
	}
	for path, target := range map[string]any{
		"cases/laravel.json":    &input,
		"fixtures/laravel.json": &expected,
	} {
		data := readFixture(t, filepath.Join(fixtureDir, path))
		if err := json.Unmarshal(data, target); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if len(input.Cases) != 9 || len(expected.Cases) != len(input.Cases) {
		t.Fatalf("case count %d, fixture count %d, want 9 of each", len(input.Cases), len(expected.Cases))
	}

	ctx := appContext(t, laravelimage.New(), nil)
	for i, c := range input.Cases {
		t.Run(c.ID, func(t *testing.T) {
			fixture := expected.Cases[i]
			if fixture.ID != c.ID {
				t.Fatalf("fixture ID = %q, want %q", fixture.ID, c.ID)
			}
			switch c.Op {
			case "defaults":
				checkDefaults(t, fixture.Out)
			case "response":
				checkResponseCase(t, ctx, c, fixture.Out)
			default:
				t.Fatalf("unknown operation %q", c.Op)
			}
		})
	}
}

func checkDefaults(t *testing.T, want conformanceFacts) {
	t.Helper()
	cfg := laravelimage.DefaultConfig()
	o := cfg.Options
	if cfg.Driver() != "go" || want.Driver != `Intervention\Image\Drivers\Gd\Driver` {
		t.Fatalf("fixture driver = %q, adapter driver = %q", want.Driver, cfg.Driver())
	}
	if o.AutoOrientation != want.Options.AutoOrientation || o.DecodeAnimation != want.Options.DecodeAnimation ||
		o.BlendingColor.Hex() != want.Options.BackgroundColor || o.Strip != want.Options.Strip {
		t.Fatalf("options %+v differ from PHP fixture %+v", o, want.Options)
	}
}

func checkResponseCase(t *testing.T, ctx context.Context, c conformanceCase, want conformanceFacts) {
	t.Helper()
	if len(c.Args) != 2 {
		t.Fatalf("expected source and format arguments, got %v", c.Args)
	}
	var source, formatName string
	if err := json.Unmarshal(c.Args[0], &source); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(c.Args[1], &formatName); err != nil {
		t.Fatal(err)
	}
	var format image.Format
	if formatName != "" {
		var ok bool
		format, ok = image.ParseFormat(formatName)
		if !ok {
			t.Fatalf("unknown fixture format %q", formatName)
		}
	}
	img, err := responseSource(t, ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	factory := laravelimage.NewResponseFactory(img, format, image.DefaultQuality)
	for _, call := range []struct {
		name string
		make func() (*web.Response, error)
	}{
		{"Response", func() (*web.Response, error) { return laravelimage.Response(img, format, image.DefaultQuality) }},
		{"factory.Make", factory.Make},
		{"factory.Response", factory.Response},
	} {
		res, err := call.make()
		if err != nil {
			t.Fatalf("%s: %v", call.name, err)
		}
		checkResponseFacts(t, call.name, res, want, c.Tolerance)
	}
}

func responseSource(t *testing.T, ctx context.Context, source string) (*image.Image, error) {
	t.Helper()
	path := filepath.Join(fixtureDir, "fixtures", "flat-png.bin")
	switch source {
	case "source":
		return laravelimage.Read(ctx, readFixture(t, path))
	case "path":
		return laravelimage.ReadPath(ctx, path)
	case "file-info":
		return laravelimage.ReadFileNoFollow(ctx, path)
	case "stream":
		return laravelimage.ReadStream(ctx, bytes.NewReader(readFixture(t, path)))
	case "base64":
		return laravelimage.ReadBase64(ctx, base64.StdEncoding.EncodeToString(readFixture(t, path)))
	case "data-uri":
		return laravelimage.ReadDataURI(ctx, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(readFixture(t, path)))
	case "created":
		img, err := laravelimage.Create(ctx, 24, 16)
		if err != nil {
			return nil, err
		}
		return img.Fill(image.ColorRGB(80, 120, 150)), nil
	default:
		t.Fatalf("unknown fixture source %q", source)
		return nil, nil
	}
}

func checkResponseFacts(t *testing.T, name string, res *web.Response, want conformanceFacts, tolerance int) {
	t.Helper()
	if res.Status != want.Status || res.Header.Get("Content-Type") != want.MIME ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%s: status = %d, headers = %v, want status %d, MIME %s and nosniff", name, res.Status, res.Header, want.Status, want.MIME)
	}
	decoded, err := image.Read(res.Body)
	if err != nil {
		t.Fatalf("%s: decode response: %v", name, err)
	}
	w, h := decoded.Dimensions()
	if w != want.Width || h != want.Height || math.Abs(decoded.AspectRatio()-want.Aspect) >= 1e-12 ||
		decoded.SourceFormat().MediaType() != want.MIME {
		t.Fatalf("%s: decoded response = %v, want %dx%d, aspect %g and MIME %s", name, decoded, want.Width, want.Height, want.Aspect, want.MIME)
	}

	points := [...]image.Point{{X: 0, Y: 0}, {X: w - 1, Y: 0}, {X: w / 2, Y: h / 2}, {X: 0, Y: h - 1}, {X: w - 1, Y: h - 1}}
	if len(want.Samples) != len(points) {
		t.Fatalf("fixture has %d pixel samples, want %d", len(want.Samples), len(points))
	}
	for i, p := range points {
		color, ok := decoded.PickColor(p.X, p.Y)
		if !ok {
			t.Fatalf("%s: no pixel at %v", name, p)
		}
		got, expected := color.Channels(), want.Samples[i]
		for channel, value := range got {
			diff := int(value) - int(expected[channel])
			if max(diff, -diff) > tolerance {
				t.Errorf("%s: pixel %v = %v, want %v within %d", name, p, got, expected, tolerance)
				break
			}
		}
	}
}
