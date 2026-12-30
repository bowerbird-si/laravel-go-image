# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

### Deprecated

- `Version` retains its current value. Read the module version from `runtime/debug.ReadBuildInfo` instead.

## [0.4.0] - 2026-12-30

### Changed

- **Breaking:** The exported Version constant now reads "0.4.0".

### Migration from 0.3

Update any exact version check from `image.Version == "0.3.0"` to `image.Version == "0.4.0"`. Image operations use the same API.

### Fixed

- Read strip-based TIFF images with zero RowsPerStrip or zero TileWidth as the Go TIFF codec does. The same block limits apply.
- Distinguish external codec dependencies from the PHP source notices.

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-image v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-image@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-image v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-image v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-image@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-image v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-14

Requires `go.laravel.com` v0.3.0 (adapter only; core package has no framework dependency).

### Added

- Framework-free pure-Go raster image core (`package image`) supporting JPEG, PNG, GIF (animated), WebP (lossy VP8 and lossless VP8L), BMP, and TIFF with zero cgo and `GOARCH=386` support.
- Pre-decode container, header, dimension, pixel, frame, metadata, and transform/drawing work budgets, explicit SVG rejection (`ErrSVG`), and bounded recognition for AVIF, HEIC, and JPEG 2000 (`ErrUnsupported`).
- Laravel for Go v0.3.0 adapter (`laravelimage`) with `IMAGE_*` startup configuration, context helpers, symlink-safe `ReadUpload`, and HTTP image responses with `X-Content-Type-Options: nosniff`.
- Full parity matrix against `intervention/image-laravel` 4.1.1 and Intervention Image v3 (90 covered, 49 reviewed divergences, 0 planned) backed by 60 shared PHP-generated fixtures.

### PHP differences

- A fixed straight-alpha RGBA8 engine with typed inputs, explicit output paths, and bounded drawing methods that return errors.
- Trim across all frames, float64 clamped sharpening, half-open rectangles, and uncompressed TIFF output with 72 DPI tags.
- See [Differences from PHP](docs/migrating-from-php.md#deliberate-differences-from-php) for migration details.
