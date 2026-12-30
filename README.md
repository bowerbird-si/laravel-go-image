# laravel-go-image

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-image/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-image/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-image) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-image/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2060%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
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
| full | 139 | 90 | 49 | 0 | 60 | 2026-12-14 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-image/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- Register `laravelimage.New` in `laravel.Options.Packages`. Typed options and `IMAGE_*`
  environment variables replace PHP's vendor publishing and legacy `config/image.php` fallback.
  One immutable service per application holds the config and manager. Pass `ctx` to
  `laravelimage.*` helpers and use `laravelimage.Response` for HTTP image responses.
- Use a typed decode function for each input source (`Read`, `ReadPath`, `ReadFileNoFollow`,
  `ReadStream`, `ReadBase64`, `ReadDataURI`, `ReadUpload`). Decoders enforce input byte,
  dimension, pixel, frame-count, metadata, and codec work limits before raster decode.
- GIF retains animation. Animated WebP preflight validates structure and frame dimensions across
  the animation, and decoding uses frame 0's pixels. Use `FrameCount`, `FrameDelay`, and
  `PickColors` to access frame information normally exposed by PHP's iterator.
- The fixed pure-Go engine uses standard-library JPEG, PNG, and GIF codecs, `golang.org/x/image`
  for BMP, TIFF, and WebP decoding, and `github.com/kolesa-team/go-webp/v2/encoder` for WebP
  encoding. Use `ToNRGBA()` to access a pixel copy. GD and Imagick drivers, PHP modifier and
  analyzer hooks, and text rendering are unavailable.
- The engine uses straight-alpha RGBA8 (`ColorspaceRGB`) and passes through opaque ICC bytes
  without colorspace conversion. JPEG, PNG, and WebP retain ICC when `Strip` is `false`.
  EXIF orientation is applied on decode by default. Encoders omit EXIF and XMP.
- `EncodeByMediaType`, `EncodeByExtension`, and `EncodeByPath` require an explicit supported
  value and accept numeric quality only. `Save` requires a destination path. AVIF, HEIC, and
  JPEG 2000 return `image.ErrUnsupported`. Encoded bytes and GIF palette rounding can differ
  from PHP.
- `ToTIFF` and `ToTIF` produce uncompressed RGBA8 TIFF with 72 DPI tags and a limit of 65,535
  pixels per axis. The pinned PHP GD oracle rejects TIFF output. JPEG, PNG, GIF, WebP, and BMP
  omit DPI metadata.
- `Trim` uses RGBA channel tolerance across all frames and retains a source pixel on uniform
  images (whereas PHP GD rejects animated trims and returns a transparent 1x1 canvas on uniform
  images). `DrawRectangle` paints exactly `[x, x+w) × [y, y+h)`, excluding the far edge PHP GD
  includes. Drawing shapes and strokes can return `image.ErrLimitExceeded` before painting.
- `Sharpen` uses `float64` 3x3 convolution with amount clamped to `0..100` (PHP GD uses `float32`
  convolution and unclamped amounts). Oblique `Rotate` uses nearest-neighbor sampling on the full
  geometric bounding box. `Blur` is capped at 32 passes. `Place` alpha-composites partial opacity
  without an opaque intermediate layer. `ParseColor` accepts 3/4/6/8-digit hex strings and
  `transparent`.
- `Image.String` reports dimensions, frame count, and source format. Encoders construct
  `*EncodedImage` and expose its payload via `Bytes` and `String`. Wrap `Bytes()` in
  `bytes.NewReader` for an `io.Reader`. Use `Manager.ReadPath` to read a local file before
  encoding it.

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
| `github.com/bowerbird-si/laravel-go-image` | `go.laravel.com` v0.7.0 | v0.7.0 | v0.7.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
59 tests · 60 PHP fixtures · 9 fuzz targets (counted by `kit readme`)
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
