# Migrating from PHP

Map Intervention Image v3 and `intervention/image-laravel` v4 calls to their typed Go counterparts and review every deliberate divergence.

## Side-by-side example

PHP (`intervention/image-laravel`):

```php
use Intervention\Image\Laravel\Facades\Image;

$thumb = Image::read($bytes)->cover(160, 160)->toWebp(90);
return response((string) $thumb, 200, ['Content-Type' => $thumb->mediaType()]);
```

Go (`laravel-go-image` + `laravelimage`):

```go
img, err := laravelimage.Read(ctx, bytes)
if err != nil {
	return nil, err
}
if err := img.Cover(160, 160, image.AlignCenter); err != nil {
	return nil, err
}
res, err := laravelimage.Response(img, image.FormatWebP, 90)
```

## API mapping

| PHP (`intervention/image` v3 / `image-laravel` v4) | Go (`image` / `laravelimage`) |
| --- | --- |
| `Image::read($bytes)` / `Image::decodeBinary($bytes)` | `image.Read(data)` or `laravelimage.Read(ctx, data)` |
| `Image::read($path)` / `decodePath($path)` | `manager.ReadPath(path)` or `laravelimage.ReadPath(ctx, path)` |
| `Image::decodeSplFileInfo($file)` | `manager.ReadFileNoFollow(path)` or `laravelimage.ReadUpload(ctx, upload)` |
| `Image::read($stream)` / `decodeStream($stream)` | `manager.ReadStream(r)` or `laravelimage.ReadStream(ctx, r)` |
| `Image::read($base64)` / `decodeBase64($text)` | `manager.ReadBase64(text)` or `laravelimage.ReadBase64(ctx, text)` |
| `Image::read($dataUri)` / `decodeDataUri($uri)` | `manager.ReadDataURI(uri)` or `laravelimage.ReadDataURI(ctx, uri)` |
| `Image::create($w, $h)` / `createImage($w, $h)` | `image.Create(w, h)` or `laravelimage.Create(ctx, w, h)` |
| `Image::animate(...)` | `image.Animate(frames, loops)` or `laravelimage.Animate(ctx, frames, loops)` |
| `app('intervention.image')` | `laravelimage.From(ctx)` |
| `config('intervention-image')` | `laravelimage.ConfigFrom(ctx)` |
| `resize($w, $h)` / `resizeDown` / `scale` / `scaleDown` | `Resize`, `ResizeDown`, `Scale`, `ScaleDown` (`image.Auto` omits an axis) |
| `cover`, `coverDown`, `crop`, `pad`, `contain` | Same names with typed `Alignment` and `Color` |
| `resizeCanvas`, `resizeCanvasRelative`, `trim` | `ResizeCanvas`, `ResizeCanvasRelative`, `Trim` |
| `flip`, `flop`, `rotate`, `orient` | Same names (positive `Rotate` is counterclockwise) |
| `greyscale`, `invert`, `brightness`, `contrast`, `gamma`, `colorize`, `blur`, `sharpen`, `pixelate`, `reduceColors` | Same names (`Blur` capped at 32 passes) |
| `fill($c)`, `fill($c, $x, $y)`, `place(...)`, `blendTransparency` | `Fill`, `FillRegion`, `Place`, `BlendTransparency` |
| `drawPixel`, `drawRectangle`, `drawEllipse`, `drawCircle`, `drawPolygon`, `drawLine`, `drawBezier` | Same names with Go method casing. Shapes and strokes return errors. |
| `count`, `isAnimated`, `loops`, `setLoops`, `removeAnimation`, `sliceAnimation` | `FrameCount`, `IsAnimated`, `Loops`, `SetLoops`, `RemoveAnimation`, `SliceAnimation` |
| `profile`, `setProfile`, `removeProfile`, `resolution`, `setResolution`, `clone` | `Profile`, `SetProfile`, `RemoveProfile`, `Resolution`, `SetResolution`, `Clone` |
| `encode()`, `toPng()`, `toJpeg()`, `toWebp()`, `toGif()`, `toBmp()`, `toTiff()` | `EncodeAuto`, `ToPNG`, `ToJPEG`, `ToWebP`, `ToGIF`, `ToBMP`, `ToTIFF` |
| `encodeByMediaType`, `encodeByExtension`, `encodeByPath`, `save` | `EncodeByMediaType`, `EncodeByExtension`, `EncodeByPath`, `Save` |
| `(string) $encoded`, `$encoded->mediaType()`, `$encoded->toDataUri()`, `$encoded->size()` | `encoded.Bytes()`, `encoded.String()`, `encoded.MediaType()`, `encoded.ToDataURI()`, `encoded.Size()` |
| `Response::image($img)` / `ImageResponseFactory` | `laravelimage.Response(img, format, quality)` / `laravelimage.IntoResponse` / `laravelimage.NewResponseFactory` |
| `vendor:publish` / `config/intervention-image.php` | `laravelimage.New(...)` callbacks and `IMAGE_*` env vars |

## Deliberate differences from PHP

