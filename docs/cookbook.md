# Cookbook

Task-oriented, test-backed recipes for thumbnails, upload budgets, watermarks, animated GIFs, filters, drawing and Laravel for Go HTTP handlers.

Every recipe below is compiled and verified in [`laravelimage/cookbook_test.go`](../laravelimage/cookbook_test.go).

## 1. Resize an upload into a WebP thumbnail response

**Goal:** Decode uploaded bytes in a Laravel for Go handler, center-crop to `160x160`, encode as lossy WebP, and return an HTTP response with safe headers.

**Setup:** Register `laravelimage.New(...)` in `laravel.Options.Packages`.

```go
img, err := laravelimage.Read(ctx, uploadBytes)
if err != nil {
	return nil, err
}
if err := img.Cover(160, 160, image.AlignCenter); err != nil {
	return nil, err
}
return laravelimage.Response(img, image.FormatWebP, 85)
```

**How it works and pitfalls:** `Cover` crops to the `1:1` aspect ratio around `AlignCenter` before resampling, avoiding distortion. `laravelimage.Response` sets `Content-Type: image/webp` and `X-Content-Type-Options: nosniff`. Pass quality `100` to encode lossless VP8L instead of lossy VP8.

## 2. Enforce strict budgets and reject SVG on public avatar uploads

**Goal:** Restrict uploads to `1024x1024`, at most 1 million pixels, single-frame decoding, 2 MiB input size, and stripped ICC profiles, while mapping sentinel errors to clear application responses.

**Setup:** Build a dedicated `*image.Manager` or configure `laravelimage.New(...)`.

```go
opts := image.DefaultOptions()
opts.MaxDimension = 1024
opts.MaxPixels = 1_000_000
opts.MaxFrames = 1
opts.MaxInputBytes = 2 * 1024 * 1024
opts.DecodeAnimation = false
opts.Strip = true
manager := image.NewManager(opts)

img, err := manager.Read(payload)
switch {
case errors.Is(err, image.ErrSVG):
	// Return 422: SVG uploads are not accepted.
case errors.Is(err, image.ErrLimitExceeded):
	// Return 413/422: image exceeds dimension, pixel or size limits.
case errors.Is(err, image.ErrUnsupported), errors.Is(err, image.ErrUnsupportedInput):
	// Return 415/422: unsupported raster format.
case err != nil:
	// Return 422: malformed or corrupt image payload.
}
_ = img
```

**How it works and pitfalls:** Setting `DecodeAnimation = false` makes GIF preflight stop after frame 1 so multi-frame GIF uploads do not decode or allocate later frames. Always match with `errors.Is` because decoder errors wrap the sentinels.

## 3. Watermark a product photo and export JPEG with custom alpha blending

**Goal:** Composite a translucent stamp onto the bottom-right corner and encode a JPEG with a controlled background color for transparent regions.

**Setup:** Import `github.com/bowerbird-si/laravel-go-image`.

```go
base, err := image.Create(320, 200)
if err != nil {
	return nil, err
}
base.Fill(image.ColorRGBA(40, 80, 120, 200))

stamp, err := image.Create(48, 24)
if err != nil {
	return nil, err
}
stamp.Fill(image.ColorRGB(255, 220, 60))

base.Place(stamp, image.AlignBottomRight, 8, 8, 75)
base.SetBlendingColor(image.ColorRGB(245, 245, 245))

encoded, err := base.ToJPEG(88)
if err != nil {
	return nil, err
}
return encoded, nil
```

**How it works and pitfalls:** `Place` takes opacity in `0..100` and alpha-composites frame 0 of `stamp` onto every frame of `base`. Because JPEG has no alpha channel, `ToJPEG` blends transparent pixels over `BlendingColor()` (default `#ffffff`).

## 4. Build, resize and slice an animated GIF

**Goal:** Assemble a multi-frame animation from individual frames, scale it down proportionally, slice to a subrange, and encode it as a looping GIF.

**Setup:** Import `time` and `github.com/bowerbird-si/laravel-go-image`.

```go
f1, err := image.Create(64, 48)
if err != nil {
	return nil, err
}
f1.Fill(image.ColorRGB(220, 60, 60))

f2, err := image.Create(64, 48)
if err != nil {
	return nil, err
}
f2.Fill(image.ColorRGB(60, 180, 90))

f3, err := image.Create(64, 48)
if err != nil {
	return nil, err
}
f3.Fill(image.ColorRGB(60, 110, 220))

anim, err := image.Animate([]image.FrameInput{
	{Image: f1, Delay: 100 * time.Millisecond},
	{Image: f2, Delay: 150 * time.Millisecond},
	{Image: f3, Delay: 200 * time.Millisecond},
}, 0)
if err != nil {
	return nil, err
}
if err := anim.ScaleDown(32, image.Auto); err != nil {
	return nil, err
}
if err := anim.SliceAnimation(0, 2); err != nil {
	return nil, err
}
return anim.ToGIF()
```

**How it works and pitfalls:** `Animate` requires all input frames to have identical dimensions and enforces `MaxFrames` and `MaxPixels` (`width * height * frames`). GIF delays are stored in 10 ms units. Use `image.Auto` rather than `0` to omit an axis in `ScaleDown`.

## 5. Apply filters, quantize colors and trim borders

**Goal:** Trim uniform margins, adjust tone, reduce the palette for compact PNG output, and clone before destructive edits.

**Setup:** Import `github.com/bowerbird-si/laravel-go-image`.

```go
canvas, err := image.Create(40, 40)
if err != nil {
	return nil, err
}
canvas.Fill(image.ColorWhite)
if err := canvas.DrawRectangle(8, 8, 24, 24, image.ColorRGB(30, 100, 180), image.ColorBlack, 2); err != nil {
	return nil, err
}

preview := canvas.Clone()
preview.Trim(5)
preview.Brightness(10).Contrast(15).Sharpen(25)
if err := preview.ReduceColors(16); err != nil {
	return nil, err
}
return preview.ToPNG()
```

**How it works and pitfalls:** `Clone` deep-copies every frame and the ICC profile so mutations on `preview` leave `canvas` untouched. `Trim` removes border pixels within tolerance `0..100` of `(0, 0)` and always preserves at least `1x1`.

## 6. Draw vector primitives and export TIFF

**Goal:** Render shapes onto a canvas with bounds-safe drawing primitives and encode as uncompressed RGBA8 TIFF.

**Setup:** Import `github.com/bowerbird-si/laravel-go-image`.

```go
img, err := image.Create(80, 60)
if err != nil {
	return nil, err
}
img.Fill(image.ColorRGB(250, 250, 250))
if err := img.DrawCircle(24, 30, 14, image.ColorRGB(70, 130, 180), image.ColorBlack, 2); err != nil {
	return nil, err
}
if err := img.DrawPolygon([]image.Point{{X: 48, Y: 14}, {X: 72, Y: 30}, {X: 48, Y: 46}}, image.ColorRGB(220, 90, 60), image.ColorBlack, 1); err != nil {
	return nil, err
}
if err := img.DrawBezier([]image.Point{{X: 8, Y: 52}, {X: 40, Y: 36}, {X: 72, Y: 52}}, image.ColorRGB(30, 30, 30), 2); err != nil {
	return nil, err
}

return img.ToTIFF()
```

**How it works and pitfalls:** Drawing primitives clip coordinates to the canvas so out-of-bounds shapes never panic. `DrawBezier` accepts 3 points (quadratic) or 4 points (cubic).
