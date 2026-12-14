package image

import (
	stdimage "image"
	"image/color"
	"math"
	"math/bits"
	"slices"
)

func paintPixel(dst *stdimage.NRGBA, x, y int, c Color) {
	dst.SetNRGBA(x, y, color.NRGBA(blendPixel(Color(dst.NRGBAAt(x, y)), c)))
}

// DrawPixel blends a pixel, like PHP Image::drawPixel, e.g. img.DrawPixel(2, 4, ColorBlack).
func (i *Image) DrawPixel(x, y int, c Color) *Image {
	if x >= 0 && x < i.Width() && y >= 0 && y < i.Height() {
		for _, f := range i.frames {
			paintPixel(f.buf, x, y, c)
		}
	}
	return i
}

type floatPoint struct{ x, y float64 }

func fp(x, y int) floatPoint { return floatPoint{float64(x), float64(y)} }

func (i *Image) paintBounds(left, top, right, bottom float64) stdimage.Rectangle {
	w, h := float64(i.Width()), float64(i.Height())
	return stdimage.Rectangle{
		Min: stdimage.Pt(int(min(w, max(0, math.Ceil(left)))), int(min(h, max(0, math.Ceil(top))))),
		Max: stdimage.Pt(int(min(w, max(0, math.Floor(right)+1))), int(min(h, max(0, math.Floor(bottom)+1)))),
	}
}

func (i *Image) drawShape(box stdimage.Rectangle, fill, border Color, classify func(int, int) (bool, bool)) error {
	if boxWork(box) > i.drawWorkBudget() {
		return ErrLimitExceeded
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			inside, edge := classify(x, y)
			if edge && border.A != 0 {
				i.DrawPixel(x, y, border)
			} else if inside && fill.A != 0 {
				i.DrawPixel(x, y, fill)
			}
		}
	}
	return nil
}

const maxDrawPoints = 4096

func (i *Image) drawWorkBudget() uint64 {
	return saturatingMul64(i.options.MaxPixels, 4) / uint64(max(1, i.FrameCount()))
}

func boxWork(box stdimage.Rectangle) uint64 {
	if box.Empty() {
		return 0
	}
	return saturatingMul64(uint64(box.Dx()), uint64(box.Dy()))
}

func (i *Image) clippedStrokeWork(a, b floatPoint, width int) uint64 {
	if width <= 0 {
		return 0
	}
	dx, dy := b.x-a.x, b.y-a.y
	r := float64(width) / 2
	box := i.paintBounds(min(a.x, b.x)-r, min(a.y, b.y)-r, max(a.x, b.x)+r, max(a.y, b.y)+r)
	if box.Empty() {
		return 0
	}
	var work uint64
	for y := box.Min.Y; y < box.Max.Y; y++ {
		left, right := box.Min.X, box.Max.X
		if dy != 0 {
			t0, t1 := (float64(y)-a.y-r)/dy, (float64(y)-a.y+r)/dy
			lo, hi := max(0, min(t0, t1)), min(1, max(t0, t1))
			x0, x1 := a.x+lo*dx, a.x+hi*dx
			row := i.paintBounds(min(x0, x1)-r, float64(y), max(x0, x1)+r, float64(y))
			left, right = max(left, row.Min.X), min(right, row.Max.X)
		}
		if right > left {
			work = saturatingAdd64(work, uint64(right-left))
		} else {
			work = saturatingAdd64(work, 1)
		}
	}
	return work
}

// strokeRows restricts each clipped capsule row to where the segment passes within one radius vertically.
func (i *Image) strokeRows(a, b floatPoint, width int, visit func(y, left, right int)) {
	if width <= 0 {
		return
	}
	dx, dy := b.x-a.x, b.y-a.y
	r := float64(width) / 2
	box := i.paintBounds(min(a.x, b.x)-r, min(a.y, b.y)-r, max(a.x, b.x)+r, max(a.y, b.y)+r)
	if box.Empty() {
		return
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		left, right := box.Min.X, box.Max.X
		if dy != 0 {
			t0, t1 := (float64(y)-a.y-r)/dy, (float64(y)-a.y+r)/dy
			lo, hi := max(0, min(t0, t1)), min(1, max(t0, t1))
			x0, x1 := a.x+lo*dx, a.x+hi*dx
			row := i.paintBounds(min(x0, x1)-r, float64(y), max(x0, x1)+r, float64(y))
			left, right = max(left, row.Min.X), min(right, row.Max.X)
		}
		if right > left {
			visit(y, left, right)
		}
	}
}

