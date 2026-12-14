# Laravel integration

Register `laravelimage` in Laravel for Go v0.3.0 to configure a per-application image manager from environment variables or code and return HTTP image responses.

## Registering the package

Add `laravelimage.New` to `laravel.Options.Packages`:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelimage.New(func(cfg *laravelimage.Config) {
			cfg.Options.MaxDimension = 2048
			cfg.Options.Strip = true
		}),
	},
})
```

Each application gets its own immutable config and `*image.Manager`, so one `*laravelimage.Package` value can be reused across parallel tests. Passing a zero-value `&laravelimage.Package{}` installs defaults and environment overrides.

## Environment variables

`Register` reads `IMAGE_*` environment variables via `app.Env()` first, then runs any `configure` callbacks in order, and validates the final configuration:

| Environment variable | Default | Go field (`cfg.Options.*`) |
| --- | --- | --- |
| `IMAGE_AUTO_ORIENTATION` | `true` | `AutoOrientation` |
| `IMAGE_DECODE_ANIMATION` | `true` | `DecodeAnimation` |
| `IMAGE_BLENDING_COLOR` | `#ffffff` | `BlendingColor` |
| `IMAGE_STRIP` | `false` | `Strip` |
| `IMAGE_MAX_DIMENSION` | `8192` | `MaxDimension` |
| `IMAGE_MAX_PIXELS` | `24000000` | `MaxPixels` |
| `IMAGE_MAX_FRAMES` | `512` | `MaxFrames` |
| `IMAGE_MAX_INPUT_BYTES` | `33554432` | `MaxInputBytes` |

Invalid environment values (such as a malformed color, non-boolean string, or non-positive resource limit) cause `Register` to return an error during application startup rather than falling back silently.

Example `.env` overrides for a public thumbnail service:

```dotenv
IMAGE_AUTO_ORIENTATION=true
IMAGE_DECODE_ANIMATION=false
IMAGE_BLENDING_COLOR=#ffffff
IMAGE_STRIP=true
IMAGE_MAX_DIMENSION=4096
IMAGE_MAX_PIXELS=12000000
IMAGE_MAX_FRAMES=60
IMAGE_MAX_INPUT_BYTES=10485760
```

## Accessing the manager and facade helpers

Resolve the application's configured manager or validated config from any request or application context:

- `laravelimage.From(ctx)` returns the registered `*image.Manager`.
- `laravelimage.ConfigFrom(ctx)` returns a copy of the validated `laravelimage.Config`.

Like `laravel.ServicesOf`, both panic if `ctx` does not carry an application with `laravelimage.Package` registered.

Convenience helpers forward directly to `From(ctx)`:

- `laravelimage.Create(ctx, width, height)`
- `laravelimage.Animate(ctx, frames, loops)`
- `laravelimage.Read(ctx, data)`
- `laravelimage.ReadPath(ctx, path)`
- `laravelimage.ReadFileNoFollow(ctx, path)`
- `laravelimage.ReadStream(ctx, r)`
- `laravelimage.ReadBase64(ctx, text)`
- `laravelimage.ReadDataURI(ctx, uri)`
- `laravelimage.ReadUpload(ctx, upload)` — reads a `*web.Upload` via `ReadFileNoFollow(upload.Path())` and returns `image.ErrUnsupportedInput` if `upload == nil`.

## Returning HTTP responses

Build `*web.Response` values directly from encoded or in-memory images:

- `laravelimage.IntoResponse(encoded)` returns a `200 OK` `*web.Response` with `Content-Type` set from `encoded.MediaType()` and `X-Content-Type-Options: nosniff`. Passing `nil` returns a `500 Internal Server Error` response instead of panicking.
- `laravelimage.Response(img, format, quality)` encodes `img` and wraps it with `IntoResponse`. Passing `format == ""` calls `img.EncodeAuto(quality)`, preserving `img.SourceFormat()` or defaulting to JPEG for newly created canvases.
- `laravelimage.NewResponseFactory(img, format, quality)` mirrors PHP's `ImageResponseFactory` with `Make()` and `Response()`.

```go
res, err := laravelimage.Response(img, image.FormatWebP, 85)
if err != nil {
	return web.Fail(err)
}
return res
```
