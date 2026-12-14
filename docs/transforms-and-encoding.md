# Transforms and encoding

Resize, crop, orient, filter, draw on and encode raster images across single frames and animated GIFs using straight-alpha RGBA8 pixels.

## Reading inputs

Each input source has an explicit method on `*image.Manager` (and a default-options package helper):

| Method | Input | Notes |
| --- | --- | --- |
| `Read(data)` | `[]byte` | Enforces `MaxInputBytes`, rejects SVG (`ErrSVG`), validates headers before decode. |
| `ReadStream(r)` | `io.Reader` | Reads at most `MaxInputBytes + 1` bytes so unbounded streams fail closed. |
| `ReadPath(path)` | local path | Opens the file and delegates to `ReadStream`. Never fetches URLs. |
| `ReadFileNoFollow(path)` | local regular file | Rejects a final-component symlink on Unix (`O_NOFOLLOW`) and checks regular file mode. |
| `ReadBase64(text)` | standard base64 | Rejects oversized base64 strings before allocating the decoded buffer. |
| `ReadDataURI(uri)` | `data:image/...;base64,...` | Rejects `data:image/svg+xml` with `ErrSVG` before base64 decoding. |

## Resizing, cropping and framing

Pass `image.Auto` (`-1`) to omit an axis in `Resize`, `ResizeDown`, `Scale`, and `ScaleDown`. Passing `0` or any negative value other than `image.Auto` returns `image.ErrInvalidGeometry`, preventing untrusted zero dimensions from silently turning into omitted axes.

- `Resize(w, h)` and `ResizeDown(w, h)`: change each axis independently; `ResizeDown` never enlarges.
- `Scale(w, h)` and `ScaleDown(w, h)`: preserve aspect ratio within the target box.
- `Cover(w, h, anchor)` and `CoverDown(w, h, anchor)`: crop to the target aspect ratio around `anchor`, then resize.
- `Crop(w, h, offsetX, offsetY, bg, anchor)`: extract an anchored rectangle, filling areas outside the source with `bg`.
- `Pad(w, h, bg, anchor)` and `Contain(w, h, bg, anchor)`: fit onto a `w x h` canvas filled with `bg`; `Pad` never enlarges.
- `ResizeCanvas(w, h, bg, anchor)` and `ResizeCanvasRelative(deltaW, deltaH, bg, anchor)`: crop or extend the canvas without resampling.
- `Trim(tolerance)`: remove border pixels within `tolerance` (`0..100`) of the top-left pixel, retaining at least `1x1`.

Resampling uses a two-pass separable premultiplied-alpha area filter so transparent RGB values do not bleed into opaque neighbors. Every geometry operation checks limits across all frames before mutating any frame.

## Orientation and rotation

- `Flip()` mirrors top to bottom; `Flop()` mirrors left to right.
- `Rotate(degrees, bg)` rotates counterclockwise. Multiples of 90 degrees use exact pixel transpositions; oblique angles compute the full geometric bounding box with nearest-neighbor sampling and fill uncovered corners with `bg`. Non-finite angles return `ErrInvalidGeometry`.
- `Orient()` applies EXIF orientation once (values 1–8) and resets stored orientation to `OrientationNormal`. By default `Options.AutoOrientation` is `true`, so `Read` calls `Orient()` automatically.

## Color adjustments, filters and compositing

- `Greyscale()` converts RGB to luminance while preserving alpha.
- `Invert()` inverts RGB channels while preserving alpha.
- `Brightness(level)` and `Contrast(level)` clamp `level` to `-100..100`.
- `Gamma(gamma)` applies per-channel gamma correction; non-positive or non-finite values return `ErrInvalidGeometry`.
- `Colorize(r, g, b)` shifts each RGB channel by `-100..100` percent.
- `Blur(passes)` repeats a 3x3 Gaussian filter, capped at 32 passes.
- `Sharpen(amount)` applies the GD 3x3 sharpening kernel on RGB while preserving alpha (`0..100`).
- `Pixelate(size)` averages `size x size` blocks (`size <= 0` returns `ErrInvalidGeometry`).
- `ReduceColors(limit, bg...)` quantizes each frame to `1..256` colors using median-cut quantization, optionally blending over `bg` first.
- `Fill(color)` blends `color` over every pixel; `FillRegion(color, x, y)` flood-fills 4-connected matching pixels.
- `BlendTransparency(bg...)` composites frames over `bg` (or `BlendingColor()` if omitted).
- `Place(watermark, anchor, offsetX, offsetY, opacity)` alpha-composites frame 0 of `watermark` with `opacity` clamped to `0..100`.

