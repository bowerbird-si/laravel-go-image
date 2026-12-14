package image

import (
	"encoding/hex"
	"image/color"
	"strings"
)

// Color is PHP's Colors\Rgb\Color with straight 8-bit channels, e.g. ColorRGB(20, 40, 60).
type Color struct{ R, G, B, A uint8 }

var (
	// ColorTransparent represents PHP's "transparent", e.g. img.Fill(ColorTransparent).
	ColorTransparent = Color{}
	// ColorWhite represents PHP's "ffffff", e.g. img.Fill(ColorWhite).
	ColorWhite = Color{255, 255, 255, 255}
	// ColorBlack represents PHP's "000000", e.g. img.Fill(ColorBlack).
	ColorBlack = Color{0, 0, 0, 255}
)

// ColorRGB constructs an opaque PHP RGB color, e.g. ColorRGB(20, 40, 60).
func ColorRGB(r, g, b uint8) Color { return Color{r, g, b, 255} }

// ColorRGBA constructs a PHP RGB color with alpha, e.g. ColorRGBA(20, 40, 60, 128).
func ColorRGBA(r, g, b, a uint8) Color { return Color{r, g, b, a} }

// RGBA returns Go's premultiplied 16-bit representation, e.g. for color.Color interop.
func (c Color) RGBA() (r, g, b, a uint32) { return color.NRGBA(c).RGBA() }

// Channels returns PHP Color::toArray channels in 8-bit RGBA order, e.g. c.Channels()[3].
func (c Color) Channels() [4]uint8 { return [4]uint8{c.R, c.G, c.B, c.A} }

// Hex returns PHP Color::toHex-style lowercase hex, e.g. "14283c" or "14283c80".
func (c Color) Hex() string {
	channels := c.Channels()
	if c.A == 255 {
		return hex.EncodeToString(channels[:3])
	}
	return hex.EncodeToString(channels[:])
}

// String returns the PHP hex color string, e.g. "14283c".
func (c Color) String() string { return c.Hex() }

// ParseColor decodes PHP-style hexadecimal or transparent input, e.g. ParseColor("#fa08").
func ParseColor(s string) (Color, error) {
	if strings.EqualFold(s, "transparent") {
		return Color{}, nil
	}
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 || len(s) == 4 {
		var expanded [8]byte
		for i := range len(s) {
			expanded[2*i], expanded[2*i+1] = s[i], s[i]
		}
		s = string(expanded[:len(s)*2])
	}
	channels := [4]byte{0, 0, 0, 255}
	if len(s) != 6 && len(s) != 8 {
		return Color{}, ErrInvalidColor
	}
	if _, err := hex.Decode(channels[:], []byte(s)); err != nil {
		return Color{}, ErrInvalidColor
	}
	return Color{channels[0], channels[1], channels[2], channels[3]}, nil
}

func blendPixel(dst, src Color) Color {
	if src.A == 0 {
		return dst
	}
	if src.A == 255 {
		return src
	}
	// Use the same single-precision normalized arithmetic and truncation as Rgba::blend.
	sa, da := float32(src.A)/255, float32(dst.A)/255
	a := da + sa - da*sa
	channel := func(d, s uint8) uint8 {
		df, sf := float32(d)/255*da, float32(s)/255*sa
		return uint8(min(255, ((sf+df*(1-sa))/a)*255))
	}
	return Color{channel(dst.R, src.R), channel(dst.G, src.G), channel(dst.B, src.B), uint8(min(255, a*255))}
}
