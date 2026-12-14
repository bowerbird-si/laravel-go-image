package laravelimage_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bowerbird-si/laravel-go-image"
	"github.com/bowerbird-si/laravel-go-image/laravelimage"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

const fixtureDir = "../testdata/conformance"

func appOptions(pkg laravel.Package, vars map[string]string) laravel.Options {
	env := config.NewEnv(map[string]string{
		"APP_KEY":          "base64:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=",
		"APP_URL":          "https://example.com",
		"SESSION_DRIVER":   "memory",
		"CACHE_STORE":      "memory",
		"QUEUE_CONNECTION": "sync",
	})
	return laravel.Options{
		Env:      env.With(vars),
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Packages: []laravel.Package{pkg},
	}
}

func appContext(t *testing.T, pkg laravel.Package, vars map[string]string) context.Context {
	t.Helper()
	app, err := laravel.New(appOptions(pkg, vars))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})
	return app.Context(context.Background())
}

func TestRegistration(t *testing.T) {
	ctx := appContext(t, &laravelimage.Package{}, nil)
	cfg := laravelimage.ConfigFrom(ctx)
	if cfg != laravelimage.DefaultConfig() || cfg.Driver() != "go" || cfg.Options != image.DefaultOptions() {
		t.Fatalf("zero value package config: %+v", cfg)
	}
	manager := laravelimage.From(ctx)
	if manager != laravelimage.From(ctx) || manager.Options() != cfg.Options || cfg.Manager().Options() != cfg.Options {
		t.Fatal("manager should be a per-app singleton using the registered options")
	}
	cfg.Options.MaxDimension = 1
	if laravelimage.ConfigFrom(ctx).Options != image.DefaultOptions() {
		t.Fatal("ConfigFrom leaked mutable state")
	}

	var pkg *laravelimage.Package
	if err := pkg.Register(nil); err == nil {
		t.Fatal("nil package registered successfully")
	}
}

func TestEnvironmentAndConfigure(t *testing.T) {
	vars := map[string]string{
		"IMAGE_AUTO_ORIENTATION": "off",
		"IMAGE_DECODE_ANIMATION": "(false)",
		"IMAGE_BLENDING_COLOR":   "#12345678",
		"IMAGE_STRIP":            "yes",
		"IMAGE_MAX_DIMENSION":    "125",
		"IMAGE_MAX_PIXELS":       "18446744073709551615",
		"IMAGE_MAX_FRAMES":       "13",
		"IMAGE_MAX_INPUT_BYTES":  "4294967296",
	}
	want := image.Options{
		AutoOrientation: false, DecodeAnimation: false, BlendingColor: image.ColorRGBA(18, 52, 86, 120), Strip: true,
		MaxDimension: 125, MaxPixels: ^uint64(0), MaxFrames: 13, MaxInputBytes: 4294967296,
	}
	var retained *laravelimage.Config
	pkg := laravelimage.New(func(cfg *laravelimage.Config) {
		if cfg.Options != want {
			t.Fatalf("options from env = %+v, want %+v", cfg.Options, want)
		}
		retained = cfg
		cfg.Options.MaxFrames++
	}, nil, func(cfg *laravelimage.Config) {
		cfg.Options.MaxFrames *= 2
	})
	ctx := appContext(t, pkg, vars)
	retained.Options.MaxFrames = 1
	want.MaxFrames = 28
	if got := laravelimage.ConfigFrom(ctx).Options; got != want || laravelimage.From(ctx).Options() != want {
		t.Fatalf("registered options = %+v, want %+v", got, want)
	}
}

