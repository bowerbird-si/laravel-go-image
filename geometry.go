package image

import (
	stdimage "image"
	"image/draw"
	"math"
)

// Crop extracts an anchored rectangle, like PHP Image::crop.
// For example, img.Crop(32, 24, 4, 2, ColorWhite, AlignTopLeft).
func (i *Image) Crop(w, h, offsetX, offsetY int, bg Color, anchor Alignment) error {
	if err := i.check(w, h); err != nil {
		return err
	}
	x, y := anchor.position(i.Width(), i.Height(), w, h, 0, 0)
	x, y = saturatingAdd(x, offsetX), saturatingAdd(y, offsetY)
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		dst := canvas(w, h, bg)
		copyAt(dst, f, saturatingSub(0, x), saturatingSub(0, y))
		return dst
	})
	return nil
}

// ResizeCanvas crops or extends without scaling, like PHP Image::resizeCanvas.
// For example, img.ResizeCanvas(32, 24, ColorWhite, AlignCenter).
func (i *Image) ResizeCanvas(w, h int, bg Color, anchor Alignment) error {
	if err := i.check(w, h); err != nil {
		return err
	}
	x, y := anchor.position(w, h, i.Width(), i.Height(), 0, 0)
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		dst := canvas(w, h, bg)
		copyAt(dst, f, x, y)
		return dst
	})
	return nil
}

// ResizeCanvasRelative adjusts canvas dimensions, like PHP Image::resizeCanvasRelative.
// For example, img.ResizeCanvasRelative(4, -2, ColorWhite, AlignCenter).
func (i *Image) ResizeCanvasRelative(deltaW, deltaH int, bg Color, anchor Alignment) error {
	return i.ResizeCanvas(saturatingAdd(i.Width(), deltaW), saturatingAdd(i.Height(), deltaH), bg, anchor)
}

func clippedStamp(dst, src *stdimage.NRGBA, x, y int) stdimage.Rectangle {
	return stdimage.Rect(x, y, saturatingAdd(x, src.Rect.Dx()), saturatingAdd(y, src.Rect.Dy())).Intersect(dst.Bounds())
}

func copyAt(dst, src *stdimage.NRGBA, x, y int) {
	rect := clippedStamp(dst, src, x, y)
	if !rect.Empty() {
		draw.Draw(dst, rect, src, rect.Min.Sub(stdimage.Pt(x, y)), draw.Src)
	}
}

// Trim removes border pixels similar to each frame's top-left corner, like PHP Image::trim.
// For example, img.Trim(10). The retained rectangle covers content in every frame.
func (i *Image) Trim(tolerance int) *Image {
	if len(i.frames) == 0 {
		return i
	}
	w, h := i.Dimensions()
	box := stdimage.Rectangle{}
	threshold := clamp(tolerance, 0, 100) * 255
	for _, f := range i.frames {
		corner := Color(f.buf.NRGBAAt(0, 0))
		for y := range h {
			for x := range w {
				c := Color(f.buf.NRGBAAt(x, y))
				if colorDifference(c, corner)*100 > threshold {
					box = box.Union(stdimage.Rect(x, y, x+1, y+1))
				}
			}
		}
	}
	if box.Empty() {
		box = stdimage.Rect(0, 0, 1, 1)
	}
	return i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		return resample(f, box.Dx(), box.Dy(), box)
	})
}

func colorDifference(a, b Color) int {
	ac, bc := a.Channels(), b.Channels()
	diff := 0
	for n := range ac {
		delta := int(ac[n]) - int(bc[n])
		diff = max(diff, delta, -delta)
	}
	return diff
}

// Flip mirrors top to bottom, like PHP Image::flip, e.g. img.Flip().
func (i *Image) Flip() *Image { return i.orientFrames(OrientationMirrorVertical) }

// Flop mirrors left to right, like PHP Image::flop, e.g. img.Flop().
func (i *Image) Flop() *Image { return i.orientFrames(OrientationMirrorHorizontal) }

// Rotate turns the raster counterclockwise, like PHP Image::rotate, e.g. img.Rotate(90, ColorWhite).
func (i *Image) Rotate(degrees float64, bg Color) error {
	if !finite(degrees) || i.FrameCount() == 0 {
		return ErrInvalidGeometry
	}
	degrees = math.Mod(degrees, 360)
	if degrees < 0 {
		degrees += 360
	}
	switch degrees {
	case 0, 360:
		return nil
	case 90:
		i.orientFrames(OrientationRotate270)
		return nil
	case 180:
		i.orientFrames(OrientationRotate180)
		return nil
	case 270:
		i.orientFrames(OrientationRotate90)
		return nil
	}
	sin, cos := math.Sincos(degrees * (math.Pi / 180))
	sw, sh := float64(i.Width()), float64(i.Height())
	w := int(math.Ceil(sw*math.Abs(cos) + sh*math.Abs(sin)))
	h := int(math.Ceil(sw*math.Abs(sin) + sh*math.Abs(cos)))
	if err := i.check(w, h); err != nil {
		return err
	}
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		return raster(w, h, func(x, y int) Color {
			dx, dy := float64(x)+0.5-float64(w)/2, float64(y)+0.5-float64(h)/2
			sx, sy := dx*cos-dy*sin+sw/2, dx*sin+dy*cos+sh/2
			if sx >= 0 && sx < sw && sy >= 0 && sy < sh {
				return Color(f.NRGBAAt(int(sx), int(sy)))
			}
			return bg
		})
	})
	return nil
}

// Orient applies EXIF orientation once, like PHP Image::orient, e.g. img.Orient().
func (i *Image) Orient() *Image {
	o := i.orientation
	i.orientation = OrientationNormal
	return i.orientFrames(o)
}

func (i *Image) orientFrames(o Orientation) *Image {
	if o < OrientationMirrorHorizontal || o > OrientationRotate270 {
		return i
	}
	sw, sh := i.Dimensions()
	w, h := sw, sh
	if o >= OrientationTranspose {
		w, h = sh, sw
	}
	return i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		return raster(w, h, func(x, y int) Color {
			switch o {
			case OrientationMirrorHorizontal:
				x = sw - 1 - x
			case OrientationRotate180:
				x, y = sw-1-x, sh-1-y
			case OrientationMirrorVertical:
				y = sh - 1 - y
			case OrientationTranspose:
				x, y = y, x
			case OrientationRotate90:
				x, y = y, sh-1-x
			case OrientationTransverse:
				x, y = sw-1-y, sh-1-x
			case OrientationRotate270:
				x, y = sw-1-y, x
			}
			return Color(f.NRGBAAt(x, y))
		})
	})
}