Every `diverged` ability in [`parity.toml`](../parity.toml) falls into one of these categories:

- **Laravel wiring and configuration (`laravel.publish-config`, `laravel.legacy-config`, `laravel.driver`, `laravel.service-provider.*`, `laravel.facade.binding`, `laravel.facade.decode`):** Register `laravelimage.New(...)` in `laravel.Options.Packages` instead of publishing PHP config files or falling back to legacy `config/image.php`. One immutable service per application holds `Config` and `*image.Manager`; callers pass `ctx` to `laravelimage.*` helpers and use `laravelimage.Response` instead of a dynamic response macro. Inputs use explicit typed read functions rather than probing a dynamic decoder list.
- **Fixed pure-Go engine (`manager.new`, `manager.with-driver`, `manager.gd`, `manager.imagick`, `manager.driver`, `image.new`, `image.driver`, `image.core`, `image.modify`, `image.analyze`):** There is no GD/Imagick driver switching, native PHP driver handle, or PHP modifier/analyzer plugin hook. Construct images via `*image.Manager` and call `ToNRGBA()` when you need a `*stdimage.NRGBA` copy.
- **Resource budgets (`behavior.decode-limits`):** Inputs and transforms enforce `MaxInputBytes`, `MaxDimension`, `MaxPixels`, `MaxFrames`, metadata size caps, and resampling work limits before allocation.
- **Colorspace and text (`image.colorspace`, `image.set-colorspace`, `image.text`):** Images use straight-alpha RGBA8 (`ColorspaceRGB`). ICC profiles pass through as opaque bytes without color conversion. The core does not bundle a TrueType/FreeType font renderer.
- **Unbundled native codecs (`image.to-avif`, `image.to-heic`, `image.to-jpeg2000`, `image.to-jp2`):** JPEG, PNG, GIF, WebP, BMP, and TIFF are supported in pure Go without cgo. AVIF, HEIC, and JPEG 2000 return `image.ErrUnsupported`.
- **Encoding options and output bytes (`image.encode-by-*`, `image.save`, `behavior.binary-output`):** `EncodeByMediaType`, `EncodeByExtension`, and `EncodeByPath` require an explicit supported value and accept numeric quality only. `Save` always requires an explicit destination path. Encoded bytes, compression ratios, and GIF palette rounding differ from GD/Imagick.
- **Animation and frame iteration (`image.get-iterator`, `behavior.animation-formats`):** GIF retains multi-frame animations. Animated WebP preflight validates the structure and dimensions across every frame and decodes frame 0’s pixels. Frame count, delays, and per-frame colors are read via `FrameCount`, `FrameDelay`, and `PickColors` rather than a PHP iterator.
- **Metadata (`options.metadata-strip`, `image.exif`, `image.set-exif`):** EXIF orientation is read and applied automatically unless `AutoOrientation` is `false`. Encoders omit EXIF and XMP. JPEG, PNG, GIF, WebP, and BMP omit DPI metadata. JPEG, PNG, and WebP retain ICC profiles when `Strip` is `false`.
- **TIFF output (`image.to-tiff`, `image.to-tif`):** `ToTIFF` and `ToTIF` encode uncompressed RGBA8 TIFF with 72 DPI tags, up to 65,535 pixels per axis. The pinned PHP GD oracle throws `NotSupportedException` for TIFF output.
- **Trimming, sharpening and drawing (`image.trim`, `image.sharpen`, `image.draw-rectangle`):** `Trim` uses RGBA channel tolerance across all frames and retains a source pixel on uniform images, whereas PHP GD rejects animated trims and returns a transparent 1x1 canvas on uniform images. `Sharpen` uses `float64` 3x3 convolution with amount clamped to `0..100`, whereas PHP GD uses `float32` convolution and unclamped amounts. `DrawRectangle` fills the half-open rectangle `[x, x+w) × [y, y+h)`. PHP GD includes the far edges. Check `DrawLine`, `DrawRectangle`, `DrawEllipse`, `DrawCircle`, `DrawPolygon`, and `DrawBezier` for `image.ErrLimitExceeded`. They enforce a work budget, with at most 4,096 polygon points and exactly three or four Bézier control points.
- **Raster edge behaviors (`behavior.rotate-oblique`, `behavior.blur-cap`, `behavior.place-alpha`, `behavior.color-formats`):** Oblique `Rotate` uses nearest-neighbor sampling on the full geometric bounding box. `Blur` is capped at 32 passes. `Place` alpha-composites partial opacity cleanly without an opaque intermediate layer. `ParseColor` accepts 3/4/6/8-digit hex strings (with or without `#`) and `"transparent"`.
- **Debug and encoded wrappers (`image.debug`, `encoded.new`, `encoded.debug`, `encoded.to-file-pointer`, `encoded.from-path`):** `Image.String` reports dimensions, frame count, and format. Encoders construct `*EncodedImage` and expose `Bytes`/`String`; wrap `encoded.Bytes()` in `bytes.NewReader` if you need an `io.Reader`, and use `Manager.ReadPath` to read files.
