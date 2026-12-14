# Limits and security

Configure `image.Options` budgets, pure-Go pre-decode validators, SVG rejection and metadata stripping when processing untrusted raster uploads.

## Resource budgets

Every decode, canvas creation, animation assembly and geometry transform checks budgets before allocating or mutating pixel buffers:

| Field | Default | Protects against |
| --- | --- | --- |
| `MaxInputBytes` | `33_554_432` (32 MiB) | Oversized uploads, unbounded `ReadStream` inputs and huge base64 strings. |
| `MaxDimension` | `8_192` px | Extreme single-axis dimensions (`8192 x 1` or crafted headers). |
| `MaxPixels` | `24_000_000` | Decompression bombs and animated GIF/WebP pixel amplification (`width * height * frames <= MaxPixels`). |
| `MaxFrames` | `512` | High-frame-count animations exhausting CPU or memory during transforms. |

Two-pass separable resampling also caps intermediate buffers at `min(MaxPixels, 128 MiB / 32)` four-channel `float64` samples and caps total sample visits at `4 * MaxPixels / frames`. If a transform exceeds a budget, it returns `image.ErrLimitExceeded` and leaves existing frames unchanged.

Tighten defaults explicitly on public upload endpoints:

```go
opts := image.DefaultOptions()
opts.MaxDimension = 2048
opts.MaxPixels = 4_000_000
opts.MaxFrames = 60
opts.MaxInputBytes = 5 * 1024 * 1024
opts.Strip = true
manager := image.NewManager(opts)
```

## Pure-Go codecs and pre-decode validation

This module uses pure-Go codecs with zero cgo dependencies:

| Format | Codec library | Licence | Pre-decode validation |
| --- | --- | --- | --- |
| JPEG | Go stdlib `image/jpeg` | BSD-3-Clause | Checks frame dimensions and sampling, validates scan components, and caps APP/COM metadata, scans (64), and cumulative padded scan pixels. |
| PNG | Go stdlib `image/png` | BSD-3-Clause | Checks chunk bounds through `IEND`, caps chunk count at 4,096, checks metadata CRCs, and caps inflated `iCCP` at 4 MiB. |
| GIF | Go stdlib `image/gif` | BSD-3-Clause | Validates LSD, color tables, extensions, frame bounds and frame count; still-only mode stops at frame 1. |
| WebP | `golang.org/x/image/webp` (decode), `github.com/kolesa-team/go-webp/v2/encoder` (encode) | BSD-3-Clause / MIT | Validates RIFF length, chunk padding, cumulative metadata (4 MiB cap), canvas/frame/bitstream dimensions and decodes a sanitized still container. |
| BMP | `golang.org/x/image/bmp` | BSD-3-Clause | Parses DIB header dimensions with widened signed arithmetic before decode. |
| TIFF | `golang.org/x/image/tiff` | BSD-3-Clause | Checks IFD0 and block references, caps block count (65,536), and bounds cumulative padded pixels and referenced compressed bytes, including aliased blocks. |

PNG preflight verifies CRCs for `eXIf`, `iCCP`, `tEXt`, `zTXt`, and `iTXt`. Go's `image/png` verifies the remaining chunk CRCs during decoding.

Untrusted WebP is decoded by `golang.org/x/image/webp`. Its VP8L decoder requires Huffman group indices below 2,600 for both VP8L images and VP8L-compressed `ALPH` chunks. Compact binary trees use eight bytes per node and bound scratch memory without flat-table doubling. The `go-webp/v2/encoder` processes trusted in-memory raster buffers only.

See [Threat model](../design/threat-model.md) for full details and [Security policy](../SECURITY.md) for vulnerability reporting.

## Explicit SVG and unsupported container rejection

SVG files can carry active script and XML payloads. This package is strictly a raster engine:

- `Manager.Read` checks leading bytes with `image.IsSVG` (handling UTF-8 BOM, `<?xml ...?>`, `<!-- ... -->`, `<svg ...>` and `<!DOCTYPE svg ...>`) and rejects SVG with `image.ErrSVG`.
- `Manager.ReadDataURI` rejects `data:image/svg+xml` (case-insensitive) with `image.ErrSVG` before base64 decoding. It looks for the header delimiter within the first 128 bytes.
- Recognized AVIF, HEIC/HEIF and JPEG 2000 container signatures return `image.ErrUnsupported` without invoking a codec. All other unrecognized signatures return `image.ErrUnsupportedInput`.

## Local-only inputs and symlink checks

`Manager` never fetches HTTP or HTTPS URLs. If your application accepts remote URLs, fetch them yourself with SSRF controls and response-size limits before passing the bytes to `Manager.Read`.

For uploaded temporary files, use `Manager.ReadFileNoFollow` (or `laravelimage.ReadUpload`), which opens the final path component with `O_NOFOLLOW | O_NONBLOCK` on Unix and verifies the opened descriptor is a regular file before reading.

## Metadata: EXIF, XMP and ICC profiles

- **EXIF and XMP:** Never emitted by any encoder, regardless of `Options.Strip`. When `AutoOrientation` is `true` (default), EXIF orientation is applied to pixels on read and discarded.
- **ICC profiles:** Retained on JPEG, PNG and WebP output when `Options.Strip` is `false` (default), with a 4 MiB cap on the raw profile. JPEG APP2 framing and PNG iCCP compression overhead have bounded allowances. Set `Options.Strip = true` (or `IMAGE_STRIP=true`) to discard ICC profiles on untrusted uploads.

## Safe response headers

Never derive HTTP `Content-Type` headers from uploaded filenames. Use `EncodedImage.MediaType()`, `laravelimage.IntoResponse(encoded)`, or `laravelimage.Response(img, format, quality)`, which set `Content-Type` from the encoded `Format` and add `X-Content-Type-Options: nosniff`.
