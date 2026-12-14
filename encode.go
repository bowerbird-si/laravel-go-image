package image

import (
	"bytes"
	"encoding/base64"
	"fmt"
	stdimage "image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kolesa-team/go-webp/v2/encoder"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

// EncodedImage is PHP's EncodedImage equivalent, e.g. png, err := img.ToPNG().
type EncodedImage struct {
	data   []byte
	format Format
}

// Bytes returns a copy of the binary data, like PHP EncodedImage::toString, e.g. png.Bytes().
func (e *EncodedImage) Bytes() []byte { return slices.Clone(e.data) }

// Size returns the byte count, like PHP EncodedImage::size, e.g. png.Size().
func (e *EncodedImage) Size() int { return len(e.data) }

// Format returns PHP EncodedImage's output format, e.g. png.Format() == FormatPNG.
func (e *EncodedImage) Format() Format { return e.format }

// MediaType returns the MIME type, like PHP EncodedImage::mediaType, e.g. png.MediaType().
func (e *EncodedImage) MediaType() string { return e.format.MediaType() }

// Mimetype returns the MIME type, like PHP EncodedImage::mimetype, e.g. png.Mimetype().
func (e *EncodedImage) Mimetype() string { return e.MediaType() }

// ToDataURI renders a base64 URI, like PHP EncodedImage::toDataUri, e.g. png.ToDataURI().
func (e *EncodedImage) ToDataURI() string {
	return "data:" + e.MediaType() + ";base64," + base64.StdEncoding.EncodeToString(e.data)
}

// String returns the raw binary string, like PHP EncodedImage::toString, e.g. png.String().
func (e *EncodedImage) String() string { return string(e.data) }

// Save writes the bytes, like PHP EncodedImage::save, e.g. png.Save("thumb.png").
func (e *EncodedImage) Save(path string) error { return os.WriteFile(path, e.data, 0666) }

func qualityValue(quality int) int {
	if quality == DefaultQuality {
		return 75
	}
	return clamp(quality, 1, 100)
}

// Encode chooses a codec, like PHP Image::encode, e.g. img.Encode(FormatJPEG, 85).
// Zero requests quality 75. Other values are clamped to 1–100. WebP at 100 is lossless.
func (i *Image) Encode(format Format, quality int) (*EncodedImage, error) {
	if len(i.frames) == 0 {
		return nil, ErrInvalidGeometry
	}
	var out bytes.Buffer
	var err error
	src := i.frames[0].buf
	quality = qualityValue(quality)
	switch format {
	case FormatJPEG:
		opaque := src
		if !src.Opaque() {
			opaque = raster(i.Width(), i.Height(), func(x, y int) Color {
				p := blendPixel(i.BlendingColor(), Color(src.NRGBAAt(x, y)))
				p.A = 255
				return p
			})
		}
		err = jpeg.Encode(&out, opaque, &jpeg.Options{Quality: quality})
	case FormatPNG:
		err = png.Encode(&out, src)
	case FormatGIF:
		err = i.encodeGIF(&out)
	case FormatWebP:
		var opts *encoder.Options
		if quality == 100 {
			opts, err = encoder.NewLosslessEncoderOptions(encoder.PresetDefault, 4)
		} else {
			opts, err = encoder.NewLossyEncoderOptions(encoder.PresetDefault, float32(quality))
		}
		if err == nil {
			opts.Exact = 1
			var enc *encoder.Encoder
			enc, err = encoder.NewEncoder(src, opts)
			if err == nil {
				defer enc.Release()
				err = enc.Encode(&out)
			}
		}
	case FormatBMP:
		opaque := src
		if !src.Opaque() {
			opaque = raster(i.Width(), i.Height(), func(x, y int) Color {
				c := Color(src.NRGBAAt(x, y))
				c.A = 255
				return c
			})
		}
		err = bmp.Encode(&out, opaque)
	case FormatTIFF:
		if i.Width() > 65535 || i.Height() > 65535 {
			return nil, ErrLimitExceeded
		}
		err = tiff.Encode(&out, src, nil)
	default:
		if format.MediaType() == "" {
			return nil, ErrUnsupportedInput
		}
		return nil, fmt.Errorf("%w: %s encoding", ErrUnsupported, format)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: encode %s: %w", ErrCodec, format, err)
	}
	data := out.Bytes()
	if !i.options.Strip && len(i.profile) != 0 {
		switch format {
		case FormatJPEG:
			data, err = injectJPEGICC(data, i.profile)
		case FormatPNG:
			data, err = injectPNGICC(data, i.profile)
		case FormatWebP:
			data, err = injectWebPICC(data, i.profile, i.Width(), i.Height())
		}
		if err != nil {
			return nil, err
		}
	}
	return &EncodedImage{data: data, format: format}, nil
}

func (i *Image) encodeGIF(out *bytes.Buffer) error {
	w, h := i.Dimensions()
	if w > 65535 || h > 65535 {
		return ErrLimitExceeded
	}
	animation := gif.GIF{
		Config:    stdimage.Config{Width: w, Height: h},
		Image:     make([]*stdimage.Paletted, len(i.frames)),
		Delay:     make([]int, len(i.frames)),
		Disposal:  make([]byte, len(i.frames)),
		LoopCount: i.loops,
	}
	normalize := func(c Color) Color {
		if c.A < 128 {
			return Color{}
		}
		c.A = 255
		return c
	}
	for n, f := range i.frames {
		palette := paletteFor(f.buf, 256, normalize, true)
		paletted := stdimage.NewPaletted(f.buf.Rect, palette.palette)
		for y := range h {
			for x := range w {
				c := normalize(Color(f.buf.NRGBAAt(x, y)))
				paletted.SetColorIndex(x, y, palette.index(c))
			}
		}
		animation.Image[n] = paletted
		animation.Delay[n] = int(min(f.delay/(10*time.Millisecond), 65535))
		animation.Disposal[n] = gif.DisposalBackground
	}
	return gif.EncodeAll(out, &animation)
}

// EncodeAuto uses PHP's AutoEncoder semantics, e.g. img.EncodeAuto(DefaultQuality).
// A canvas without an origin uses JPEG.
func (i *Image) EncodeAuto(quality int) (*EncodedImage, error) {
	format := i.source
	if format == "" {
		format = FormatJPEG
	}
	return i.Encode(format, quality)
}

// EncodeByMediaType is PHP Image::encodeByMediaType, e.g. img.EncodeByMediaType("image/png", 0).
func (i *Image) EncodeByMediaType(mime string, quality int) (*EncodedImage, error) {
	f, ok := ParseFormat(mime)
	if !ok || !strings.HasPrefix(strings.ToLower(mime), "image/") {
		return nil, ErrUnsupportedInput
	}
	return i.Encode(f, quality)
}

// EncodeByExtension is PHP Image::encodeByExtension, e.g. img.EncodeByExtension(".jpg", 85).
func (i *Image) EncodeByExtension(ext string, quality int) (*EncodedImage, error) {
	f, ok := ParseFormat(ext)
	if !ok || strings.ContainsAny(ext, "/\\") {
		return nil, ErrUnsupportedInput
	}
	return i.Encode(f, quality)
}

// EncodeByPath chooses a codec from a filename, like PHP Image::encodeByPath, e.g. img.EncodeByPath("thumb.png", 0).
func (i *Image) EncodeByPath(path string, quality int) (*EncodedImage, error) {
	return i.EncodeByExtension(filepath.Ext(path), quality)
}

// Save encodes by file extension and writes, like PHP Image::save, e.g. img.Save("thumb.png", 0).
func (i *Image) Save(path string, quality int) error {
	encoded, err := i.EncodeByPath(path, quality)
	if err != nil {
		return err
	}
	return encoded.Save(path)
}

func requestedQuality(quality []int) int {
	if len(quality) == 0 {
		return DefaultQuality
	}
	return quality[0]
}

// ToJPEG is PHP Image::toJpeg, e.g. img.ToJPEG(85).
func (i *Image) ToJPEG(quality ...int) (*EncodedImage, error) {
	return i.Encode(FormatJPEG, requestedQuality(quality))
}

// ToJPG is PHP Image::toJpg, e.g. img.ToJPG(85).
func (i *Image) ToJPG(quality ...int) (*EncodedImage, error) { return i.ToJPEG(quality...) }

// ToPNG is PHP Image::toPng, e.g. img.ToPNG().
func (i *Image) ToPNG() (*EncodedImage, error) { return i.Encode(FormatPNG, DefaultQuality) }

// ToGIF is PHP Image::toGif, e.g. img.ToGIF().
func (i *Image) ToGIF() (*EncodedImage, error) { return i.Encode(FormatGIF, DefaultQuality) }

// ToWebP is PHP Image::toWebp, e.g. img.ToWebP(100).
func (i *Image) ToWebP(quality ...int) (*EncodedImage, error) {
	return i.Encode(FormatWebP, requestedQuality(quality))
}

// ToBMP is PHP Image::toBmp, e.g. img.ToBMP().
func (i *Image) ToBMP() (*EncodedImage, error) { return i.Encode(FormatBMP, DefaultQuality) }

// ToBitmap is PHP Image::toBitmap, e.g. img.ToBitmap().
func (i *Image) ToBitmap() (*EncodedImage, error) { return i.ToBMP() }

// ToTIFF is PHP Image::toTiff, e.g. img.ToTIFF().
func (i *Image) ToTIFF() (*EncodedImage, error) { return i.Encode(FormatTIFF, DefaultQuality) }

// ToTIF is PHP Image::toTif, e.g. img.ToTIF().
func (i *Image) ToTIF() (*EncodedImage, error) { return i.ToTIFF() }

// ToAVIF is PHP Image::toAvif; e.g. img.ToAVIF() returns ErrUnsupported.
func (i *Image) ToAVIF(quality ...int) (*EncodedImage, error) {
	return i.Encode(FormatAVIF, requestedQuality(quality))
}

// ToHEIC is PHP Image::toHeic; e.g. img.ToHEIC() returns ErrUnsupported.
func (i *Image) ToHEIC(quality ...int) (*EncodedImage, error) {
	return i.Encode(FormatHEIC, requestedQuality(quality))
}

// ToJPEG2000 is PHP Image::toJpeg2000; e.g. img.ToJPEG2000() returns ErrUnsupported.
func (i *Image) ToJPEG2000(quality ...int) (*EncodedImage, error) {
	return i.Encode(FormatJP2, requestedQuality(quality))
}

// ToJP2 is PHP Image::toJp2; e.g. img.ToJP2() returns ErrUnsupported.
func (i *Image) ToJP2(quality ...int) (*EncodedImage, error) { return i.ToJPEG2000(quality...) }
