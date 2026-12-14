# laravel-go-image

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-image/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-image/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-image/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2060%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`intervention/image-laravel`](https://github.com/Intervention/image-laravel): image manipulation, resizing, encoding and Laravel integration. Community package, not affiliated with Laravel.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** in development, not released yet.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-image
```

```go
package image_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-image"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(image.Version != "")
	// Output: true
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [intervention/image-laravel](https://github.com/Intervention/image-laravel) 4.1.1 (commit `8a8bd2c7bb4a`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 139 | 95 | 44 | 0 | 60 | 2026-12-14 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-image/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- Register the adapter in `laravel.Options.Packages`. Typed options and `IMAGE_*` environment
  variables take the place of PHP's vendor publishing and legacy `config/image.php` fallback.
  One service per application holds the config and manager. Pass the application context to facade
  functions and use `laravelimage.Response` for HTTP image responses.
- Use a typed decode function for each source. Manage allocation through encoded byte, dimension,
  pixel, and frame limits. GIF retains animation, and animated WebP decodes to its first frame.
- The manager and images use a fixed codec set. Create images with the manager and use `ToNRGBA`
  for a copy of the raster. Frame count, delays, and colors are accessible through typed methods.
  The raster uses RGB with alpha throughout. Colorspace conversion, font rendering, and PHP
  modifier and analyzer plugins are unavailable.
- EXIF orientation is applied on decode by default. Encoders omit EXIF, XMP, and DPI metadata.
  JPEG, PNG, and WebP may retain ICC profiles when `Strip` is false.
- Encoding by MIME type, extension, or path needs an explicit value supported by the Go codec
  set. Saving an image always needs a destination path. AVIF, HEIC, and JPEG 2000 encoding return
  `image.ErrUnsupported`. JPEG and WebP accept numeric quality. Encoded bytes and palette rounding
  can differ from PHP.
- Oblique rotation uses nearest-neighbor sampling and the full geometric bounds. Blur is capped
  at 32 passes. Watermark placement preserves transparency when compositing with opacity.
  Color strings accept hex RGB, hex RGBA, and `transparent`.
- `Image.String` reports dimensions, frame count, and source format. Encoders construct
  `EncodedImage` and expose its payload through `Bytes` and `String`. Use `bytes.NewReader`
  when a reader is needed and `Manager.ReadPath` to decode a file.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-image/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-image` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
44 tests · 60 PHP fixtures · 9 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-image`](https://github.com/bowerbird-si/laravel-rust-image) ([docs](https://oss.bowerbird.si/image/)): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [intervention/image-laravel](https://github.com/Intervention/image-laravel). Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
