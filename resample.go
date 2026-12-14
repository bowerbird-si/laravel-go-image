package image

import (
	stdimage "image"
	"image/draw"
	"math"
	"math/bits"
)

const maxIntermediatePixels = 128 * 1024 * 1024 / 32

func saturatingMul64(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

func saturatingAdd64(a, b uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return math.MaxUint64
	}
	return sum
}

func (i *Image) checkResample(sw, sh, w, h int) error {
	horizontal := saturatingMul64(uint64(sw)+uint64(w), uint64(sh))
	vertical := saturatingMul64(uint64(sh)+uint64(h), uint64(w))
	var work uint64
	switch {
	case sw == w && sh == h:
		work = uint64(w) * uint64(h)
	case sw == w:
		work = vertical
	case sh == h:
		work = horizontal
	default:
		if uint64(w) > min(i.options.MaxPixels, maxIntermediatePixels)/uint64(sh) {
			return ErrLimitExceeded
		}
		work = saturatingAdd64(horizontal, vertical)
	}
	if work > saturatingMul64(i.options.MaxPixels, 4)/uint64(i.FrameCount()) {
		return ErrLimitExceeded
	}
	return nil
}

type sample [4]float64

func premultiply(c Color) sample {
	a := float64(c.A)
	return sample{float64(c.R) * a, float64(c.G) * a, float64(c.B) * a, a}
}

func finish(s sample, area float64) Color {
	a := s[3]
	if a == 0 {
		return Color{}
	}
	return Color{
		uint8(math.Round(s[0] / a)), uint8(math.Round(s[1] / a)),
		uint8(math.Round(s[2] / a)), uint8(math.Round(a / area)),
	}
}

// Output intervals use integer coordinates in units of 1/dstLen source pixels.
func areaSample(srcLen, dstLen, dst int, pixel func(int) sample) sample {
	step := uint64(dstLen)
	start := uint64(dst) * uint64(srcLen)
	end := start + uint64(srcLen)
	var sum sample
	for n := start / step; n*step < end; n++ {
		weight := float64(min(end, (n+1)*step) - max(start, n*step))
		for c, value := range pixel(int(n)) {
			sum[c] += weight * value
		}
	}
	return sum
}

func resample(src *stdimage.NRGBA, w, h int, crop stdimage.Rectangle) *stdimage.NRGBA {
	sw, sh := crop.Dx(), crop.Dy()
	if w == sw && h == sh {
		dst := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), src, crop.Min, draw.Src)
		return dst
	}
	pixel := func(x, y int) sample {
		return premultiply(Color(src.NRGBAAt(crop.Min.X+x, crop.Min.Y+y)))
	}
	if w == sw {
		return raster(w, h, func(x, y int) Color {
			return finish(areaSample(sh, h, y, func(sy int) sample { return pixel(x, sy) }), float64(sh))
		})
	}
	row := func(x, y int) sample {
		return areaSample(sw, w, x, func(sx int) sample { return pixel(sx, y) })
	}
	if h == sh {
		return raster(w, h, func(x, y int) Color { return finish(row(x, y), float64(sw)) })
	}
	horizontal := make([]sample, w*sh)
	for y := range sh {
		for x := range w {
			horizontal[y*w+x] = row(x, y)
		}
	}
	return raster(w, h, func(x, y int) Color {
		return finish(areaSample(sh, h, y, func(sy int) sample { return horizontal[sy*w+x] }), float64(sw)*float64(sh))
	})
}

func proportional(target, input, divisor int) int {
	hi, lo := bits.Mul64(uint64(target), uint64(input))
	lo, carry := bits.Add64(lo, uint64(divisor/2), 0)
	hi += carry
	if hi >= uint64(divisor) {
		return math.MaxInt
	}
	q, _ := bits.Div64(hi, lo, uint64(divisor))
	return int(min(uint64(math.MaxInt), max(uint64(1), q)))
}

func fitted(w, h, tw, th int) (int, int) {
	switch {
	case tw == Auto && th == Auto:
		return w, h
	case tw == Auto:
		return proportional(th, w, h), th
	case th == Auto:
		return tw, proportional(tw, h, w)
	default:
		return min(tw, proportional(th, w, h)), min(th, proportional(tw, h, w))
	}
}

