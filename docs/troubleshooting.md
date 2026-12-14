# Troubleshooting

Diagnose sentinel errors, startup validation failures, JPEG alpha blending, GIF animation limits and 32-bit build behavior.

## `image.ErrLimitExceeded` on valid-looking uploads

**Cause:** The upload exceeds one of `Options.MaxInputBytes` (32 MiB), `MaxDimension` (8192 px), `MaxPixels` (24M across all frames), `MaxFrames` (512), the 4 MiB cumulative metadata cap, or the two-pass resampling intermediate/work cap. Animated GIFs and animated WebP files count `width * height * frames` against `MaxPixels`.

**Fix:** Raise the specific limit on a dedicated `image.Options` for trusted batch jobs, or set `Options.DecodeAnimation = false` when you only need frame 0 of animated GIF uploads.

## `image.ErrInvalidGeometry` when calling `Resize` or `Scale`

**Cause:** Passing `0` (or a negative number other than `image.Auto`) as width or height is rejected as invalid geometry instead of treating `0` as "keep aspect ratio". `Rotate` with `NaN`/`Inf`, `Gamma <= 0`, `Pixelate <= 0`, and `ReduceColors` outside `1..256` also return `ErrInvalidGeometry`.

**Fix:** Pass `image.Auto` (`-1`) to omit an axis:

```go
err := img.Scale(320, image.Auto)
```

## `image.ErrSVG` on uploaded files or data URIs

**Cause:** The payload starts with an SVG/XML marker or a `data:image/svg+xml` prefix. This package never parses or renders SVG.

**Fix:** Reject the upload as an unsupported active format or route SVG assets through a dedicated sanitizer rather than a raster pipeline.

## `image.ErrUnsupported` vs `image.ErrUnsupportedInput`

**Cause:** Recognized formats without pure-Go codecs (AVIF, HEIC/HEIF, JPEG 2000) return `image.ErrUnsupported`. Unrecognized byte signatures, malformed base64, invalid data URIs, or unknown MIME types/extensions return `image.ErrUnsupportedInput`.

**Fix:** Match both sentinels when reporting unsupported upload formats:

```go
if errors.Is(err, image.ErrUnsupported) || errors.Is(err, image.ErrUnsupportedInput) {
	// Return 415 Unsupported Media Type or 422 Unprocessable Content.
}
```

## `image.ErrCodec` on a file that opens in a browser

**Cause:** The pre-decode container validator rejects malformed chunk bounds, non-zero WebP padding bytes, mismatched WebP bitstream vs canvas dimensions, duplicate PNG `IHDR`/`iCCP` chunks, truncated JPEG markers, or invalid TIFF IFD offsets before invoking the codec.

**Fix:** Inspect the wrapped error text (`err.Error()`) to see which container invariant failed, and re-export the source image cleanly if it is a trusted asset.

## Application fails to start with a `laravelimage:` error

**Cause:** `laravelimage.Package.Register` validates all `IMAGE_*` environment variables and callbacks at startup. An invalid `IMAGE_BLENDING_COLOR`, non-boolean flag, or non-positive limit stops startup instead of silently falling back.

**Fix:** Check the failing `IMAGE_*` variable in your environment or `.env` file. Hex colors must be 3, 4, 6, or 8 hex digits (with or without `#`) or `transparent`; limits must be positive integers.

## Transparent PNG turns white when encoded to JPEG

**Cause:** JPEG does not support alpha transparency, so `ToJPEG` composites transparent pixels over `Options.BlendingColor` (default `#ffffff`).

**Fix:** Call `img.SetBlendingColor(image.ColorRGB(0, 0, 0))` (or set `IMAGE_BLENDING_COLOR=#000000`) before calling `ToJPEG`, or encode to PNG/WebP to preserve alpha.

## Animated GIF only keeps one frame

**Cause:** `Options.DecodeAnimation` is `false` (or `IMAGE_DECODE_ANIMATION=false`), or the image was encoded to a still format such as PNG, JPEG, or WebP.

**Fix:** Keep `Options.DecodeAnimation = true` (default) and encode with `ToGIF()` to retain frames, delays, and loop count.

## Oblique `Rotate` produces a larger canvas than GD

**Cause:** Arbitrary-angle rotation computes the exact geometric bounding box (`ceil(w*|cos| + h*|sin|)`) with nearest-neighbor sampling so rotated corners are not clipped.

**Fix:** Call `Crop` or `Cover` afterward if you need fixed output dimensions.

## Building for `GOARCH=386`

**Cause:** The root `image` package builds and passes all tests on 32-bit `GOARCH=386`, while `laravelimage` imports `go.laravel.com` v0.3.0 whose `pagination` package overflows 32-bit `int`.

**Fix:** Import only `github.com/bowerbird-si/laravel-go-image` on 32-bit targets, or build `laravelimage` on 64-bit targets (`amd64`, `arm64`).