## Drawing primitives

Drawing methods clip to the canvas and alpha-blend onto every frame.

- `DrawPixel(x, y, color)`
- `DrawLine(x1, y1, x2, y2, color, width)`
- `DrawRectangle(x, y, w, h, fill, borderColor, borderWidth)` paints the half-open area `[x, x+w) × [y, y+h)`.
- `DrawEllipse(cx, cy, w, h, fill, borderColor, borderWidth)`
- `DrawCircle(cx, cy, radius, fill, borderColor, borderWidth)`
- `DrawPolygon(points, fill, borderColor, borderWidth)`
- `DrawBezier(points, color, width)` (quadratic 3-point or cubic 4-point curve)

Shapes and strokes return `ErrLimitExceeded` before painting any frame if the estimated work exceeds `4 * MaxPixels / FrameCount()`. The estimate charges clipped shape pixels, polygon scanline and fill work, and every clipped stroke segment. `DrawPolygon` accepts up to 4,096 points. `DrawBezier` uses up to 1,024 segments. `DrawPixel` returns the image.

## Animations and metadata

- GIF animations retain frames and loop count (`Loops`, `SetLoops`). Encoding rounds frame delays down to 10 ms units. A single-frame GIF stores no loop extension, so `Loops() == -1` after reading it back, including after slicing an animation to one frame.
- `Animate(frames, loops)` builds a multi-frame GIF-compatible image from existing images, checking dimension uniformity and `MaxFrames`/`MaxPixels`.
- `RemoveAnimation(index)` keeps a single frame; `SliceAnimation(offset, length)` retains a contiguous frame slice.
- `Clone()` makes an independent deep copy of frames, delays, and ICC profile; `ToNRGBA()` returns a copy of frame 0 as `*stdimage.NRGBA`.
- `Profile()`, `SetProfile(icc)`, and `RemoveProfile()` manage the raw ICC profile (capped at 4 MiB).
- `Resolution()` and `SetResolution(x, y)` manage in-memory DPI (default `300x300`).

## Encoding formats

| Method | Format | MIME type | Quality behavior |
| --- | --- | --- | --- |
| `ToJPEG(quality...)` / `ToJPG(quality...)` | `FormatJPEG` | `image/jpeg` | `0` (`DefaultQuality`) uses `75`; clamped to `1..100`. Blends alpha over `BlendingColor`. |
| `ToPNG()` | `FormatPNG` | `image/png` | Lossless straight-alpha RGBA8. |
| `ToGIF()` | `FormatGIF` | `image/gif` | Palette-quantized; preserves multi-frame delays and loop count. |
| `ToWebP(quality...)` | `FormatWebP` | `image/webp` | `0` uses lossy `75`; `1..99` encodes lossy VP8; `100` encodes lossless VP8L. |
| `ToBMP()` / `ToBitmap()` | `FormatBMP` | `image/bmp` | Opaque RGB bitmap. |
| `ToTIFF()` / `ToTIF()` | `FormatTIFF` | `image/tiff` | Uncompressed RGBA8 TIFF with 72 DPI tags. Dimensions above 65,535 pixels per axis return `ErrLimitExceeded`. |
| `EncodeAuto(quality)` | source or JPEG | varies | Preserves `SourceFormat()` or falls back to JPEG for canvases created with `Create`. |
| `EncodeByMediaType` / `EncodeByExtension` / `EncodeByPath` | parsed | varies | Explicit MIME type, extension, or filename extension; unrecognized values return `ErrUnsupportedInput`. |

`ToAVIF`, `ToHEIC`, `ToJPEG2000`, and `ToJP2` return `ErrUnsupported`. `Save(path, quality)` requires an explicit destination path and never overwrites an input file by default.