// Resize changes axes independently, like PHP Image::resize, e.g. img.Resize(32, Auto).
func (i *Image) Resize(w, h int) error { return i.resize(w, h, false, false) }

// ResizeDown changes axes without enlargement, like PHP Image::resizeDown, e.g. img.ResizeDown(32, Auto).
func (i *Image) ResizeDown(w, h int) error { return i.resize(w, h, false, true) }

// Scale fits a box while preserving aspect ratio, like PHP Image::scale, e.g. img.Scale(32, 24).
func (i *Image) Scale(w, h int) error { return i.resize(w, h, true, false) }

// ScaleDown fits without enlargement, like PHP Image::scaleDown, e.g. img.ScaleDown(32, Auto).
func (i *Image) ScaleDown(w, h int) error { return i.resize(w, h, true, true) }

func (i *Image) resize(w, h int, fit, down bool) error {
	sw, sh := i.Dimensions()
	if w == 0 || h == 0 || w < Auto || h < Auto || sw == 0 || sh == 0 {
		return ErrInvalidGeometry
	}
	if fit {
		w, h = fitted(sw, sh, w, h)
	} else {
		if w == Auto {
			w = sw
		}
		if h == Auto {
			h = sh
		}
	}
	if down {
		w, h = min(w, sw), min(h, sh)
	}
	if err := i.check(w, h); err != nil {
		return err
	}
	if sw == w && sh == h {
		return nil
	}
	if err := i.checkResample(sw, sh, w, h); err != nil {
		return err
	}
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA { return resample(f, w, h, f.Bounds()) })
	return nil
}

// Cover crops to the target aspect ratio, like PHP Image::cover, e.g. img.Cover(32, 24, AlignCenter).
func (i *Image) Cover(w, h int, anchor Alignment) error { return i.cover(w, h, anchor, false) }

// CoverDown covers without enlargement, like PHP Image::coverDown, e.g. img.CoverDown(32, 24, AlignCenter).
func (i *Image) CoverDown(w, h int, anchor Alignment) error { return i.cover(w, h, anchor, true) }

func (i *Image) cover(w, h int, anchor Alignment, down bool) error {
	sw, sh := i.Dimensions()
	if w <= 0 || h <= 0 || sw == 0 || sh == 0 {
		return ErrInvalidGeometry
	}
	cw, ch := fitted(w, h, sw, sh)
	if down {
		w, h = min(w, cw), min(h, ch)
	}
	if err := i.check(w, h); err != nil {
		return err
	}
	if err := i.checkResample(cw, ch, w, h); err != nil {
		return err
	}
	x, y := anchor.position(sw, sh, cw, ch, 0, 0)
	crop := stdimage.Rect(x, y, x+cw, y+ch)
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA { return resample(f, w, h, crop) })
	return nil
}

// Pad fits without enlargement, like PHP Image::pad, e.g. img.Pad(32, 24, ColorWhite, AlignCenter).
func (i *Image) Pad(w, h int, bg Color, anchor Alignment) error {
	return i.contain(w, h, bg, anchor, true)
}

// Contain scales to fit a canvas, like PHP Image::contain, e.g. img.Contain(32, 24, ColorWhite, AlignCenter).
func (i *Image) Contain(w, h int, bg Color, anchor Alignment) error {
	return i.contain(w, h, bg, anchor, false)
}

func (i *Image) contain(w, h int, bg Color, anchor Alignment, down bool) error {
	if err := i.check(w, h); err != nil {
		return err
	}
	sw, sh := i.Dimensions()
	rw, rh := fitted(sw, sh, w, h)
	if down {
		rw, rh = min(rw, sw), min(rh, sh)
	}
	if err := i.checkResample(sw, sh, rw, rh); err != nil {
		return err
	}
	x, y := anchor.position(w, h, rw, rh, 0, 0)
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		dst := canvas(w, h, bg)
		src := f
		if rw != sw || rh != sh {
			src = resample(f, rw, rh, f.Bounds())
		}
		copyAt(dst, src, x, y)
		return dst
	})
	return nil
}
