# Getting started

Install `laravel-go-image`, decode and transform an image in pure Go, and register `laravelimage` in a Laravel for Go application.

## Prerequisites

- Go 1.27 or newer (no C compiler or cgo required).
- `go.laravel.com` v0.3.0 if you use the `laravelimage` adapter.

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-image
```

## Standalone core quick start

The root package has no dependency on `go.laravel.com` and builds with `CGO_ENABLED=0` on both 64-bit and 32-bit (`GOARCH=386`) targets.

```go
package main

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-image"
)

func main() {
	img, err := image.Create(24, 16)
	if err != nil {
		log.Fatal(err)
	}
	img.Fill(image.ColorRGB(80, 120, 150))
	png, err := img.ToPNG()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(img.Width(), img.Height(), png.MediaType())
	// Output: 24 16 image/png
}
```

Use package-level functions (`image.Read`, `image.Create`, `image.ReadPath`, `image.ReadStream`, `image.ReadBase64`, `image.ReadDataURI`) for default limits, or create an explicit manager with `image.NewManager(opts)` to customize budgets and blending options.

## Laravel for Go setup

Register `laravelimage.New` in `laravel.Options.Packages`:

```go
package main

import (
	"github.com/bowerbird-si/laravel-go-image/laravelimage"
	laravel "go.laravel.com"
)

func options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			laravelimage.New(func(cfg *laravelimage.Config) {
				cfg.Options.Strip = true
			}),
		},
	}
}
```

Inside route handlers, call `laravelimage.ReadUpload(r.Context(), form.Photo)` or `laravelimage.From(r.Context())`, then return `laravelimage.IntoResponse(encoded)` or `laravelimage.Response(img, format, quality)`.

## Next

- [Transforms and encoding](transforms-and-encoding.md) for resizing, filters, drawing and codecs.
- [Laravel integration](laravel.md) for `IMAGE_*` environment variables and HTTP responses.
- [Limits and security](limits-and-security.md) for upload budgets and pure-Go codec details.
- [Cookbook](cookbook.md) for complete end-to-end recipes.
