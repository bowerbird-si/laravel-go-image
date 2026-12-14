package laravelimage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/bowerbird-si/laravel-go-image"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// Package installs the image manager like PHP's Intervention\Image\Laravel\ServiceProvider.
// Its zero value installs the defaults, e.g. laravel.Options{Packages: []laravel.Package{&Package{}}}.
type Package struct {
	configure []func(cfg *Config)
}

// New constructs the Go equivalent of PHP's image service provider.
// Callbacks run in order after the IMAGE_* environment settings have been read.
//
//	pkg := New(func(cfg *Config) { cfg.Options.Strip = true })
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register installs the per-application image manager, like PHP's
// ServiceProvider::register. For example, pass New() in laravel.Options.Packages.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return errors.New("laravelimage: package is nil")
	}

	cfg := DefaultConfig()
	if err := cfg.readFrom(app.Env()); err != nil {
		return fmt.Errorf("laravelimage: %w", err)
	}
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("laravelimage: %w", err)
	}

	app.Services(&service{config: cfg, manager: cfg.Manager()})
	return nil
}

type service struct {
	config  Config
	manager *image.Manager
}

// From returns the per-application manager, like PHP's app("intervention.image").
// For example, manager := From(r.Context()). It panics if ctx has no application
// with Package registered.
func From(ctx context.Context) *image.Manager {
	return laravel.ServicesOf[*service](ctx).manager
}

// ConfigFrom returns a copy of the validated config, like PHP's
// config("intervention-image"), e.g. cfg := ConfigFrom(r.Context()).
func ConfigFrom(ctx context.Context) Config {
	return laravel.ServicesOf[*service](ctx).config
}

// Create makes a transparent canvas like PHP's Facades\Image::createImage,
// e.g. img, err := Create(ctx, 32, 24).
func Create(ctx context.Context, width, height int) (*image.Image, error) {
	return From(ctx).Create(width, height)
}

// Animate assembles frames like PHP's Facades\Image::animate,
// e.g. img, err := Animate(ctx, frames, 0) for infinite looping.
func Animate(ctx context.Context, frames []image.FrameInput, loops int) (*image.Image, error) {
	return From(ctx).Animate(frames, loops)
}

// Read decodes bytes like PHP's Facades\Image::decodeBinary,
// e.g. img, err := Read(ctx, data).
func Read(ctx context.Context, data []byte) (*image.Image, error) {
	return From(ctx).Read(data)
}

// ReadPath decodes a local file like PHP's Facades\Image::decodePath,
// e.g. img, err := ReadPath(ctx, "photo.png").
func ReadPath(ctx context.Context, path string) (*image.Image, error) {
	return From(ctx).ReadPath(path)
}

// ReadFileNoFollow decodes a regular file like PHP's Facades\Image::decodeSplFileInfo
// with a final-component symlink check, e.g. img, err := ReadFileNoFollow(ctx, path).
func ReadFileNoFollow(ctx context.Context, path string) (*image.Image, error) {
	return From(ctx).ReadFileNoFollow(path)
}

// ReadStream decodes a reader like PHP's Facades\Image::decodeStream,
// e.g. img, err := ReadStream(ctx, file).
func ReadStream(ctx context.Context, r io.Reader) (*image.Image, error) {
	return From(ctx).ReadStream(r)
}

// ReadBase64 decodes text like PHP's Facades\Image::decodeBase64,
// e.g. img, err := ReadBase64(ctx, text).
func ReadBase64(ctx context.Context, text string) (*image.Image, error) {
	return From(ctx).ReadBase64(text)
}

// ReadDataURI decodes a data URI like PHP's Facades\Image::decodeDataUri,
// e.g. img, err := ReadDataURI(ctx, uri).
func ReadDataURI(ctx context.Context, uri string) (*image.Image, error) {
	return From(ctx).ReadDataURI(uri)
}

// ReadUpload decodes an uploaded file like PHP's Facades\Image::decodeSplFileInfo
// with a final-component symlink check, e.g. img, err := ReadUpload(ctx, form.Photo).
func ReadUpload(ctx context.Context, upload *web.Upload) (*image.Image, error) {
	if upload == nil {
		return nil, image.ErrUnsupportedInput
	}
	return ReadFileNoFollow(ctx, upload.Path())
}