func TestInvalidEnvironment(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value string
	}{
		{"IMAGE_AUTO_ORIENTATION", "maybe"},
		{"IMAGE_DECODE_ANIMATION", "enabled"},
		{"IMAGE_BLENDING_COLOR", "#nope"},
		{"IMAGE_STRIP", "certainly"},
		{"IMAGE_MAX_DIMENSION", "3.5"},
		{"IMAGE_MAX_DIMENSION", "0"},
		{"IMAGE_MAX_DIMENSION", "-1"},
		{"IMAGE_MAX_PIXELS", "1k"},
		{"IMAGE_MAX_PIXELS", "0"},
		{"IMAGE_MAX_PIXELS", "-1"},
		{"IMAGE_MAX_PIXELS", "18446744073709551616"},
		{"IMAGE_MAX_FRAMES", "one"},
		{"IMAGE_MAX_FRAMES", "0"},
		{"IMAGE_MAX_FRAMES", "-1"},
		{"IMAGE_MAX_INPUT_BYTES", "1MiB"},
		{"IMAGE_MAX_INPUT_BYTES", "0"},
		{"IMAGE_MAX_INPUT_BYTES", "-1"},
		{"IMAGE_MAX_INPUT_BYTES", "9223372036854775808"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			pkg := laravelimage.New(func(cfg *laravelimage.Config) { *cfg = laravelimage.DefaultConfig() })
			app, err := laravel.New(appOptions(pkg, map[string]string{tc.key: tc.value}))
			if app != nil {
				_ = app.Close()
			}
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("startup error = %v, want %s error", err, tc.key)
			}
		})
	}
}

func TestInvalidConfiguredLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*laravelimage.Config)
	}{
		{"MaxDimension", func(c *laravelimage.Config) { c.Options.MaxDimension = -1 }},
		{"MaxPixels", func(c *laravelimage.Config) { c.Options.MaxPixels = 0 }},
		{"MaxFrames", func(c *laravelimage.Config) { c.Options.MaxFrames = -1 }},
		{"MaxInputBytes", func(c *laravelimage.Config) { c.Options.MaxInputBytes = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, err := laravel.New(appOptions(laravelimage.New(tc.change), nil))
			if app != nil {
				_ = app.Close()
			}
			if !errors.Is(err, image.ErrLimitExceeded) || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("startup error = %v, want limit error for %s", err, tc.name)
			}
		})
	}
}

func TestParallelAppIsolation(t *testing.T) {
	pkg := laravelimage.New(func(cfg *laravelimage.Config) { cfg.Options.MaxDimension++ })
	for _, limit := range []int{4, 8, 16} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			t.Parallel()
			ctx := appContext(t, pkg, map[string]string{"IMAGE_MAX_DIMENSION": strconv.Itoa(limit - 1)})
			if got := laravelimage.ConfigFrom(ctx).Options.MaxDimension; got != limit {
				t.Fatalf("dimension limit = %d, want %d", got, limit)
			}
			if _, err := laravelimage.Create(ctx, limit, 1); err != nil {
				t.Fatal(err)
			}
			if _, err := laravelimage.Create(ctx, limit+1, 1); !errors.Is(err, image.ErrLimitExceeded) {
				t.Fatalf("Create exceeded the per-app limit: %v", err)
			}
		})
	}
}

