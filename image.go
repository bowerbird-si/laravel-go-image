package image

import (
	"fmt"
	stdimage "image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"time"
)

// Version is a fixed version string kept for compatibility.
//
// Deprecated: read the module version from [runtime/debug.ReadBuildInfo] instead.
const Version = "0.4.0"

type frame struct {
	buf   *stdimage.NRGBA
	delay time.Duration
}

// Image is the mutable raster counterpart of PHP's ImageInterface, e.g. Create(24, 16).
// Create, Animate and the Read functions construct valid images.
type Image struct {
	frames      []frame
	options     Options
	source      Format
	loops       int
	orientation Orientation
	profile     []byte
	resolution  Resolution
}

func newImage(frames []frame, opts Options, source Format) *Image {
	return &Image{
		frames: frames, options: opts, source: source,
		orientation: OrientationNormal, resolution: Resolution{300, 300},
	}
}

// Width returns PHP Image::width, e.g. img.Width().
func (i *Image) Width() int {
	if len(i.frames) == 0 {
		return 0
	}
	return i.frames[0].buf.Rect.Dx()
}

// Height returns PHP Image::height, e.g. img.Height().
func (i *Image) Height() int {
	if len(i.frames) == 0 {
		return 0
	}
	return i.frames[0].buf.Rect.Dy()
}

// Dimensions returns PHP Image::size, e.g. w, h := img.Dimensions().
func (i *Image) Dimensions() (int, int) { return i.Width(), i.Height() }

// AspectRatio returns PHP Image::size()->aspectRatio, e.g. img.AspectRatio().
func (i *Image) AspectRatio() float64 { return float64(i.Width()) / float64(i.Height()) }

// SourceFormat reports PHP Image::origin's format or an empty format for a new canvas.
func (i *Image) SourceFormat() Format { return i.source }

// SetOrigin sets PHP Image::setOrigin's format, e.g. img.SetOrigin(FormatPNG).
func (i *Image) SetOrigin(format Format) *Image {
	i.source = format
	return i
}

// PickColor returns PHP Image::pickColor on the first frame, e.g. c, ok := img.PickColor(2, 4).
func (i *Image) PickColor(x, y int) (Color, bool) {
	p := stdimage.Pt(x, y)
	if len(i.frames) == 0 || !p.In(i.frames[0].buf.Bounds()) {
		return Color{}, false
	}
	return Color(i.frames[0].buf.NRGBAAt(x, y)), true
}

// PickColors returns PHP Image::pickColors at a coordinate across all frames,
// e.g. img.PickColors(2, 4). An out-of-bounds coordinate returns nil.
func (i *Image) PickColors(x, y int) []Color {
	if _, ok := i.PickColor(x, y); !ok {
		return nil
	}
	out := make([]Color, len(i.frames))
	for n, f := range i.frames {
		out[n] = Color(f.buf.NRGBAAt(x, y))
	}
	return out
}

// IsAnimated is PHP Image::isAnimated, e.g. img.IsAnimated().
func (i *Image) IsAnimated() bool { return len(i.frames) > 1 }

// FrameCount returns the number of frames in PHP Image's iterator, e.g. img.FrameCount().
func (i *Image) FrameCount() int { return len(i.frames) }

// FrameDelay returns the duration corresponding to PHP Frame::delay, e.g. img.FrameDelay(0).
func (i *Image) FrameDelay(index int) (time.Duration, bool) {
	if index < 0 || index >= len(i.frames) {
		return 0, false
	}
	return i.frames[index].delay, true
}

// FrameDelayMS returns PHP Frame::delay in milliseconds, e.g. img.FrameDelayMS(0).
func (i *Image) FrameDelayMS(index int) (float64, bool) {
	delay, ok := i.FrameDelay(index)
	return float64(delay) / float64(time.Millisecond), ok
}

// Loops returns PHP Image::loops using GIF conventions, e.g. zero means loop indefinitely.
func (i *Image) Loops() int { return i.loops }

// SetLoops sets PHP Image::setLoops using GIF conventions, e.g. img.SetLoops(0).
// Positive counts specify additional plays and -1 requests a single play.
func (i *Image) SetLoops(loops int) *Image {
	i.loops = clamp(loops, -1, 65535)
	return i
}

// RemoveAnimation keeps the selected frame, like PHP Image::removeAnimation(0).
func (i *Image) RemoveAnimation(index int) error {
	if _, ok := i.FrameDelay(index); !ok {
		return ErrInvalidGeometry
	}
	i.frames = []frame{{buf: i.frames[index].buf}}
	i.loops = 0
	return nil
}