func (i *Image) stroke(a, b floatPoint, width int, visit func(int, int)) {
	dx, dy := b.x-a.x, b.y-a.y
	r := float64(width) / 2
	lengthSquared := dx*dx + dy*dy
	i.strokeRows(a, b, width, func(y, left, right int) {
		for x := left; x < right; x++ {
			px, py := float64(x)-a.x, float64(y)-a.y
			if lengthSquared != 0 {
				t := min(1, max(0, (px*dx+py*dy)/lengthSquared))
				px, py = px-t*dx, py-t*dy
			}
			if px*px+py*py <= r*r {
				visit(x, y)
			}
		}
	})
}

// DrawLine strokes a segment, like PHP Image::drawLine, e.g. img.DrawLine(0, 0, 8, 4, ColorBlack, 1).
func (i *Image) DrawLine(x1, y1, x2, y2 int, c Color, width int) error {
	if c.A == 0 {
		return nil
	}
	a, b := fp(x1, y1), fp(x2, y2)
	if i.clippedStrokeWork(a, b, width) > i.drawWorkBudget() {
		return ErrLimitExceeded
	}
	i.stroke(a, b, width, func(x, y int) { i.DrawPixel(x, y, c) })
	return nil
}

// DrawRectangle draws a filled rectangle with an optional inset border, like PHP Image::drawRectangle.
// For example, img.DrawRectangle(1, 1, 8, 4, ColorWhite, ColorBlack, 1).
func (i *Image) DrawRectangle(x, y, w, h int, fill, borderColor Color, borderWidth int) error {
	if w <= 0 || h <= 0 || (fill.A == 0 && (borderColor.A == 0 || borderWidth <= 0)) {
		return nil
	}
	right, bottom := saturatingAdd(x, w-1), saturatingAdd(y, h-1)
	box := i.paintBounds(float64(x), float64(y), float64(right), float64(bottom))
	return i.drawShape(box, fill, borderColor, func(px, py int) (bool, bool) {
		border := min(saturatingSub(px, x), saturatingSub(right, px), saturatingSub(py, y), saturatingSub(bottom, py)) < borderWidth
		return true, border
	})
}

// DrawEllipse draws an ellipse with an optional inset border, like PHP Image::drawEllipse.
// For example, img.DrawEllipse(8, 8, 6, 4, ColorWhite, ColorBlack, 1).
func (i *Image) DrawEllipse(cx, cy, w, h int, fill, borderColor Color, borderWidth int) error {
	if w <= 0 || h <= 0 {
		return nil
	}
	return i.ellipse(cx, cy, float64(w)/2, float64(h)/2, fill, borderColor, borderWidth)
}

// DrawCircle draws a circle with an optional inset border, like PHP Image::drawCircle.
// For example, img.DrawCircle(8, 8, 4, ColorWhite, ColorBlack, 1).
func (i *Image) DrawCircle(cx, cy, radius int, fill, borderColor Color, borderWidth int) error {
	if radius <= 0 {
		return nil
	}
	return i.ellipse(cx, cy, float64(radius), float64(radius), fill, borderColor, borderWidth)
}

func (i *Image) ellipse(cx, cy int, rx, ry float64, fill, border Color, width int) error {
	if fill.A == 0 && (border.A == 0 || width <= 0) {
		return nil
	}
	x, y := float64(cx), float64(cy)
	ix, iy := rx-float64(width), ry-float64(width)
	return i.drawShape(i.paintBounds(x-rx, y-ry, x+rx, y+ry), fill, border, func(px, py int) (bool, bool) {
		dx, dy := float64(px)-x, float64(py)-y
		inside := (dx/rx)*(dx/rx)+(dy/ry)*(dy/ry) <= 1
		edge := inside && width > 0 && (ix <= 0 || iy <= 0 || (dx/ix)*(dx/ix)+(dy/iy)*(dy/iy) >= 1)
		return inside, edge
	})
}

func (i *Image) strokeMask() ([]byte, func(int, int)) {
	w := i.Width()
	mask := make([]byte, (w*i.Height()+7)/8)
	return mask, func(x, y int) {
		index := y*w + x
		mask[index/8] |= 1 << (index % 8)
	}
}

func (i *Image) applyStroke(mask []byte, c Color) {
	w := i.Width()
	for index := range w * i.Height() {
		if mask[index/8]&(1<<(index%8)) != 0 {
			i.DrawPixel(index%w, index/w, c)
		}
	}
}