func TestContextHelpersUseManagerLimits(t *testing.T) {
	ctx := appContext(t, laravelimage.New(), map[string]string{
		"IMAGE_MAX_DIMENSION": "4",
		"IMAGE_MAX_FRAMES":    "1",
	})
	path := filepath.Join(fixtureDir, "fixtures", "flat-png.bin")
	data := readFixture(t, path)
	text := base64.StdEncoding.EncodeToString(data)
	for name, read := range map[string]func() (*image.Image, error){
		"bytes":     func() (*image.Image, error) { return laravelimage.Read(ctx, data) },
		"path":      func() (*image.Image, error) { return laravelimage.ReadPath(ctx, path) },
		"no-follow": func() (*image.Image, error) { return laravelimage.ReadFileNoFollow(ctx, path) },
		"stream":    func() (*image.Image, error) { return laravelimage.ReadStream(ctx, bytes.NewReader(data)) },
		"base64":    func() (*image.Image, error) { return laravelimage.ReadBase64(ctx, text) },
		"data URI":  func() (*image.Image, error) { return laravelimage.ReadDataURI(ctx, "data:image/png;base64,"+text) },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := read(); !errors.Is(err, image.ErrLimitExceeded) {
				t.Fatalf("decode exceeded the per-app limit: %v", err)
			}
		})
	}
	frame, err := laravelimage.Create(ctx, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	input := image.FrameInput{Image: frame, Delay: 100 * time.Millisecond}
	img, err := laravelimage.Animate(ctx, []image.FrameInput{input}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if delay, ok := img.FrameDelay(0); !ok || delay != input.Delay || img.FrameCount() != 1 || img.Loops() != 2 {
		t.Fatalf("unexpected animation: %v, loops %d, delay %v", img, img.Loops(), delay)
	}
	if _, err := laravelimage.Animate(ctx, []image.FrameInput{input, input}, 0); !errors.Is(err, image.ErrLimitExceeded) {
		t.Fatalf("Animate exceeded the per-app frame limit: %v", err)
	}
}

func TestReadUpload(t *testing.T) {
	if _, err := laravelimage.ReadUpload(context.Background(), nil); !errors.Is(err, image.ErrUnsupportedInput) {
		t.Fatalf("nil upload error = %v", err)
	}

	source := filepath.Join(fixtureDir, "fixtures", "flat-png.bin")
	data := readFixture(t, source)
	target := filepath.Join(t.TempDir(), "target.png")
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	opts := appOptions(laravelimage.New(), nil)
	opts.Routes = laravel.Routes{
		API: func(route *routing.Router, _ *config.Config) {
			route.Post("/image/{mode}", func(r *web.Request) *web.Response {
				var form struct {
					Photo *web.Upload `json:"photo"`
				}
				if err := r.BindInto(&form); err != nil {
					return web.Fail(err)
				}
				if form.Photo == nil {
					t.Error("multipart file did not bind")
					return web.Text("missing upload").WithStatus(http.StatusBadRequest)
				}

				linked := r.PathValue("mode") == "symlink"
				if linked {
					if err := os.Remove(form.Photo.Path()); err != nil {
						return web.Fail(err)
					}
					if err := os.Symlink(target, form.Photo.Path()); err != nil {
						return web.Fail(err)
					}
				}
				img, err := laravelimage.ReadUpload(r.Context(), form.Photo)
				if linked && err != nil {
					return web.Text("symlink rejected").WithStatus(http.StatusBadRequest)
				}
				if err != nil {
					return web.Fail(err)
				}
				res, err := laravelimage.Response(img, "", 0)
				if err != nil {
					return web.Fail(err)
				}
				return res
			})
		},
	}
	client := laraveltest.New(t, opts)
	file := webtest.File{Field: "photo", Name: "photo.png", Content: data}
	res := client.Upload("/api/image/file", nil, file).AssertOK()
	if got := res.Header.Get("Content-Type"); got != "image/png" {
		t.Fatalf("upload response content type = %q", got)
	}
	img, err := image.Read([]byte(res.Body))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := img.Dimensions(); w != 24 || h != 16 {
		t.Errorf("uploaded image dimensions = %dx%d", w, h)
	}

	t.Run("symlink", func(t *testing.T) {
		if err := os.Symlink(target, filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		client.Upload("/api/image/symlink", nil, file).AssertStatus(http.StatusBadRequest).AssertSee("symlink rejected")
	})
}

func TestIntoResponse(t *testing.T) {
	img, err := image.Create(3, 2)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := img.ToPNG()
	if err != nil {
		t.Fatal(err)
	}
	res := laravelimage.IntoResponse(encoded)
	if res.Status != http.StatusOK || res.Header.Get("Content-Type") != "image/png" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(res.Body, encoded.Bytes()) {
		t.Fatalf("unexpected image response: status %d, headers %v, body %d bytes", res.Status, res.Header, len(res.Body))
	}
	res.Body[0] = 0
	if bytes.Equal(res.Body, encoded.Bytes()) {
		t.Fatal("response aliases encoded bytes")
	}
	if got := laravelimage.IntoResponse(nil); got.Status != http.StatusInternalServerError {
		t.Errorf("nil encoded image response status = %d", got.Status)
	}
}

func TestResponseErrors(t *testing.T) {
	if res, err := laravelimage.Response(nil, "", 0); res != nil || !errors.Is(err, image.ErrInvalidGeometry) {
		t.Fatalf("nil image: response %v, error %v", res, err)
	}
	img, err := image.Create(3, 2)
	if err != nil {
		t.Fatal(err)
	}
	factory := laravelimage.NewResponseFactory(img, image.FormatAVIF, 85)
	for _, call := range []func() (*web.Response, error){factory.Make, factory.Response} {
		if res, err := call(); res != nil || !errors.Is(err, image.ErrUnsupported) {
			t.Fatalf("unsupported encoder: response %v, error %v", res, err)
		}
	}
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