// SliceAnimation retains a frame range, like PHP Image::sliceAnimation(1, 2).
func (i *Image) SliceAnimation(offset, length int) error {
	if offset < 0 || offset >= len(i.frames) || length <= 0 {
		return ErrInvalidGeometry
	}
	i.frames = slices.Clone(i.frames[offset : offset+min(length, len(i.frames)-offset)])
	return nil
}

// BlendingColor returns PHP Image::blendingColor, e.g. img.BlendingColor().
func (i *Image) BlendingColor() Color { return i.options.BlendingColor }

// SetBlendingColor sets PHP Image::setBlendingColor, e.g. img.SetBlendingColor(ColorWhite).
func (i *Image) SetBlendingColor(c Color) *Image {
	i.options.BlendingColor = c
	return i
}

// BlendTransparency composites frames over a background, like PHP Image::blendTransparency.
// For example, img.BlendTransparency(ColorWhite). With no argument it uses BlendingColor.
func (i *Image) BlendTransparency(bg ...Color) *Image {
	background := i.BlendingColor()
	if len(bg) != 0 {
		background = bg[0]
	}
	return i.pixels(func(p Color) Color { return blendPixel(background, p) })
}

// Profile returns a copy of PHP Image::profile's ICC payload, e.g. img.Profile().
func (i *Image) Profile() []byte { return slices.Clone(i.profile) }

// SetProfile sets PHP Image::setProfile's ICC payload, e.g. img.SetProfile(icc).
func (i *Image) SetProfile(profile []byte) error {
	if len(profile) > metadataCap {
		return ErrLimitExceeded
	}
	i.profile = slices.Clone(profile)
	return nil
}

// RemoveProfile removes the ICC payload, like PHP Image::removeProfile, e.g. img.RemoveProfile().
func (i *Image) RemoveProfile() *Image {
	i.profile = nil
	return i
}

// Resolution returns PHP Image::resolution in DPI, e.g. img.Resolution().X.
func (i *Image) Resolution() Resolution { return i.resolution }

// SetResolution sets PHP Image::setResolution's DPI, e.g. img.SetResolution(72, 72).
func (i *Image) SetResolution(x, y float64) error {
	if x <= 0 || y <= 0 || !finite(x) || !finite(y) {
		return ErrInvalidGeometry
	}
	i.resolution = Resolution{x, y}
	return nil
}

// Colorspace returns PHP Image::colorspace's equivalent, e.g. img.Colorspace() == ColorspaceRGB.
func (i *Image) Colorspace() Colorspace { return ColorspaceRGB }

// Clone copies all frames and metadata, like cloning a PHP Image, e.g. img.Clone().
func (i *Image) Clone() *Image {
	out := *i
	out.frames = slices.Clone(i.frames)
	for n := range out.frames {
		out.frames[n].buf = copyNRGBA(i.frames[n].buf)
	}
	out.profile = i.Profile()
	return &out
}

// ToNRGBA returns an independent first-frame raster, like PHP Image::core's raster access.
func (i *Image) ToNRGBA() *stdimage.NRGBA {
	if len(i.frames) == 0 {
		return nil
	}
	return copyNRGBA(i.frames[0].buf)
}

// String returns a debug description, e.g. "Image(24x16, 1 frames, png)".
func (i *Image) String() string {
	return fmt.Sprintf("Image(%dx%d, %d frames, %s)", i.Width(), i.Height(), i.FrameCount(), i.SourceFormat())
}

func clamp(n, low, high int) int { return min(high, max(low, n)) }
func finite(v float64) bool      { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func copyNRGBA(src *stdimage.NRGBA) *stdimage.NRGBA {
	dst := stdimage.NewNRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	return dst
}

func raster(w, h int, sample func(x, y int) Color) *stdimage.NRGBA {
	dst := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			dst.SetNRGBA(x, y, color.NRGBA(sample(x, y)))
		}
	}
	return dst
}

func canvas(w, h int, bg Color) *stdimage.NRGBA {
	dst := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), stdimage.NewUniform(color.NRGBA(bg)), stdimage.Point{}, draw.Src)
	return dst
}

func (i *Image) check(w, h int) error { return i.options.check(w, h, len(i.frames)) }

func (i *Image) transform(fn func(*stdimage.NRGBA) *stdimage.NRGBA) *Image {
	for n, f := range i.frames {
		i.frames[n].buf = fn(f.buf)
	}
	return i
}

func (i *Image) pixels(fn func(Color) Color) *Image {
	for _, f := range i.frames {
		for n := 0; n < len(f.buf.Pix); n += 4 {
			p := f.buf.Pix[n : n+4]
			out := fn(Color{p[0], p[1], p[2], p[3]}).Channels()
			copy(p, out[:])
		}
	}
	return i
}
