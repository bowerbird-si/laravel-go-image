package image

import (
	"math"
	"strings"
)

// Format corresponds to PHP's Intervention\Image\Format, e.g. FormatPNG.
type Format string

const (
	// FormatJPEG is PHP Format::JPEG, e.g. for photographic output.
	FormatJPEG Format = "jpeg"
	// FormatPNG is PHP Format::PNG, e.g. for lossless RGBA output.
	FormatPNG Format = "png"
	// FormatGIF is PHP Format::GIF, e.g. for animated output.
	FormatGIF Format = "gif"
	// FormatWebP is PHP Format::WEBP, e.g. for lossless output at quality 100.
	FormatWebP Format = "webp"
	// FormatBMP is PHP Format::BMP, e.g. for uncompressed RGB output.
	FormatBMP Format = "bmp"
	// FormatTIFF is PHP Format::TIFF, e.g. for TIFF output.
	FormatTIFF Format = "tiff"
	// FormatAVIF is PHP Format::AVIF, e.g. recognized in ParseFormat(".avif").
	FormatAVIF Format = "avif"
	// FormatHEIC is PHP Format::HEIC, e.g. recognized in ParseFormat(".heif").
	FormatHEIC Format = "heic"
	// FormatJP2 is PHP Format::JP2, e.g. recognized in ParseFormat(".j2k").
	FormatJP2 Format = "jp2"
)

// MediaType is PHP Format::mediaType, e.g. FormatPNG.MediaType() returns "image/png".
func (f Format) MediaType() string {
	switch f {
	case FormatJPEG, FormatPNG, FormatGIF, FormatWebP, FormatBMP, FormatTIFF, FormatAVIF, FormatHEIC, FormatJP2:
		return "image/" + string(f)
	}
	return ""
}

// Extension is PHP Format::extension, e.g. FormatJPEG.Extension() returns "jpg".
func (f Format) Extension() string {
	if f == FormatJPEG {
		return "jpg"
	}
	if f.MediaType() == "" {
		return ""
	}
	return string(f)
}

// ParseFormat corresponds to PHP Format::tryCreate, e.g. ParseFormat(".jpg").
func ParseFormat(name string) (Format, bool) {
	switch s := strings.ToLower(strings.TrimPrefix(name, ".")); s {
	case "jpg", "jpeg", "image/jpeg":
		return FormatJPEG, true
	case "bmp", "image/bmp", "image/x-ms-bmp":
		return FormatBMP, true
	case "tif", "tiff", "image/tiff":
		return FormatTIFF, true
	case "avif", "image/avif", "image/x-avif":
		return FormatAVIF, true
	case "heic", "heif", "image/heic", "image/heif":
		return FormatHEIC, true
	case "jp2", "j2k", "jpeg2000", "image/jp2":
		return FormatJP2, true
	default:
		switch f := Format(strings.TrimPrefix(s, "image/")); f {
		case FormatPNG, FormatGIF, FormatWebP:
			return f, true
		}
	}
	return "", false
}

// Alignment represents PHP's position argument, e.g. AlignBottomRight.
type Alignment int

const (
	// AlignCenter is PHP's "center" position and the default alignment.
	AlignCenter Alignment = iota
	// AlignTopLeft is PHP's "top-left" position.
	AlignTopLeft
	// AlignTop is PHP's "top" position.
	AlignTop
	// AlignTopRight is PHP's "top-right" position.
	AlignTopRight
	// AlignLeft is PHP's "left" position.
	AlignLeft
	// AlignRight is PHP's "right" position.
	AlignRight
	// AlignBottomLeft is PHP's "bottom-left" position.
	AlignBottomLeft
	// AlignBottom is PHP's "bottom" position.
	AlignBottom
	// AlignBottomRight is PHP's "bottom-right" position.
	AlignBottomRight
)

var alignments = [...]string{"center", "top-left", "top", "top-right", "left", "right", "bottom-left", "bottom", "bottom-right"}

// ParseAlignment converts a PHP position name to an alignment, e.g. ParseAlignment("top-left").
func ParseAlignment(s string) (Alignment, error) {
	for n, name := range alignments {
		if strings.EqualFold(s, name) {
			return Alignment(n), nil
		}
	}
	return AlignCenter, ErrInvalidGeometry
}

func (a Alignment) position(ow, oh, iw, ih, ox, oy int) (int, int) {
	axis := func(outer, inner, offset, side int) int {
		switch side {
		case 0:
			return offset
		case 2:
			return saturatingSub(outer-inner, offset)
		default:
			return saturatingAdd((outer/2+outer%2)-(inner/2+inner%2), offset)
		}
	}
	if a < AlignCenter || a > AlignBottomRight {
		a = AlignCenter
	}
	sides := [...]Point{{1, 1}, {0, 0}, {1, 0}, {2, 0}, {0, 1}, {2, 1}, {0, 2}, {1, 2}, {2, 2}}
	p := sides[a]
	return axis(ow, iw, ox, p.X), axis(oh, ih, oy, p.Y)
}

func saturatingAdd(a, b int) int {
	if b > 0 && a > math.MaxInt-b {
		return math.MaxInt
	}
	if b < 0 && a < math.MinInt-b {
		return math.MinInt
	}
	return a + b
}

func saturatingSub(a, b int) int {
	if b == math.MinInt {
		return saturatingAdd(saturatingAdd(a, math.MaxInt), 1)
	}
	return saturatingAdd(a, -b)
}

// Orientation is the EXIF operation used by PHP Image::orient, e.g. OrientationRotate90.
type Orientation uint8

const (
	// OrientationNormal leaves the raster unchanged (EXIF 1).
	OrientationNormal Orientation = iota + 1
	// OrientationMirrorHorizontal mirrors left to right (EXIF 2).
	OrientationMirrorHorizontal
	// OrientationRotate180 turns the raster by a half rotation (EXIF 3).
	OrientationRotate180
	// OrientationMirrorVertical mirrors top to bottom (EXIF 4).
	OrientationMirrorVertical
	// OrientationTranspose mirrors across the top-left diagonal (EXIF 5).
	OrientationTranspose
	// OrientationRotate90 turns the raster clockwise (EXIF 6).
	OrientationRotate90
	// OrientationTransverse mirrors across the top-right diagonal (EXIF 7).
	OrientationTransverse
	// OrientationRotate270 turns the raster counterclockwise (EXIF 8).
	OrientationRotate270
)

// Resolution is PHP Image::resolution in dots per inch, e.g. Resolution{300, 300}.
type Resolution struct{ X, Y float64 }

// Colorspace is PHP Image::colorspace, e.g. ColorspaceRGB.
type Colorspace string

// ColorspaceRGB is the RGB colorspace used by this raster engine.
const ColorspaceRGB Colorspace = "rgb"

// Point represents a PHP drawing coordinate, e.g. Point{2, 4}.
type Point struct{ X, Y int }

// Auto represents PHP's omitted resize or scale dimension, e.g. img.Resize(32, Auto).
const Auto = -1

// DefaultQuality requests PHP's default quality of 75, e.g. img.ToJPEG(DefaultQuality).
const DefaultQuality = 0