// DrawPolygon fills a polygon using even-odd crossings with an optional outline, like PHP Image::drawPolygon.
// For example, img.DrawPolygon([]Point{{0, 0}, {8, 2}, {2, 8}}, ColorWhite, ColorBlack, 1).
func (i *Image) DrawPolygon(points []Point, fill, borderColor Color, borderWidth int) error {
	if len(points) > maxDrawPoints {
		return ErrLimitExceeded
	}
	outline := borderWidth > 0 && borderColor.A != 0
	if len(points) < 3 || i.FrameCount() == 0 || (fill.A == 0 && !outline) {
		return nil
	}
	budget := i.drawWorkBudget()
	var work uint64
	if fill.A != 0 {
		sortFactor := uint64(max(1, bits.Len(uint(len(points)))))
		work = saturatingMul64(uint64(i.Height()), saturatingMul64(uint64(len(points)), sortFactor))
		left, right, top, bottom := points[0].X, points[0].X, points[0].Y, points[0].Y
		for _, p := range points[1:] {
			left, right = min(left, p.X), max(right, p.X)
			top, bottom = min(top, p.Y), max(bottom, p.Y)
		}
		box := i.paintBounds(float64(left), float64(top), float64(right), float64(bottom))
		work = saturatingAdd64(work, boxWork(box))
	}
	if outline {
		work = saturatingAdd64(work, saturatingMul64(uint64(i.Width()), uint64(i.Height())))
	}
	if work > budget {
		return ErrLimitExceeded
	}
	if outline {
		prev := points[len(points)-1]
		for _, next := range points {
			work = saturatingAdd64(work, i.clippedStrokeWork(fp(prev.X, prev.Y), fp(next.X, next.Y), borderWidth))
			if work > budget {
				return ErrLimitExceeded
			}
			prev = next
		}
	}
	var mask []byte
	if outline {
		var mark func(int, int)
		mask, mark = i.strokeMask()
		prev := points[len(points)-1]
		for _, next := range points {
			i.stroke(fp(prev.X, prev.Y), fp(next.X, next.Y), borderWidth, mark)
			prev = next
		}
	}
	if fill.A != 0 {
		var crossings []float64
		w := i.Width()
		for y := range i.Height() {
			crossings = crossings[:0]
			prev := points[len(points)-1]
			for _, next := range points {
				if (prev.Y > y) != (next.Y > y) {
					t := (float64(y) - float64(prev.Y)) / (float64(next.Y) - float64(prev.Y))
					crossings = append(crossings, (1-t)*float64(prev.X)+t*float64(next.X))
				}
				prev = next
			}
			slices.Sort(crossings)
			for n := 0; n+1 < len(crossings); n += 2 {
				box := i.paintBounds(crossings[n], float64(y), crossings[n+1], float64(y))
				for x := box.Min.X; x < box.Max.X; x++ {
					index := y*w + x
					if mask == nil || mask[index/8]&(1<<(index%8)) == 0 {
						i.DrawPixel(x, y, fill)
					}
				}
			}
		}
	}
	if mask != nil {
		i.applyStroke(mask, borderColor)
	}
	return nil
}

// DrawBezier strokes a quadratic or cubic curve, like PHP Image::drawBezier.
// For example, img.DrawBezier([]Point{{1, 1}, {6, 8}, {12, 1}}, ColorBlack, 1).
func (i *Image) DrawBezier(points []Point, c Color, width int) error {
	if (len(points) != 3 && len(points) != 4) || width <= 0 || c.A == 0 || i.FrameCount() == 0 {
		return nil
	}
	var control [4]floatPoint
	distance := 0.0
	for n, point := range points {
		control[n] = fp(point.X, point.Y)
		if n > 0 {
			distance += math.Hypot(control[n].x-control[n-1].x, control[n].y-control[n-1].y)
		}
	}
	steps := int(max(1, min(1024, math.Ceil(distance))))
	var polyline [1025]floatPoint
	polyline[0] = control[0]
	budget := i.drawWorkBudget()
	work := saturatingMul64(uint64(i.Width()), uint64(i.Height()))
	if work > budget {
		return ErrLimitExceeded
	}
	for step := 1; step <= steps; step++ {
		t := float64(step) / float64(steps)
		p := control
		for n := len(points) - 1; n > 0; n-- {
			for k := range n {
				p[k] = floatPoint{(1-t)*p[k].x + t*p[k+1].x, (1-t)*p[k].y + t*p[k+1].y}
			}
		}
		polyline[step] = p[0]
		work = saturatingAdd64(work, i.clippedStrokeWork(polyline[step-1], polyline[step], width))
		if work > budget {
			return ErrLimitExceeded
		}
	}
	mask, mark := i.strokeMask()
	for step := 1; step <= steps; step++ {
		i.stroke(polyline[step-1], polyline[step], width, mark)
	}
	i.applyStroke(mask, c)
	return nil
}
