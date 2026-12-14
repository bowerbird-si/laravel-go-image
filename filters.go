package image

import (
	stdimage "image"
	"image/color"
	"math"
)

// Greyscale converts RGB to luminance, like PHP Image::greyscale, e.g. img.Greyscale().
func (i *Image) Greyscale() *Image {
	return i.pixels(func(p Color) Color {
		luma := uint8(float64(p.R)*0.299 + float64(p.G)*0.587 + float64(p.B)*0.114)
		return Color{luma, luma, luma, p.A}
	})
}

// Invert inverts RGB, like PHP Image::invert, e.g. img.Invert().
func (i *Image) Invert() *Image {
	return i.pixels(func(p Color) Color { return Color{255 - p.R, 255 - p.G, 255 - p.B, p.A} })
}

func channelMap(levels [3][256]uint8, p Color) Color {
	return Color{levels[0][p.R], levels[1][p.G], levels[2][p.B], p.A}
}

func (i *Image) mapRGB(fn func(int, int) uint8) *Image {
	var channels [3][256]uint8
	for c := range channels {
		for value := range channels[c] {
			channels[c][value] = fn(c, value)
		}
	}
	return i.pixels(func(p Color) Color { return channelMap(channels, p) })
}

// Brightness changes RGB by a signed percentage, like PHP Image::brightness, e.g. img.Brightness(20).
func (i *Image) Brightness(level int) *Image {
	shift := int(float64(clamp(level, -100, 100)) * 2.55)
	return i.mapRGB(func(_, v int) uint8 { return uint8(clamp(v+shift, 0, 255)) })
}

// Contrast adjusts RGB contrast, like PHP Image::contrast, e.g. img.Contrast(-20).
func (i *Image) Contrast(level int) *Image {
	factor := 1 + float64(clamp(level, -100, 100))/100
	factor *= factor
	return i.mapRGB(func(_, v int) uint8 {
		return uint8(clamp(int((float64(v)-127.5)*factor+127.5), 0, 255))
	})
}

// Gamma corrects RGB, like PHP Image::gamma, e.g. img.Gamma(1.2).
func (i *Image) Gamma(gamma float64) error {
	if gamma <= 0 || !finite(gamma) {
		return ErrInvalidGeometry
	}
	i.mapRGB(func(_, v int) uint8 { return uint8(math.Pow(float64(v)/255, 1/gamma) * 255) })
	return nil
}

// Colorize shifts RGB channels, like PHP Image::colorize, e.g. img.Colorize(20, -10, 5).
func (i *Image) Colorize(r, g, b int) *Image {
	shift := [3]int{r, g, b}
	for n, s := range shift {
		shift[n] = int(math.Round(float64(clamp(s, -100, 100)) * 2.55))
	}
	return i.mapRGB(func(c, v int) uint8 { return uint8(clamp(v+shift[c], 0, 255)) })
}

// Blur applies at most 32 Gaussian passes, like PHP Image::blur, e.g. img.Blur(2).
func (i *Image) Blur(passes int) *Image {
	for range min(passes, 32) {
		i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
			return raster(f.Rect.Dx(), f.Rect.Dy(), func(x, y int) Color {
				sum := gaussian(f, x, y)
				return Color{uint8(sum[0] / 16), uint8(sum[1] / 16), uint8(sum[2] / 16), uint8(sum[3] / 16)}
			})
		})
	}
	return i
}

func gaussian(f *stdimage.NRGBA, x, y int) [4]int {
	var sum [4]int
	weights := [3]int{1, 2, 1}
	for dy, wy := range weights {
		for dx, wx := range weights {
			sx, sy := clamp(x+dx-1, 0, f.Rect.Dx()-1), clamp(y+dy-1, 0, f.Rect.Dy()-1)
			for n, c := range Color(f.NRGBAAt(sx, sy)).Channels() {
				sum[n] += wx * wy * int(c)
			}
		}
	}
	return sum
}

