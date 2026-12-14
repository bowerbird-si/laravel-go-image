# Migrating from PHP

This page lists each intervention/image-laravel call and its Go equivalent, for code moving from PHP.

| PHP | Go |
| --- | --- |
| `ServiceProvider::register` | Add `laravelimage.New()` to `laravel.Options.Packages` |
| `config('intervention-image')` | `laravelimage.ConfigFrom(ctx)` |
| `app('intervention.image')` | `laravelimage.From(ctx)` |
| `Image::createImage` | `laravelimage.Create` |
| `Image::decodeBinary` | `laravelimage.Read` |
| `Image::decodePath` | `laravelimage.ReadPath` |
| `Image::decodeStream` | `laravelimage.ReadStream` |
| `Image::decodeBase64` | `laravelimage.ReadBase64` |
| `Image::decodeDataUri` | `laravelimage.ReadDataURI` |
| `Image::decodeSplFileInfo` | `laravelimage.ReadFileNoFollow` for a path or `laravelimage.ReadUpload` for a `*web.Upload` |
| `Response::image` | `laravelimage.Response` |

Use the context from your Laravel request or `app.Context(ctx)` for facade calls.
The adapter reads `IMAGE_AUTO_ORIENTATION`, `IMAGE_DECODE_ANIMATION`, `IMAGE_BLENDING_COLOR`,
`IMAGE_STRIP`, `IMAGE_MAX_DIMENSION`, `IMAGE_MAX_PIXELS`, `IMAGE_MAX_FRAMES`, and
`IMAGE_MAX_INPUT_BYTES` at registration. Invalid values stop startup. Pass callbacks to
`laravelimage.New` to override validated environment settings.

The Go codec set retains GIF animation and reads the first frame of animated WebP. The image
manager always uses RGB with alpha. Check the README for differences in encoding, metadata, and
driver APIs. [Differences from PHP](https://github.com/bowerbird-si/laravel-go-image#differences-from-php)
