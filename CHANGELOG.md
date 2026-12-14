# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

### Added

- Pure-Go raster reading, resizing, compositing, drawing, animation, and encoding, with Laravel for Go configuration and HTTP responses.
- Input and transform budgets for untrusted images, standard-library JPEG, PNG, and GIF support, and pure-Go WebP, BMP, and TIFF codecs.
- GIF animation round trips and first-frame decoding for animated WebP. JPEG, PNG, and WebP carry ICC profiles through as opaque bytes.

### PHP differences

- A fixed straight-alpha RGBA8 engine with typed inputs, explicit output paths, and bounded drawing methods that return errors.
- Trim across all frames, half-open rectangles, and uncompressed TIFF output with 72 DPI tags.
- See [Differences from PHP](docs/migrating-from-php.md#deliberate-differences-from-php) for migration details.