// Sharpen applies a 3×3 convolution, like PHP Image::sharpen, e.g. img.Sharpen(40).
func (i *Image) Sharpen(amount int) *Image {
	amount = clamp(amount, 0, 100)
	if amount == 0 {
		return i
	}
	minW := 0.0
	if amount >= 10 {
		minW = float64(amount) * -0.01
	}
	maxW := float64(amount) * -0.025
	centerW := 1 - (4*minW + 4*maxW)
	kernel := [3][3]float64{{minW, maxW, minW}, {maxW, centerW, maxW}, {minW, maxW, minW}}
	return i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		w, h := f.Rect.Dx(), f.Rect.Dy()
		return raster(w, h, func(x, y int) Color {
			var r, g, b float64
			for dy, row := range kernel {
				for dx, weight := range row {
					p := f.NRGBAAt(clamp(x+dx-1, 0, w-1), clamp(y+dy-1, 0, h-1))
					r += weight * float64(p.R)
					g += weight * float64(p.G)
					b += weight * float64(p.B)
				}
			}
			return Color{uint8(min(255, max(0, r))), uint8(min(255, max(0, g))), uint8(min(255, max(0, b))), f.NRGBAAt(x, y).A}
		})
	})
}

// Pixelate averages blocks, like PHP Image::pixelate, e.g. img.Pixelate(4).
func (i *Image) Pixelate(size int) error {
	if size <= 0 {
		return ErrInvalidGeometry
	}
	for _, frame := range i.frames {
		f := frame.buf
		w, h := f.Rect.Dx(), f.Rect.Dy()
		for y := 0; y < h; {
			bottom := y + min(h-y, size)
			for x := 0; x < w; {
				right := x + min(w-x, size)
				var sum [4]uint64
				for dy := y; dy < bottom; dy++ {
					for dx := x; dx < right; dx++ {
						for c, value := range Color(f.NRGBAAt(dx, dy)).Channels() {
							sum[c] += uint64(value)
						}
					}
				}
				samples := uint64(right-x) * uint64(bottom-y)
				value := color.NRGBA{R: uint8(sum[0] / samples), G: uint8(sum[1] / samples), B: uint8(sum[2] / samples), A: uint8(sum[3] / samples)}
				for dy := y; dy < bottom; dy++ {
					for dx := x; dx < right; dx++ {
						f.SetNRGBA(dx, dy, value)
					}
				}
				x = right
			}
			y = bottom
		}
	}
	return nil
}

// Fill blends a color over the frames, like PHP Image::fill, e.g. img.Fill(ColorWhite).
func (i *Image) Fill(c Color) *Image {
	return i.pixels(func(p Color) Color { return blendPixel(p, c) })
}

// FillRegion flood-fills equal, 4-connected pixels, like PHP Image::fill with coordinates,
// e.g. img.FillRegion(ColorWhite, 0, 0).
func (i *Image) FillRegion(c Color, x, y int) *Image {
	for _, frame := range i.frames {
		f := frame.buf
		if !stdimage.Pt(x, y).In(f.Bounds()) {
			continue
		}
		w := f.Rect.Dx()
		target := f.NRGBAAt(x, y)
		paint := color.NRGBA(blendPixel(Color(target), c))
		if target == paint {
			continue
		}
		stack := []int{y*w + x}
		f.SetNRGBA(x, y, paint)
		for len(stack) != 0 {
			index := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cx, cy := index%w, index/w
			for _, p := range [...]stdimage.Point{{X: cx - 1, Y: cy}, {X: cx + 1, Y: cy}, {X: cx, Y: cy - 1}, {X: cx, Y: cy + 1}} {
				if p.In(f.Bounds()) && f.NRGBAAt(p.X, p.Y) == target {
					f.SetNRGBA(p.X, p.Y, paint)
					stack = append(stack, p.Y*w+p.X)
				}
			}
		}
	}
	return i
}

// Place alpha-composites the first watermark frame, like PHP Image::place.
// For example, img.Place(stamp, AlignBottomRight, 4, 4, 80).
func (i *Image) Place(watermark *Image, anchor Alignment, offsetX, offsetY, opacity int) *Image {
	if watermark == nil || watermark.FrameCount() == 0 || opacity <= 0 {
		return i
	}
	opacity = min(opacity, 100)
	x, y := anchor.position(i.Width(), i.Height(), watermark.Width(), watermark.Height(), offsetX, offsetY)
	src := watermark.frames[0].buf
	if i == watermark {
		src = copyNRGBA(src)
	}
	for _, frame := range i.frames {
		dst := frame.buf
		rect := clippedStamp(dst, src, x, y)
		for dy := rect.Min.Y; dy < rect.Max.Y; dy++ {
			for dx := rect.Min.X; dx < rect.Max.X; dx++ {
				q := Color(src.NRGBAAt(dx-x, dy-y))
				q.A = uint8((int(q.A)*opacity + 50) / 100)
				paintPixel(dst, dx, dy, q)
			}
		}
	}
	return i
}
