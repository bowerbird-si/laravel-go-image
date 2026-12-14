package image

import (
	stdimage "image"
	"image/color"
	"slices"
)

type colorBin struct {
	key   uint32
	count uint64
	sum   [4]uint64
}

func quantizeKey(c Color) uint32 {
	return uint32(c.R>>3)<<14 | uint32(c.G>>3)<<9 | uint32(c.B>>3)<<4 | uint32(c.A>>4)
}

func binColor(key uint32) [4]int {
	return [4]int{int(key>>14) * 8, int(key>>9&31) * 8, int(key>>4&31) * 8, int(key&15) * 16}
}

type colorBox struct {
	bins  []colorBin
	axis  int
	span  int
	count uint64
}

func measureBox(bins []colorBin) colorBox {
	lo, hi := [4]int{255, 255, 255, 255}, [4]int{}
	box := colorBox{bins: bins}
	for _, bin := range bins {
		box.count += bin.count
		for n, c := range binColor(bin.key) {
			lo[n], hi[n] = min(lo[n], c), max(hi[n], c)
		}
	}
	for n := range lo {
		if span := hi[n] - lo[n]; span > box.span {
			box.axis, box.span = n, span
		}
	}
	return box
}

type indexedColors struct {
	palette color.Palette
	indices map[uint32]uint8
	key     func(Color) uint32
}

func (p indexedColors) index(c Color) uint8 { return p.indices[p.key(c)] }

func exactKey(c Color) uint32 {
	return uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A)
}

func exactPalette(src *stdimage.NRGBA, limit int, normalize func(Color) Color) (indexedColors, bool) {
	p := indexedColors{make(color.Palette, 0, limit), make(map[uint32]uint8, limit), exactKey}
	for n := 0; n < len(src.Pix); n += 4 {
		pix := src.Pix[n : n+4]
		c := normalize(Color{pix[0], pix[1], pix[2], pix[3]})
		key := exactKey(c)
		if _, exists := p.indices[key]; exists {
			continue
		}
		if len(p.palette) == limit {
			return indexedColors{}, false
		}
		p.indices[key] = uint8(len(p.palette))
		p.palette = append(p.palette, color.NRGBA(c))
	}
	return p, true
}

func paletteFor(src *stdimage.NRGBA, limit int, normalize func(Color) Color, transparent bool) indexedColors {
	if exact, ok := exactPalette(src, limit, normalize); ok {
		return exact
	}
	histogram := make(map[uint32]colorBin)
	hasTransparent := false
	for n := 0; n < len(src.Pix); n += 4 {
		p := src.Pix[n : n+4]
		c := normalize(Color{p[0], p[1], p[2], p[3]})
		if transparent && c.A == 0 {
			hasTransparent = true
			continue
		}
		key := quantizeKey(c)
		bin := histogram[key]
		bin.key = key
		bin.count++
		for ch, v := range c.Channels() {
			bin.sum[ch] += uint64(v)
		}
		histogram[key] = bin
	}
	palette := make(color.Palette, 0, limit)
	if hasTransparent {
		palette = append(palette, color.NRGBA{})
	}
	indices := make(map[uint32]uint8, len(histogram))
	if len(histogram) == 0 {
		return indexedColors{palette, indices, quantizeKey}
	}
	bins := make([]colorBin, 0, len(histogram))
	for _, v := range histogram {
		bins = append(bins, v)
	}
	slices.SortFunc(bins, func(a, b colorBin) int {
		if a.key < b.key {
			return -1
		}
		if a.key > b.key {
			return 1
		}
		return 0
	})
	boxes := []colorBox{measureBox(bins)}
	for len(boxes)+len(palette) < limit {
		best, score := -1, uint64(0)
		for n, box := range boxes {
			if s := saturatingMul64(uint64(box.span), box.count); s > score {
				best, score = n, s
			}
		}
		if best < 0 {
			break
		}
		box := boxes[best]
		slices.SortFunc(box.bins, func(a, b colorBin) int {
			difference := binColor(a.key)[box.axis] - binColor(b.key)[box.axis]
			if difference == 0 {
				return int(a.key) - int(b.key)
			}
			return difference
		})
		split, count := 0, uint64(0)
		for split < len(box.bins)-1 && count < (box.count+1)/2 {
			count += box.bins[split].count
			split++
		}
		boxes[best] = measureBox(box.bins[:split])
		boxes = append(boxes, measureBox(box.bins[split:]))
	}
	// A single box can originate from a map; palette order is otherwise set by the deterministic splits.
	for _, box := range boxes {
		var sum [4]uint64
		for _, bin := range box.bins {
			indices[bin.key] = uint8(len(palette))
			for n, value := range bin.sum {
				sum[n] += value
			}
		}
		var avg [4]uint8
		for n, v := range sum {
			avg[n] = uint8((v + box.count/2) / box.count)
		}
		palette = append(palette, color.NRGBA{R: avg[0], G: avg[1], B: avg[2], A: avg[3]})
	}
	return indexedColors{palette, indices, quantizeKey}
}

// ReduceColors quantizes each frame, like PHP Image::reduceColors, e.g. img.ReduceColors(32).
// An optional background is composited before quantization.
func (i *Image) ReduceColors(limit int, bg ...Color) error {
	if limit < 1 || limit > 256 {
		return ErrInvalidGeometry
	}
	normalize := func(c Color) Color {
		if len(bg) != 0 {
			return blendPixel(bg[0], c)
		}
		return c
	}
	i.transform(func(f *stdimage.NRGBA) *stdimage.NRGBA {
		palette := paletteFor(f, limit, normalize, false)
		return raster(f.Rect.Dx(), f.Rect.Dy(), func(x, y int) Color {
			c := normalize(Color(f.NRGBAAt(x, y)))
			return Color(palette.palette[palette.index(c)].(color.NRGBA))
		})
	})
	return nil
}
