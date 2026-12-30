# Threat model

The core accepts raster uploads in application processes. Untrusted inputs include byte slices, streams, base64, data URIs and geometry parameters. Applications choose the resource limits and the local paths they expose.

## Input and allocation boundaries

The manager checks the input byte budget before format detection. Streams read at most one byte past that budget. Base64 checks its encoded length ahead of decoding and applies the same byte budget to the decoded result. Data URI parsing looks for the header delimiter within 128 bytes. Dispatch uses a fixed set of raster signatures. SVG, including common XML declarations, comments and doctypes, receives a dedicated error. AVIF, HEIC and JPEG 2000 signatures are recognized without invoking a codec.

All enabled codecs are Go implementations. The manager validates their allocation-driving headers before invoking them.

| Format | Preflight |
| --- | --- |
| JPEG | Walk markers and entropy boundaries. Check frame dimensions, sampling factors and scan components. Cap application and comment metadata, 64 scans, and total padded scan pixels at the greater of 65,536 and 16 times the configured pixel limit. |
| PNG | Require an initial, 13-byte IHDR and validate dimensions and chunk boundaries through IEND. Limit to 4,096 chunks, check metadata CRCs, cap EXIF and text, and limit inflated iCCP output to 4 MiB. |
| GIF | Check the logical canvas, frame rectangles, color tables and sub-block boundaries. Bound animation by frame count and aggregate canvas pixels. Still-only mode stops after the first image block. |
| WebP | Require an exact RIFF length and complete padded chunks. Check canvas, frame and embedded bitstream dimensions. Validate every animated frame and count full canvas pixels against the aggregate budget. Decode only the first frame from a synthesized still container. |
| BMP | Read dimensions from the DIB header using widened signed arithmetic for top-down heights. Bound the canvas before invoking the decoder. |
| TIFF | Check byte order and the first IFD offset and entry count, reject duplicate tags, bound external field ranges, and validate dimensions and strip or tile references. Cap block count at 65,536 and padded block pixels at the greater of 65,536 and four times the pixel budget. Use tiles when TileWidth is nonzero. A missing or zero RowsPerStrip means one full-height strip. Require single SHORT or LONG dimension fields. Limit decoded bytes per block to 16 times the pixel budget. The decoder may reserve additional capacity as its scratch buffer grows. Charge every block reference against the smaller of the configured byte limit and twice input length plus 4 KiB. |

`golang.org/x/image/webp` decodes untrusted WebP. The VP8L path checks that Huffman group indices are below 2,600 for both VP8L images and VP8L-compressed ALPH. Compact binary Huffman trees use eight bytes per node and avoid flat lookup table doubling. `github.com/kolesa-team/go-webp/v2/encoder` operates on trusted raster buffers only.

EXIF interpretation stops at the first directory. Only a valid scalar orientation is used. Raw ICC profiles are bounded opaque bytes with a 4 MiB cap and separate allowances for JPEG fragment framing and PNG compression overhead. JPEG ICC fragments require a consistent count and a complete set of uniquely indexed fragments. WebP caps cumulative ICC, EXIF and XMP data at the smaller of 4 MiB and the input length. Encoders omit EXIF and XMP. JPEG, PNG and WebP may retain ICC unless Strip is enabled.

## Transforms and paths

Geometry is checked across all frames before a transform mutates them. Two-pass area resampling caps intermediate storage at the smaller of the configured pixel limit and 128 MiB of four-channel float64 samples. Its sample-visit estimate is capped at four times the configured pixel budget across all frames. Blur uses at most 32 fixed-size passes. Drawing bounds polygons to 4,096 points and Bézier curves to 1,024 segments. It checks aggregate clipped drawing work against four times the configured pixel budget across all frames before allocating stroke masks or mutating pixels.

On supported Unix systems, ReadFileNoFollow opens the final component with O_NOFOLLOW and O_NONBLOCK and checks the opened descriptor for a regular file. It accepts traversable parent components, including symlinks. The portable fallback checks the final component with Lstat before opening and has a check-to-open race. ReadPath follows normal OS path rules. Applications are responsible for path authorization and ancestor confinement.

## Verification and residual risks

Go fuzz targets exercise decoder dispatch including text wrappers, each raster preflight, EXIF parsing, and transform and re-encode paths under tight limits. Successful decodes must satisfy the configured dimension, pixel and frame invariants. Regression tests cover oversized headers, bounded inflation, metadata and animation handling, and rejected transforms leaving frames unchanged.

The budgets constrain individual inputs and transform work. Codecs can hold scratch buffers, and operations can hold old and new buffers at the same time. Applications should budget concurrent requests separately and apply their own HTTP limits and timeouts. Mutable Image values require caller synchronization. Applications serving original uploads are responsible for their response headers and handling active content.
