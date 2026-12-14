# laravel-go-image

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-image/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-image/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-image/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2060%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`intervention/image-laravel`](https://github.com/Intervention/image-laravel) with raster behavior from Intervention Image v3. Resize, crop, filter, draw and encode JPEG, PNG, GIF, WebP, BMP and TIFF images in pure Go with zero cgo. Community package, not affiliated with Laravel.

## Quick start

```shellscript
go get github.com/bowerbird-si/laravel-go-image
```

```go
package image_test

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-image"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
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

The same code is in [`example_test.go`](example_test.go); CI compiles and runs it.

## PHP parity

<!-- kit:parity -->
Follows [intervention/image-laravel](https://github.com/Intervention/image-laravel) 4.1.1 (commit `8a8bd2c7bb4a`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 139 | 95 | 44 | 0 | 60 | 2026-12-14 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-image/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- Register `laravelimage.New` in `laravel.Options.Packages`. Typed options and `IMAGE_*`
  environment variables replace PHP's vendor publishing and legacy `config/image.php` fallback.
  One immutable service per application holds the config and manager; pass `ctx` to
  `laravelimage.*` helpers and use `laravelimage.Response` for HTTP image responses.
- Use a typed decode function for each input source (`Read`, `ReadPath`, `ReadFileNoFollow`,
  `ReadStream`, `ReadBase64`, `ReadDataURI`, `ReadUpload`). Decoders enforce input byte,
  dimension, pixel, frame-count, and metadata limits before allocating pixel buffers. GIF retains
  animation; animated WebP validates every frame and decodes to frame 0.
- The engine uses pure-Go codecs (Go stdlib `image/jpeg`, `image/png`, `image/gif`;
  `golang.org/x/image` for BMP and TIFF; `github.com/kolesa-team/go-webp/v2` for WebP) with no
  GD/Imagick driver switching, native PHP driver handles, or PHP modifier/analyzer plugins. Images
  stay in 8-bit sRGB/RGBA8 (`ColorspaceRGB`) with no CMYK conversion or bundled font renderer.
- EXIF orientation is applied on decode by default. Encoders omit EXIF, XMP, and DPI metadata.
  JPEG, PNG, and WebP retain ICC profiles when `Strip` is `false`.
- `EncodeByMediaType`, `EncodeByExtension`, and `EncodeByPath` require an explicit supported value
  and accept numeric quality only. `Save` requires an explicit destination path. AVIF, HEIC, and
  JPEG 2000 return `image.ErrUnsupported`. Encoded bytes and GIF palette rounding can differ from
  PHP.
- Oblique `Rotate` uses nearest-neighbor sampling on the full geometric bounding box. `Blur` is
  capped at 32 passes. `Place` alpha-composites partial opacity without an opaque intermediate
  layer. `ParseColor` accepts 3/4/6/8-digit hex strings and `transparent`.
- `Image.String` reports dimensions, frame count, and source format. Encoders construct
  `*EncodedImage` and expose its payload via `Bytes` and `String`; wrap `Bytes()` in
  `bytes.NewReader` when an `io.Reader` is needed.

## Installation and configuration

Import `github.com/bowerbird-si/laravel-go-image` directly for the framework-free raster core
(zero `go.laravel.com` dependency, builds cleanly on `GOARCH=386`). Import
`github.com/bowerbird-si/laravel-go-image/laravelimage` to register `laravelimage.New` in a
Laravel for Go application and serve HTTP image responses. See the
[guide](docs/index.md) for configuration, budgets, and recipes.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-image` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
50 tests · 60 PHP fixtures · 9 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-image`](https://github.com/bowerbird-si/laravel-rust-image) ([docs](https://oss.bowerbird.si/image/)): the Rust version of this package.
- [`laravel-go-avatar`](https://github.com/bowerbird-si/laravel-go-avatar): initials-based avatar generator when users have no uploaded photo.
- [`laravel-go-clamav`](https://github.com/bowerbird-si/laravel-go-clamav): clamAV antivirus upload scanning paired with image processing.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [intervention/image-laravel](https://github.com/Intervention/image-laravel) and
[intervention/image](https://github.com/Intervention/image). Pure-Go codec libraries:
[golang.org/x/image](https://pkg.go.dev/golang.org/x/image) (BSD-3-Clause) and
[kolesa-team/go-webp](https://github.com/kolesa-team/go-webp) (MIT). Licence notices are in
[NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
